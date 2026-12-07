// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

// Evaluating a module's source for one set of inputs, in process, with no
// Terraform and no cloud: what a plan would create, as a state (format 4)
// the converter reads like any other. The composer uses it when it has
// the source but no states (sourceonly.go): each representative set of
// inputs becomes one synthetic instance of the module.
//
// HCL evaluates every expression, with Terraform's functions where the
// off-ramp already has them (tfFuncs). What only the cloud knows (an ID,
// a self link, an email) is unknown during evaluation and then filled in
// the way `offramp synth` fills it (fillUnknown), so references between
// resources resolve as they would after an apply. A data source reads the
// cloud, so whatever reads one stays unknown and is left out, with a
// finding. A child module from a registry or git is not fetched; what it
// makes is left out, with a finding. `offramp synth` plans with Terraform
// itself when that is not enough.

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// Evaluation is a module evaluated for one set of inputs.
type Evaluation struct {
	State *State
	// Inputs are the root module's variables as evaluated (defaults
	// filled in).
	Inputs  map[string]any
	Outputs map[string]any
	// Findings are what could not be evaluated (and so is not in the
	// state).
	Findings []SpecFinding
}

// ErrInvalidInputs is an evaluation refused by a variable's type or
// validation.
type ErrInvalidInputs struct{ Why string }

func (e ErrInvalidInputs) Error() string { return e.Why }

// Evaluate evaluates the module for inputs (JSON-shaped values by
// variable name).
func (m *Module) Evaluate(inputs map[string]any) (*Evaluation, error) {
	ev := &evaluation{byKey: map[string]map[string]any{}}
	vars := map[string]cty.Value{}
	for _, name := range sortedKeys(inputs) {
		v := m.Variable(name)
		if v == nil {
			return nil, ErrInvalidInputs{fmt.Sprintf("the module declares no variable %q", name)}
		}
		val, err := anyToCty(inputs[name], cty.DynamicPseudoType)
		if err != nil {
			return nil, ErrInvalidInputs{fmt.Sprintf("variable %s: %v", name, err)}
		}
		vars[name] = val
	}
	vals, err := m.prepareVars(vars)
	if err != nil {
		return nil, err
	}
	s := &modScope{m: m, ev: ev, vars: vals}
	outs, err := s.run()
	if err != nil {
		return nil, err
	}
	state := map[string]any{"version": 4, "terraform_version": "offramp-source", "serial": 1, "lineage": "offramp-source", "outputs": map[string]any{}, "resources": ev.resources}
	b, err := json.Marshal(state)
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	st.Form = "module-source"
	out := &Evaluation{State: &st, Inputs: map[string]any{}, Outputs: map[string]any{}, Findings: ev.findings}
	for k, v := range vals {
		out.Inputs[k] = ctyToAny(v)
	}
	for k, v := range outs {
		if v.IsWhollyKnown() {
			out.Outputs[k] = ctyToAny(v)
		}
	}
	return out, nil
}

// prepareVars gives every declared variable its value: the given one
// (converted to the declared type, optional attributes defaulted) or the
// default, then checks the validations.
func (m *Module) prepareVars(given map[string]cty.Value) (map[string]cty.Value, error) {
	vals := map[string]cty.Value{}
	for _, v := range m.Variables {
		x, ok := given[v.Name]
		switch {
		case ok && !x.IsNull():
			if v.Defaults != nil {
				x = v.Defaults.Apply(x)
			}
			if v.Type != cty.DynamicPseudoType {
				c, err := convertTo(x, v.Type)
				if err != nil {
					return nil, ErrInvalidInputs{fmt.Sprintf("variable %s: %v", v.Name, err)}
				}
				x = c
			}
		case v.HasDefault:
			x = v.Default
		case ok && v.Nullable:
			x = cty.NullVal(v.Type)
		default:
			return nil, ErrInvalidInputs{fmt.Sprintf("variable %s is required", v.Name)}
		}
		vals[v.Name] = x
	}
	for _, name := range sortedKeys(given) {
		if m.Variable(name) == nil {
			return nil, ErrInvalidInputs{fmt.Sprintf("the module declares no variable %q", name)}
		}
	}
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{"var": cty.ObjectVal(vals)}, Functions: modFuncs}
	for _, v := range m.Variables {
		for _, val := range v.Validations {
			if val.Condition == nil {
				continue
			}
			ok, d := val.Condition.Expr.Value(ctx)
			if d.HasErrors() || !ok.IsKnown() || ok.IsNull() || ok.Type() != cty.Bool {
				continue
			}
			if ok.False() {
				return nil, ErrInvalidInputs{fmt.Sprintf("variable %s: %s", v.Name, orDefault(val.ErrorMessage, "validation failed: "+val.Condition.Text))}
			}
		}
	}
	return vals, nil
}

