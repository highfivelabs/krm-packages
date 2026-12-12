// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Module source as evidence beside the states (BND-216, "State plus module
// source"). The states say what each instance holds; the source says what
// the module's authors made configurable and how each value is built. The
// two together answer what neither can alone:
//
//   - Each instance's inputs, recovered from its state: an argument that
//     is a variable gives the variable's value; a template
//     ("${var.name}-nodes") is matched against the value to recover the
//     variables in it; a conditional count (var.x ? 1 : 0) gives x from
//     whether the resource exists. A child module's variable, once
//     recovered, is matched against the argument its caller passes.
//   - Each declared variable against the fleet: it varies (a confirmed
//     value), it is the same in every instance (unused flexibility: a
//     question for the customer), or no state shows it.
//   - What varies but no variable explains: evaluating the source with an
//     instance's recovered inputs gives what Terraform would hold; an
//     argument the state holds differently is drift (changed outside
//     Terraform, or by an older version of the module).
//   - Derived or coincidence: a field built by interpolation of variables
//     is derived, however few instances there are (Explain).

import (
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// Inference is one instance's inputs, recovered from its state.
type Inference struct {
	// Values are the root module's variables by name, for those the
	// state shows.
	Values map[string]any
	// From names where each value was read (the first argument that
	// gave it).
	From map[string]string
	// Conflicts are arguments that give a variable two values: the
	// state does not match the source there.
	Conflicts []SpecFinding
	// Unread are the resources the state holds inside module calls the
	// source reader does not read (a registry or git module).
	Unread []string
	// Unknown are the resources the state holds that the source does not
	// declare at all.
	Unknown []string
}

// infScope is one module instance in a state: the root, or a call's
// instance (module.assets[0]).
type infScope struct {
	m      *Module
	path   string
	parent *infScope
	call   *ModCall
	vals   map[string]cty.Value
	from   map[string]string
	// res holds the state's instances by resource address in this scope,
	// by instance key.
	res map[string]map[string]map[string]any
	// calls holds the instance keys seen per call.
	calls map[string]map[string]bool
}

// obs is an expression in a scope and the value the state holds for it.
type obs struct {
	s     *infScope
	where string
	e     *ModExpr
	x     hclsyntax.Expression
	value cty.Value
	done  bool
}

// Infer recovers one state's inputs to the module.
func (m *Module) Infer(st *State) *Inference {
	inf := &Inference{Values: map[string]any{}, From: map[string]string{}}
	root := &infScope{m: m, vals: map[string]cty.Value{}, from: map[string]string{}, res: map[string]map[string]map[string]any{}, calls: map[string]map[string]bool{}}
	scopes := map[string]*infScope{"": root}
	for _, r := range st.Instances() {
		if r.Mode != "managed" {
			continue
		}
		s, ok := scopeFor(root, scopes, r.Module)
		if !ok {
			inf.Unread = append(inf.Unread, r.Address)
			continue
		}
		addr := r.Type + "." + r.Name
		if s.m.Resource(addr) == nil {
			inf.Unknown = append(inf.Unknown, r.Address)
			continue
		}
		if s.res[addr] == nil {
			s.res[addr] = map[string]map[string]any{}
		}
		s.res[addr][keyOf(r.Address)] = r.Attrs
	}

	var all []*obs
	add := func(o *obs) { all = append(all, o) }
	for _, path := range sortedKeys(scopes) {
		s := scopes[path]
		for _, r := range s.m.Resources {
			if r.Mode != "managed" {
				continue
			}
			addr := r.Address()
			insts := s.res[addr]
			where := joinAddr(s.path, addr)
			switch {
			case r.Count != nil:
				add(&obs{s: s, where: where + " (count)", e: r.Count, x: r.Count.Expr, value: cty.NumberIntVal(int64(len(insts)))})
			case r.ForEach != nil:
				add(&obs{s: s, where: where + " (for_each)", e: r.ForEach, x: r.ForEach.Expr, value: keySet(insts)})
			}
			// The provider's default project and region, where the
			// resource leaves them to it: every instance's state holds
			// the provider block's value.
			if p := s.m.Providers[r.Provider]; p != nil {
				for _, k := range sortedKeys(insts) {
					for _, arg := range []string{"project", "region"} {
						e := p[arg]
						if e == nil || r.Attrs[arg] != nil || len(e.Vars) == 0 || len(e.Refs) > 0 {
							continue
						}
						if v, ok := insts[k][arg].(string); ok && v != "" {
							add(&obs{s: s, where: where + " (provider " + arg + ")", e: e, x: e.Expr, value: cty.StringVal(v)})
						}
					}
					break
				}
			}
			// Arguments of a single instance (a multiplied resource's
			// differ per instance through each/count).
			if len(insts) != 1 {
				continue
			}
			var attrs map[string]any
			for _, a := range insts {
				attrs = a
			}
			for _, p := range sortedKeys(r.Attrs) {
				e := r.Attrs[p]
				if e.Each || len(e.Vars) == 0 || len(e.Refs) > 0 {
					continue
				}
				v, ok := attrAt(attrs, p)
				if !ok {
					continue
				}
				cv, err := anyToCty(v, cty.DynamicPseudoType)
				if err != nil {
					continue
				}
				add(&obs{s: s, where: where + "." + p, e: e, x: e.Expr, value: cv})
			}
		}
		for _, c := range s.m.Calls {
			n := int64(len(s.calls[c.Name]))
			switch {
			case c.Count != nil:
				add(&obs{s: s, where: joinAddr(s.path, "module."+c.Name) + " (count)", e: c.Count, x: c.Count.Expr, value: cty.NumberIntVal(n)})
			case c.ForEach != nil:
				keys := map[string]map[string]any{}
				for k := range s.calls[c.Name] {
					keys[k] = nil
				}
				add(&obs{s: s, where: joinAddr(s.path, "module."+c.Name) + " (for_each)", e: c.ForEach, x: c.ForEach.Expr, value: keySet(keys)})
			}
		}
	}

	// Invert until nothing more is learned. A child scope's variable,
	// once known, becomes an observation of its caller's argument.
	for progress := true; progress; {
		progress = false
		for _, o := range all {
			if o.done {
				continue
			}
			got, ok := invert(o.s, o.x, o.value)
			if !ok {
				continue
			}
			o.done = true
			for _, name := range sortedKeys(got) {
				v := got[name]
				if mv := o.s.m.Variable(name); mv != nil && mv.Type != cty.DynamicPseudoType {
					c, err := convertTo(v, mv.Type)
					if err != nil {
						continue
					}
					v = c
				}
				if old, ok := o.s.vals[name]; ok {
					if mv := o.s.m.Variable(name); !old.RawEquals(v) && (mv == nil || !mv.Sensitive) {
						inf.Conflicts = append(inf.Conflicts, SpecFinding{Resource: o.where, Reason: fmt.Sprintf("gives var.%s %s, but %s gives %s: the state does not match the source", name, ctyText(v), o.s.from[name], ctyText(old))})
					}
					continue
				}
				o.s.vals[name] = v
				o.s.from[name] = o.where
				progress = true
				if o.s.parent != nil {
					if arg := o.s.call.Args[name]; arg != nil && len(arg.Refs) == 0 && !arg.Each {
						all = append(all, &obs{s: o.s.parent, where: joinAddr(o.s.parent.path, "module."+o.s.call.Name+"."+name), e: arg, x: arg.Expr, value: v})
					}
				}
			}
		}
	}
	for name, v := range root.vals {
		if mv := m.Variable(name); mv != nil && mv.Sensitive {
			continue
		}
		inf.Values[name] = ctyToAny(v)
		inf.From[name] = root.from[name]
	}
	sort.Strings(inf.Unread)
	sort.Strings(inf.Unknown)
	return inf
}

// scopeFor finds (or makes) the scope of a state module path, through the
// local child modules; ok is false inside a call that is not read.
func scopeFor(root *infScope, scopes map[string]*infScope, module string) (*infScope, bool) {
	if s, ok := scopes[module]; ok {
		return s, true
	}
	s := root
	path := ""
	for _, step := range moduleSteps(module) {
		c := s.m.Call(step.name)
		if c == nil {
			return nil, false
		}
		if s.calls[c.Name] == nil {
			s.calls[c.Name] = map[string]bool{}
		}
		s.calls[c.Name][step.key] = true
		path = joinAddr(path, "module."+step.name+step.key)
		child := s.m.Children[c.Name]
		if child == nil {
			return nil, false
		}
		next, ok := scopes[path]
		if !ok {
			next = &infScope{m: child, path: path, parent: s, call: c, vals: map[string]cty.Value{}, from: map[string]string{}, res: map[string]map[string]map[string]any{}, calls: map[string]map[string]bool{}}
			scopes[path] = next
		}
		s = next
	}
	return s, true
}

type modStep struct{ name, key string }

// moduleSteps splits module.a[0].module.b["x"] (and an address under
// it) into its calls: (a, [0]), (b, ["x"]).
func moduleSteps(addr string) []modStep {
	steps, _ := splitModules(addr)
	return steps
}

// splitModules splits an address into its module calls and the rest.
func splitModules(addr string) ([]modStep, string) {
	var out []modStep
	rest := addr
	for strings.HasPrefix(rest, "module.") {
		rest = strings.TrimPrefix(rest, "module.")
		i := strings.IndexAny(rest, ".[")
		if i < 0 {
			out = append(out, modStep{rest, ""})
			return out, ""
		}
		st := modStep{name: rest[:i]}
		rest = rest[i:]
		if strings.HasPrefix(rest, "[") {
			end := closingBracket(rest)
			if end < 0 {
				return out, rest
			}
			st.key, rest = rest[:end+1], rest[end+1:]
		}
		out = append(out, st)
		rest = strings.TrimPrefix(rest, ".")
	}
	return out, rest
}

// closingBracket is the index of the ] closing s[0], skipping quoted text.
func closingBracket(s string) int {
	inStr := false
	for i := 1; i < len(s); i++ {
		switch {
		case inStr && s[i] == '\\':
			i++
		case s[i] == '"':
			inStr = !inStr
		case !inStr && s[i] == ']':
			return i
		}
	}
	return -1
}

func joinAddr(a, b string) string {
	if a == "" {
		return b
	}
	return a + "." + b
}

// keyOf is an instance address's key ([0], ["a"]), or "".
func keyOf(addr string) string {
	if !strings.HasSuffix(addr, "]") {
		return ""
	}
	depth := 0
	for i := len(addr) - 1; i >= 0; i-- {
		switch addr[i] {
		case ']':
			depth++
		case '[':
			depth--
			if depth == 0 {
				return addr[i:]
			}
		}
	}
	return ""
}

// keySet is the for_each keys of instances, as Terraform's set of strings.
func keySet(insts map[string]map[string]any) cty.Value {
	var keys []cty.Value
	for _, k := range sortedKeys(insts) {
		var s string
		if err := jsonUnmarshalStr(strings.TrimSuffix(strings.TrimPrefix(k, "["), "]"), &s); err != nil {
			continue
		}
		keys = append(keys, cty.StringVal(s))
	}
	if len(keys) == 0 {
		return cty.SetValEmpty(cty.String)
	}
	return cty.SetVal(keys)
}

// attrAt reads a flattened argument path (node_config.machine_type) from
// state attributes; a nested block must hold exactly one element.
func attrAt(attrs map[string]any, path string) (any, bool) {
	var cur any = attrs
	for _, k := range strings.Split(path, ".") {
		if l, ok := cur.([]any); ok {
			if len(l) != 1 {
				return nil, false
			}
			cur = l[0]
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		cur, ok = m[k]
		if !ok || cur == nil {
			return nil, false
		}
	}
	return cur, true
}

// invert recovers the variables an expression reads from the value it
// gave, when the expression determines them: ok is false when it does
// not (yet).
func invert(s *infScope, x hclsyntax.Expression, value cty.Value) (map[string]cty.Value, bool) {
	if !value.IsKnown() || value.IsNull() {
		return nil, false
	}
	ctx := s.ctx()
	// Everything it reads is known: nothing to learn.
	if v, d := x.Value(ctx); !d.HasErrors() && v.IsWhollyKnown() {
		return nil, true
	}
	switch t := unwrap(x).(type) {
	case *hclsyntax.ScopeTraversalExpr:
		switch t.Traversal.RootName() {
		case "var":
			if len(t.Traversal) == 2 {
				return map[string]cty.Value{attrStep(t.Traversal, 1): value}, true
			}
		case "local":
			if l := s.m.Locals[attrStep(t.Traversal, 1)]; l != nil && len(t.Traversal) == 2 {
				return invert(s, l.Expr, value)
			}
		}
	case *hclsyntax.TemplateExpr:
		if value.Type() != cty.String {
			return nil, false
		}
		return invertTemplate(s, t, value.AsString())
	case *hclsyntax.ConditionalExpr:
		cond, ok := unwrap(t.Condition).(*hclsyntax.ScopeTraversalExpr)
		negate := false
		if !ok {
			if u, isNot := unwrap(t.Condition).(*hclsyntax.UnaryOpExpr); isNot && u.Op == hclsyntax.OpLogicalNot {
				cond, ok = unwrap(u.Val).(*hclsyntax.ScopeTraversalExpr)
				negate = true
			}
		}
		if !ok {
			return nil, false
		}
		a, da := t.TrueResult.Value(ctx)
		b, db := t.FalseResult.Value(ctx)
		if da.HasErrors() || db.HasErrors() || !a.IsWhollyKnown() || !b.IsWhollyKnown() {
			return nil, false
		}
		ea, eb := equalish(a, value), equalish(b, value)
		if ea == eb {
			return nil, false
		}
		return invert(s, cond, cty.BoolVal(ea != negate))
	case *hclsyntax.FunctionCallExpr:
		if (t.Name == "toset" || t.Name == "tolist") && len(t.Args) == 1 && value.CanIterateElements() {
			var elems []cty.Value
			for it := value.ElementIterator(); it.Next(); {
				_, e := it.Element()
				elems = append(elems, e)
			}
			v := cty.ListValEmpty(cty.String)
			if len(elems) > 0 {
				v = cty.TupleVal(elems)
			}
			return invert(s, t.Args[0], v)
		}
	}
	return nil, false
}

func equalish(a, b cty.Value) bool {
	if a.RawEquals(b) {
		return true
	}
	c, err := convertTo(a, b.Type())
	return err == nil && c.RawEquals(b)
}

// invertTemplate matches a template against the string it made. Each
// part that is a variable not yet known becomes a capture; known parts
// and literals must match exactly; anything else matches any text. The
// match must be unambiguous: the shortest and the longest captures agree.
func invertTemplate(s *infScope, t *hclsyntax.TemplateExpr, value string) (map[string]cty.Value, bool) {
	ctx := s.ctx()
	var lazy, greedy strings.Builder
	var names []string
	for _, p := range flattenTemplate(s, t.Parts) {
		if lit, ok := p.(*hclsyntax.LiteralValueExpr); ok && lit.Val.Type() == cty.String {
			q := regexp.QuoteMeta(lit.Val.AsString())
			lazy.WriteString(q)
			greedy.WriteString(q)
			continue
		}
		if v, d := p.Value(ctx); !d.HasErrors() && v.IsWhollyKnown() && !v.IsNull() {
			if c, err := convertTo(v, cty.String); err == nil {
				q := regexp.QuoteMeta(c.AsString())
				lazy.WriteString(q)
				greedy.WriteString(q)
				continue
			}
		}
		if tr, ok := unwrap(p).(*hclsyntax.ScopeTraversalExpr); ok && tr.Traversal.RootName() == "var" && len(tr.Traversal) == 2 {
			names = append(names, attrStep(tr.Traversal, 1))
			lazy.WriteString("(.+?)")
			greedy.WriteString("(.+)")
			continue
		}
		lazy.WriteString("(?:.*?)")
		greedy.WriteString("(?:.*)")
	}
	if len(names) == 0 {
		return nil, false
	}
	ml := regexp.MustCompile("^" + lazy.String() + "$").FindStringSubmatch(value)
	mg := regexp.MustCompile("^" + greedy.String() + "$").FindStringSubmatch(value)
	if ml == nil || mg == nil || !reflect.DeepEqual(ml, mg) {
		return nil, false
	}
	out := map[string]cty.Value{}
	for i, n := range names {
		v := cty.StringVal(ml[i+1])
		if old, ok := out[n]; ok && !old.RawEquals(v) {
			return nil, false
		}
		out[n] = v
	}
	return out, true
}

// flattenTemplate inlines a part that is a local holding a template, so
// "${local.base}-x" matches like the template it stands for.
func flattenTemplate(s *infScope, parts []hclsyntax.Expression) []hclsyntax.Expression {
	var out []hclsyntax.Expression
	for _, p := range parts {
		if tr, ok := unwrap(p).(*hclsyntax.ScopeTraversalExpr); ok && tr.Traversal.RootName() == "local" && len(tr.Traversal) == 2 {
			if l := s.m.Locals[attrStep(tr.Traversal, 1)]; l != nil {
				if inner, ok := unwrap(l.Expr).(*hclsyntax.TemplateExpr); ok {
					out = append(out, flattenTemplate(s, inner.Parts)...)
					continue
				}
				out = append(out, l.Expr)
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// ctx evaluates with the variables known so far; the rest are unknown.
func (s *infScope) ctx() *hcl.EvalContext {
	vars := map[string]cty.Value{}
	for _, v := range s.m.Variables {
		if x, ok := s.vals[v.Name]; ok {
			vars[v.Name] = x
		} else {
			vars[v.Name] = cty.UnknownVal(v.Type)
		}
	}
	ctx := &hcl.EvalContext{Variables: map[string]cty.Value{"var": cty.ObjectVal(vars)}, Functions: modFuncs}
	locals := map[string]cty.Value{}
	for _, name := range sortedKeys(s.m.Locals) {
		if len(s.m.Locals[name].Refs) > 0 {
			locals[name] = cty.DynamicVal
			continue
		}
		// Locals reading locals: evaluate in a few passes.
		locals[name] = cty.DynamicVal
	}
	for pass := 0; pass < 4; pass++ {
		ctx.Variables["local"] = cty.ObjectVal(nonEmpty(locals))
		for _, name := range sortedKeys(s.m.Locals) {
			if len(s.m.Locals[name].Refs) > 0 {
				continue
			}
			if v, d := s.m.Locals[name].Expr.Value(ctx); !d.HasErrors() {
				locals[name] = v
			}
		}
	}
	ctx.Variables["local"] = cty.ObjectVal(nonEmpty(locals))
	return ctx
}

func ctyText(v cty.Value) string {
	return fmt.Sprintf("%v", jsonText(ctyToAny(v)))
}

// CallStates re-roots what a state holds inside one root module call
// (module.<call>, each of its instances) as states of the called module,
// so a chart composed per call can be read against the child module's own
// source. The keys are the call's instance keys ("" without count or
// for_each, else [0], ["a"]).
func CallStates(st *State, call string) map[string]*State {
	out := map[string]*State{}
	for _, r := range st.Resources {
		steps, _ := splitModules(r.Module + ".x")
		if len(steps) == 0 || steps[0].name != call {
			continue
		}
		key := steps[0].key
		prefix := "module." + call + key
		rest := strings.TrimPrefix(strings.TrimPrefix(r.Module, prefix), ".")
		ns := out[key]
		if ns == nil {
			ns = &State{Version: st.Version, TerraformVersion: st.TerraformVersion, Tool: st.Tool, Form: st.Form}
			out[key] = ns
		}
		c := r
		c.Module = rest
		ns.Resources = append(ns.Resources, c)
	}
	return out
}