type evaluation struct {
	resources []any
	byKey     map[string]map[string]any
	findings  []SpecFinding
}

func (ev *evaluation) note(where, format string, a ...any) {
	ev.findings = append(ev.findings, SpecFinding{Resource: where, Reason: fmt.Sprintf(format, a...)})
}

// modScope is one module instance being evaluated.
type modScope struct {
	m    *Module
	ev   *evaluation
	path string // module.assets[0] ("" for the root)
	vars map[string]cty.Value
	// project and region are the google provider's defaults.
	project, region string
}

func (s *modScope) where(addr string) string {
	if s.path == "" {
		return addr
	}
	return s.path + "." + addr
}

// node is one thing in the module to evaluate, in dependency order.
type node struct {
	id   string // local.x, <type>.<name>, data.<type>.<name>, module.x, output.x
	deps []string
	// used are the attributes other expressions read from a resource
	// (google_service_account.nodes.email): they exist in its value
	// even when evaluation leaves them unknown.
	res  *ModResource
	call *ModCall
	expr hclsyntax.Expression
}

func (s *modScope) run() (map[string]cty.Value, error) {
	m := s.m
	nodes := map[string]*node{}
	used := map[string]map[string]bool{}
	ids := map[string]bool{}
	for name := range m.Locals {
		ids["local."+name] = true
	}
	for _, r := range m.Resources {
		ids[r.Address()] = true
	}
	for _, c := range m.Calls {
		ids["module."+c.Name] = true
	}
	depsOf := func(trs []hcl.Traversal) []string {
		set := map[string]bool{}
		for _, t := range trs {
			id := refID(t)
			if id == "" || !ids[id] {
				continue
			}
			set[id] = true
			if !strings.HasPrefix(id, "local.") && !strings.HasPrefix(id, "module.") {
				// The attribute read, after an optional index.
				n := 2
				if strings.HasPrefix(id, "data.") {
					n = 3
				}
				for _, st := range t[n:] {
					if a, ok := st.(hcl.TraverseAttr); ok {
						if used[id] == nil {
							used[id] = map[string]bool{}
						}
						used[id][a.Name] = true
						break
					}
				}
			}
		}
		return sortedKeys(set)
	}
	for name, e := range m.Locals {
		nodes["local."+name] = &node{id: "local." + name, expr: e.Expr, deps: depsOf(e.Expr.Variables())}
	}
	for _, r := range m.Resources {
		trs := bodyTraversals(r.body)
		nodes[r.Address()] = &node{id: r.Address(), res: r, deps: depsOf(trs)}
	}
	for _, c := range m.Calls {
		var trs []hcl.Traversal
		for _, e := range []*ModExpr{c.Count, c.ForEach} {
			if e != nil {
				trs = append(trs, e.Expr.Variables()...)
			}
		}
		for _, e := range c.Args {
			trs = append(trs, e.Expr.Variables()...)
		}
		nodes["module."+c.Name] = &node{id: "module." + c.Name, call: c, deps: depsOf(trs)}
	}
	order, err := topo(nodes)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", orDefault(s.path, "root module"), err)
	}

	locals := map[string]cty.Value{}
	resources := map[string]map[string]cty.Value{} // type -> name -> value
	datas := map[string]map[string]cty.Value{}
	calls := map[string]cty.Value{}
	ctx := func() *hcl.EvalContext {
		v := map[string]cty.Value{
			"var":       cty.ObjectVal(nonEmpty(s.vars)),
			"local":     cty.ObjectVal(nonEmpty(locals)),
			"module":    cty.ObjectVal(nonEmpty(calls)),
			"path":      cty.ObjectVal(map[string]cty.Value{"module": cty.StringVal(s.m.Dir), "root": cty.StringVal(s.m.Dir), "cwd": cty.StringVal(".")}),
			"terraform": cty.ObjectVal(map[string]cty.Value{"workspace": cty.StringVal("default")}),
		}
		dv := map[string]cty.Value{}
		for t, byName := range datas {
			dv[t] = cty.ObjectVal(byName)
		}
		v["data"] = cty.ObjectVal(nonEmpty(dv))
		for t, byName := range resources {
			v[t] = cty.ObjectVal(byName)
		}
		return &hcl.EvalContext{Variables: v, Functions: modFuncs}
	}
	// The google provider's default project and region.
	if p := m.Providers["google"]; p != nil {
		for k, dst := range map[string]*string{"project": &s.project, "region": &s.region} {
			if e := p[k]; e != nil {
				if v, d := e.Expr.Value(ctx()); !d.HasErrors() && v.IsKnown() && !v.IsNull() && v.Type() == cty.String {
					*dst = v.AsString()
				}
			}
		}
	}
	for _, id := range order {
		n := nodes[id]
		switch {
		case strings.HasPrefix(id, "local."):
			v, d := n.expr.Value(ctx())
			if d.HasErrors() {
				s.ev.note(s.where(id), "not evaluated: %s", diagText(d))
				v = cty.DynamicVal
			}
			locals[strings.TrimPrefix(id, "local.")] = v
		case n.res != nil && n.res.Mode == "data":
			if datas[n.res.Type] == nil {
				datas[n.res.Type] = map[string]cty.Value{}
			}
			datas[n.res.Type][n.res.Name] = cty.DynamicVal
			s.ev.note(s.where(id), "a data source reads the cloud: what reads it is unknown here and left out")
		case n.res != nil:
			if resources[n.res.Type] == nil {
				resources[n.res.Type] = map[string]cty.Value{}
			}
			resources[n.res.Type][n.res.Name] = s.resource(n.res, ctx(), used[id])
		case n.call != nil:
			calls[n.call.Name] = s.call(n.call, ctx())
		}
	}
	outs := map[string]cty.Value{}
	for _, o := range m.Outputs {
		if o.Value == nil {
			continue
		}
		v, d := o.Value.Expr.Value(ctx())
		if d.HasErrors() {
			v = cty.DynamicVal
		}
		outs[o.Name] = v
	}
	return outs, nil
}

// refID names what a traversal reads: local.x, module.x, data.t.n or t.n.
func refID(t hcl.Traversal) string {
	switch root := t.RootName(); root {
	case "local", "module":
		if n := attrStep(t, 1); n != "" {
			return root + "." + n
		}
	case "data":
		if a, b := attrStep(t, 1), attrStep(t, 2); a != "" && b != "" {
			return "data." + a + "." + b
		}
	case "var", "each", "count", "path", "terraform", "self":
	default:
		if n := attrStep(t, 1); n != "" {
			return root + "." + n
		}
	}
	return ""
}

func topo(nodes map[string]*node) ([]string, error) {
	var order []string
	state := map[string]int{} // 1 visiting, 2 done
	var visit func(id string, path []string) error
	visit = func(id string, path []string) error {
		switch state[id] {
		case 1:
			return fmt.Errorf("a cycle: %s", strings.Join(append(path, id), " -> "))
		case 2:
			return nil
		}
		state[id] = 1
		for _, d := range nodes[id].deps {
			if d == id {
				continue
			}
			if err := visit(d, append(path, id)); err != nil {
				return err
			}
		}
		state[id] = 2
		order = append(order, id)
		return nil
	}
	for _, id := range sortedKeys(nodes) {
		if err := visit(id, nil); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// bodyTraversals are every traversal in a body, its nested blocks too.
func bodyTraversals(b *hclsyntax.Body) []hcl.Traversal {
	var out []hcl.Traversal
	for _, a := range b.Attributes {
		out = append(out, a.Expr.Variables()...)
	}
	for _, blk := range b.Blocks {
		out = append(out, bodyTraversals(blk.Body)...)
	}
	return out
}

func nonEmpty(m map[string]cty.Value) map[string]cty.Value {
	if m == nil {
		return map[string]cty.Value{}
	}
	return m
}

// instanceKeys evaluates a count or for_each: the instance keys (nil for
// a resource with neither), each with its each.value. ok is false when
// it cannot be known here.
type instKey struct {
	key   any // nil, a number (count) or a string (for_each)
	value cty.Value
}

func (s *modScope) instances(where string, count, forEach *ModExpr, ctx *hcl.EvalContext) ([]instKey, bool) {
	switch {
	case count != nil:
		v, d := count.Expr.Value(ctx)
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.Number {
			s.ev.note(where, "count %s is not known here: left out", count.Text)
			return nil, false
		}
		n, _ := v.AsBigFloat().Int64()
		out := make([]instKey, 0, n)
		for i := int64(0); i < n; i++ {
			out = append(out, instKey{key: i, value: cty.NumberIntVal(i)})
		}
		return out, true
	case forEach != nil:
		v, d := forEach.Expr.Value(ctx)
		if d.HasErrors() || !v.IsWhollyKnown() || v.IsNull() || !v.CanIterateElements() {
			s.ev.note(where, "for_each %s is not known here: left out", forEach.Text)
			return nil, false
		}
		var out []instKey
		for it := v.ElementIterator(); it.Next(); {
			k, e := it.Element()
			if v.Type().IsSetType() {
				k = e
			}
			if k.Type() != cty.String {
				s.ev.note(where, "for_each %s has keys that are not strings: left out", forEach.Text)
				return nil, false
			}
			out = append(out, instKey{key: k.AsString(), value: e})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].key.(string) < out[j].key.(string) })
		return out, true
	}
	return []instKey{{}}, true
}

func eachCtx(ctx *hcl.EvalContext, k instKey, count bool) *hcl.EvalContext {
	if k.key == nil {
		return ctx
	}
	c := ctx.NewChild()
	if count {
		c.Variables = map[string]cty.Value{"count": cty.ObjectVal(map[string]cty.Value{"index": k.value})}
	} else {
		c.Variables = map[string]cty.Value{"each": cty.ObjectVal(map[string]cty.Value{"key": cty.StringVal(k.key.(string)), "value": k.value})}
	}
	c.Functions = ctx.Functions
	return c
}

// projectless are google types with no project argument.
func projectless(typ string) bool {
	for _, p := range []string{"google_folder", "google_organization", "google_billing", "google_project", "google_tags_tag_key", "google_access_context_manager"} {
		if strings.HasPrefix(typ, p) {
			return true
		}
	}
	return false
}

// regional are google types whose region the provider defaults.
var regional = map[string]bool{
	"google_compute_subnetwork": true, "google_compute_router": true, "google_compute_address": true,
	"google_compute_router_nat": true, "google_redis_instance": true, "google_cloudfunctions_function": true,
}

// resource evaluates every instance of a resource block, records it in
// the state and gives its value for references.
func (s *modScope) resource(r *ModResource, ctx *hcl.EvalContext, used map[string]bool) cty.Value {
	addr := s.where(r.Address())
	keys, ok := s.instances(addr, r.Count, r.ForEach, ctx)
	if !ok {
		return cty.DynamicVal
	}
	vals := map[string]cty.Value{}
	var list []cty.Value
	for _, k := range keys {
		ictx := eachCtx(ctx, k, r.Count != nil)
		attrs, unknown := s.body(addr, r.body, ictx, true)
		if r.Provider == "google" || r.Provider == "google-beta" {
			if _, set := attrs["project"]; !set && s.project != "" && !projectless(r.Type) {
				attrs["project"] = s.project
			}
			if _, set := attrs["region"]; !set && s.region != "" && regional[r.Type] {
				attrs["region"] = s.region
			}
		}
		full := addr + indexSuffix(stateIndexKey(k.key))
		fillUnknown(r.Type, full, attrs, unknown, str(attrs["project"]))
		s.record(r, k.key, attrs, ctx)
		v, err := anyToCty(attrs, cty.DynamicPseudoType)
		if err != nil {
			v = cty.EmptyObjectVal
		}
		v = withUnknown(v, used)
		switch k.key.(type) {
		case nil:
			return v
		case string:
			vals[k.key.(string)] = v
		default:
			list = append(list, v)
		}
	}
	if r.Count != nil {
		return cty.TupleVal(list)
	}
	return cty.ObjectVal(vals)
}

// withUnknown adds each attribute others read that the value lacks, as
// unknown, so reading it gives unknown rather than an error.
func withUnknown(v cty.Value, used map[string]bool) cty.Value {
	if len(used) == 0 || !v.Type().IsObjectType() {
		return v
	}
	m := v.AsValueMap()
	if m == nil {
		m = map[string]cty.Value{}
	}
	for a := range used {
		if _, ok := m[a]; !ok {
			m[a] = cty.DynamicVal
		}
	}
	return cty.ObjectVal(m)
}

func stateIndexKey(k any) any {
	if i, ok := k.(int64); ok {
		return float64(i)
	}
	return k
}

// record adds one instance to the state.
func (s *modScope) record(r *ModResource, key any, attrs map[string]any, ctx *hcl.EvalContext) {
	mod := s.path
	k := mod + "|" + r.Type + "|" + r.Name
	res := s.ev.byKey[k]
	if res == nil {
		res = map[string]any{"mode": "managed", "type": r.Type, "name": r.Name,
			"provider": `provider["registry.terraform.io/hashicorp/` + r.Provider + `"]`, "instances": []any{}}
		if mod != "" {
			res["module"] = mod
		}
		s.ev.byKey[k] = res
		s.ev.resources = append(s.ev.resources, res)
	}
	var deps []string
	for _, t := range bodyTraversals(r.body) {
		if id := refID(t); id != "" && !strings.HasPrefix(id, "local.") && s.m.Resource(id) != nil {
			deps = append(deps, s.where(id))
		}
	}
	sort.Strings(deps)
	in := map[string]any{"schema_version": 0, "attributes": attrs, "sensitive_attributes": []any{}, "dependencies": dedupe(deps)}
	if key != nil {
		in["index_key"] = stateIndexKey(key)
	}
	res["instances"] = append(res["instances"].([]any), in)
}

func dedupe(ss []string) []string {
	out := []string{}
	for i, s := range ss {
		if i == 0 || ss[i-1] != s {
			out = append(out, s)
		}
	}
	return out
}

// body evaluates a block's arguments and nested blocks (dynamic ones
// expanded) into state-shaped attributes. A nested block is a list of
// objects, as Terraform records it. unknown names the top-level
// attributes left unknown.
func (s *modScope) body(where string, b *hclsyntax.Body, ctx *hcl.EvalContext, top bool) (map[string]any, map[string]any) {
	attrs, unknown := map[string]any{}, map[string]any{}
	for _, name := range sortedAttrNames(b.Attributes) {
		switch name {
		case "count", "for_each", "provider", "depends_on":
			if top {
				continue
			}
		}
		v, d := b.Attributes[name].Expr.Value(ctx)
		if d.HasErrors() {
			s.ev.note(where, "%s not evaluated: %s", name, diagText(d))
			unknown[name] = true
			continue
		}
		if !v.IsWhollyKnown() {
			unknown[name] = true
			continue
		}
		if v.IsNull() {
			continue
		}
		attrs[name] = ctyToAny(v)
	}
	for _, blk := range b.Blocks {
		switch blk.Type {
		case "lifecycle", "provisioner", "connection":
			continue
		case "dynamic":
			if len(blk.Labels) != 1 {
				continue
			}
			typ := blk.Labels[0]
			fe := blk.Body.Attributes["for_each"]
			var content *hclsyntax.Body
			for _, c := range blk.Body.Blocks {
				if c.Type == "content" {
					content = c.Body
				}
			}
			if fe == nil || content == nil {
				continue
			}
			iter := typ
			if a, ok := blk.Body.Attributes["iterator"]; ok {
				iter = hcl.ExprAsKeyword(a.Expr)
			}
			v, d := fe.Expr.Value(ctx)
			if d.HasErrors() || !v.IsWhollyKnown() || v.IsNull() || !v.CanIterateElements() {
				s.ev.note(where, "dynamic %s: for_each is not known here: left out", typ)
				unknown[typ] = true
				continue
			}
			list, _ := attrs[typ].([]any)
			for it := v.ElementIterator(); it.Next(); {
				k, e := it.Element()
				c := ctx.NewChild()
				c.Functions = ctx.Functions
				c.Variables = map[string]cty.Value{iter: cty.ObjectVal(map[string]cty.Value{"key": k, "value": e})}
				inner, _ := s.body(where+"."+typ, content, c, false)
				list = append(list, inner)
			}
			if list != nil {
				attrs[typ] = list
			}
		default:
			inner, _ := s.body(where+"."+blk.Type, blk.Body, ctx, false)
			list, _ := attrs[blk.Type].([]any)
			attrs[blk.Type] = append(list, inner)
		}
	}
	return attrs, unknown
}

// call evaluates a module call: a local child module, once per instance,
// and gives its outputs for references.
func (s *modScope) call(c *ModCall, ctx *hcl.EvalContext) cty.Value {
	where := s.where("module." + c.Name)
	child := s.m.Children[c.Name]
	if child == nil {
		s.ev.note(where, "module %s is not read here: what it makes is left out", orDefault(c.Source, "with no static source"))
		return cty.DynamicVal
	}
	keys, ok := s.instances(where, c.Count, c.ForEach, ctx)
	if !ok {
		return cty.DynamicVal
	}
	vals := map[string]cty.Value{}
	var list []cty.Value
	for _, k := range keys {
		ictx := eachCtx(ctx, k, c.Count != nil)
		given := map[string]cty.Value{}
		for _, name := range sortedKeys(c.Args) {
			v, d := c.Args[name].Expr.Value(ictx)
			if d.HasErrors() {
				s.ev.note(where, "%s not evaluated: %s", name, diagText(d))
				v = cty.DynamicVal
			}
			given[name] = v
		}
		vars, err := child.prepareVars(given)
		if err != nil {
			s.ev.note(where, "not evaluated: %v", err)
			return cty.DynamicVal
		}
		cs := &modScope{m: child, ev: s.ev, path: where + indexSuffix(stateIndexKey(k.key)), vars: vars, project: s.project, region: s.region}
		if p := child.Providers["google"]; p == nil {
			// A child inherits the default provider.
			cs.project, cs.region = s.project, s.region
		}
		outs, err := cs.run()
		if err != nil {
			s.ev.note(where, "not evaluated: %v", err)
			return cty.DynamicVal
		}
		v := cty.ObjectVal(nonEmpty(outs))
		switch k.key.(type) {
		case nil:
			return v
		case string:
			vals[k.key.(string)] = v
		default:
			list = append(list, v)
		}
	}
	if c.Count != nil {
		return cty.TupleVal(list)
	}
	return cty.ObjectVal(vals)
}

func diagText(d hcl.Diagnostics) string {
	for _, x := range d {
		if x.Severity == hcl.DiagError {
			if x.Detail != "" {
				return x.Summary + ": " + x.Detail
			}
			return x.Summary
		}
	}
	return "unknown error"
}

// moduleDirLabel is a module's directory for reports.
func moduleDirLabel(m *Module) string { return filepath.Base(filepath.Clean(m.Dir)) }
