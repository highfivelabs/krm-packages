// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Reading a Terraform module's source (BND-216, "Terraform module source"
// in the composer's authoring modes). A state holds resolved values; the
// module's HCL holds the abstraction its authors meant: which variables it
// declares (type, default, description, validation), what each resource
// argument is built from (a variable, an interpolation of several, a
// conditional, a reference to another resource or a literal), which
// resources a count or for_each multiplies or switches off, and which
// child modules it calls. The composer reads it as evidence beside the
// states (source.go), or alone to generate a chart from the variables
// (sourceonly.go).
//
// The HCL is parsed with hashicorp/hcl, Terraform's own parser; nothing
// here matches text with regular expressions.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/ext/typeexpr"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

// Module is one Terraform module directory, read from its .tf files.
type Module struct {
	Dir       string
	Variables []*ModVariable
	// Locals are the module's locals by name.
	Locals    map[string]*ModExpr
	Outputs   []*ModOutput
	Calls     []*ModCall
	Resources []*ModResource
	// Providers are the provider blocks' arguments (the default project
	// and region), by provider name; an aliased block is skipped.
	Providers map[string]map[string]*ModExpr
	// Children are the local child modules the calls name (./ or ../),
	// read too, by call name.
	Children map[string]*Module
	Findings []SpecFinding
}

// ModVariable is a variable block.
type ModVariable struct {
	Name string
	// TypeExpr is the type constraint as written ("list(string)"); Type
	// is it parsed (cty.DynamicPseudoType for "any" or none).
	TypeExpr    string
	Type        cty.Type
	Defaults    *typeexpr.Defaults
	HasDefault  bool
	Default     cty.Value
	Description string
	Sensitive   bool
	Nullable    bool
	Validations []ModValidation
}

// Required is a variable with no default: every caller sets it.
func (v *ModVariable) Required() bool { return !v.HasDefault }

// JSONType is the variable's type as a values.schema.json type.
func (v *ModVariable) JSONType() string {
	return jsonSchemaType(v.Type)
}

// DefaultJSON is the default as plain JSON-shaped Go (nil when none).
func (v *ModVariable) DefaultJSON() any {
	if !v.HasDefault || v.Default.IsNull() {
		return nil
	}
	return ctyToAny(v.Default)
}

// ModValidation is one validation block.
type ModValidation struct {
	Condition    *ModExpr
	ErrorMessage string
	// Allowed is the list a condition of the form contains([...], var.x)
	// allows, when that is the whole condition.
	Allowed []any
}

// ModOutput is an output block.
type ModOutput struct {
	Name        string
	Description string
	Value       *ModExpr
	Sensitive   bool
}

// ModCall is a module block.
type ModCall struct {
	Name    string
	Source  string
	Version string
	Count   *ModExpr
	ForEach *ModExpr
	// Args are the arguments it passes, by the child's variable name.
	Args map[string]*ModExpr
	// Local says the source is a directory beside this one (./ or ../),
	// which is read too; anything else (a registry or git address) is
	// not fetched.
	Local bool
}

// ModResource is a resource or data block.
type ModResource struct {
	Mode     string // managed or data
	Type     string
	Name     string
	Provider string // its provider meta-argument, or the type's prefix
	Count    *ModExpr
	ForEach  *ModExpr
	// Attrs are the arguments, flattened through nested blocks with
	// dots (node_config.machine_type); a dynamic block's content is
	// under its block type, with the dynamic block's for_each recorded
	// as Dynamic[<block type>].
	Attrs   map[string]*ModExpr
	Dynamic map[string]*ModExpr
	body    *hclsyntax.Body
}

// Address is the resource's address in its module, without a key.
func (r *ModResource) Address() string {
	if r.Mode == "data" {
		return "data." + r.Type + "." + r.Name
	}
	return r.Type + "." + r.Name
}

// What an expression is built from.
const (
	// ExprLiteral reads nothing: the module hardcodes it.
	ExprLiteral = "literal"
	// ExprVariable is one variable, whole (var.x, or a local that is).
	ExprVariable = "variable"
	// ExprInterpolated builds a value from variables: a template
	// ("${var.name}-nodes"), a function of them, an index into one.
	ExprInterpolated = "interpolated"
	// ExprConditional chooses between values on a condition.
	ExprConditional = "conditional"
	// ExprReference reads another resource, a data source or a module
	// call's output: wiring, not a value.
	ExprReference = "reference"
)

// ModExpr is one expression and what it is built from. Locals are
// resolved: a local that is var.x makes its readers ExprVariable.
type ModExpr struct {
	Text string
	Expr hclsyntax.Expression
	Kind string
	// Vars are the variables it reads, through locals, sorted.
	Vars []string
	// Refs are the resources, data sources and module calls it reads
	// (google_compute_network.vpc, data.x.y, module.assets), sorted.
	Refs []string
	// Each says it reads each.key/each.value or count.index: a value
	// that differs per instance of a multiplied resource.
	Each bool
}

// ReadModule reads the module in dir and the local child modules it
// calls.
func ReadModule(dir string) (*Module, error) {
	return readModule(dir, map[string]bool{})
}

func readModule(dir string, seen map[string]bool) (*Module, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if seen[abs] {
		return nil, fmt.Errorf("%s: module calls itself", dir)
	}
	seen[abs] = true
	defer delete(seen, abs)
	var files, jsonFiles []string
	for _, path := range rootFiles(dir) {
		if strings.HasSuffix(path, ".json") {
			jsonFiles = append(jsonFiles, path)
		} else {
			files = append(files, path)
		}
	}
	if len(files) == 0 && len(jsonFiles) == 0 {
		return nil, fmt.Errorf("%s: no Terraform or OpenTofu files", dir)
	}
	m := &Module{Dir: dir, Locals: map[string]*ModExpr{}, Providers: map[string]map[string]*ModExpr{}, Children: map[string]*Module{}}
	for _, f := range jsonFiles {
		m.Findings = append(m.Findings, SpecFinding{Reason: fmt.Sprintf("%s is JSON-syntax Terraform, which the source reader does not read yet; its blocks are not evidence", filepath.Base(f))})
	}
	src := map[string][]byte{}
	var bodies []*hclsyntax.Body
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		file, d := hclsyntax.ParseConfig(b, f, hcl.InitialPos)
		if d.HasErrors() {
			return nil, fmt.Errorf("%s", d.Error())
		}
		src[f] = b
		bodies = append(bodies, file.Body.(*hclsyntax.Body))
	}
	text := func(e hclsyntax.Expression) string {
		r := e.Range()
		b := src[r.Filename]
		if b == nil || r.End.Byte > len(b) {
			return ""
		}
		return string(b[r.Start.Byte:r.End.Byte])
	}
	raw := map[string]hclsyntax.Expression{}
	for _, body := range bodies {
		for _, blk := range body.Blocks {
			switch blk.Type {
			case "variable":
				v, err := readVariable(blk, text)
				if err != nil {
					return nil, err
				}
				m.Variables = append(m.Variables, v)
			case "locals":
				for _, name := range sortedAttrNames(blk.Body.Attributes) {
					raw[name] = blk.Body.Attributes[name].Expr
				}
			case "output":
				o := &ModOutput{Name: blk.Labels[0]}
				for name, a := range blk.Body.Attributes {
					switch name {
					case "value":
						o.Value = &ModExpr{Text: text(a.Expr), Expr: a.Expr}
					case "description":
						o.Description = staticString(a.Expr)
					case "sensitive":
						o.Sensitive = staticBool(a.Expr)
					}
				}
				m.Outputs = append(m.Outputs, o)
			case "module":
				c := &ModCall{Name: blk.Labels[0], Args: map[string]*ModExpr{}}
				for name, a := range blk.Body.Attributes {
					e := &ModExpr{Text: text(a.Expr), Expr: a.Expr}
					switch name {
					case "source":
						c.Source = staticString(a.Expr)
					case "version":
						c.Version = staticString(a.Expr)
					case "count":
						c.Count = e
					case "for_each":
						c.ForEach = e
					case "providers", "depends_on":
					default:
						c.Args[name] = e
					}
				}
				c.Local = strings.HasPrefix(c.Source, "./") || strings.HasPrefix(c.Source, "../")
				m.Calls = append(m.Calls, c)
			case "resource", "data":
				r := &ModResource{Mode: "managed", Type: blk.Labels[0], Name: blk.Labels[1], Attrs: map[string]*ModExpr{}, Dynamic: map[string]*ModExpr{}, body: blk.Body}
				if blk.Type == "data" {
					r.Mode = "data"
				}
				r.Provider = r.Type
				if i := strings.Index(r.Type, "_"); i > 0 {
					r.Provider = r.Type[:i]
				}
				for name, a := range blk.Body.Attributes {
					e := &ModExpr{Text: text(a.Expr), Expr: a.Expr}
					switch name {
					case "count":
						r.Count = e
					case "for_each":
						r.ForEach = e
					case "provider":
						if t, ok := a.Expr.(*hclsyntax.ScopeTraversalExpr); ok {
							r.Provider = t.Traversal.RootName()
						}
					case "depends_on":
					default:
						r.Attrs[name] = e
					}
				}
				flattenBlocks(blk.Body, "", r, text)
				m.Resources = append(m.Resources, r)
			case "provider":
				if _, aliased := blk.Body.Attributes["alias"]; aliased {
					continue
				}
				args := map[string]*ModExpr{}
				for name, a := range blk.Body.Attributes {
					args[name] = &ModExpr{Text: text(a.Expr), Expr: a.Expr}
				}
				m.Providers[blk.Labels[0]] = args
			}
		}
	}
	sort.Slice(m.Variables, func(i, j int) bool { return m.Variables[i].Name < m.Variables[j].Name })
	sort.Slice(m.Outputs, func(i, j int) bool { return m.Outputs[i].Name < m.Outputs[j].Name })
	sort.Slice(m.Calls, func(i, j int) bool { return m.Calls[i].Name < m.Calls[j].Name })

	// Locals first (they resolve through each other), then every other
	// expression through them.
	an := &analyzer{raw: raw, locals: m.Locals, busy: map[string]bool{}}
	for _, name := range sortedKeys(raw) {
		an.local(name)
	}
	for _, v := range m.Variables {
		for i := range v.Validations {
			an.fill(v.Validations[i].Condition)
		}
	}
	for _, o := range m.Outputs {
		an.fill(o.Value)
	}
	for _, c := range m.Calls {
		an.fill(c.Count)
		an.fill(c.ForEach)
		for _, e := range c.Args {
			an.fill(e)
		}
	}
	for _, r := range m.Resources {
		an.fill(r.Count)
		an.fill(r.ForEach)
		for _, e := range r.Attrs {
			an.fill(e)
		}
		for _, e := range r.Dynamic {
			an.fill(e)
		}
	}
	for _, p := range m.Providers {
		for _, e := range p {
			an.fill(e)
		}
	}
	for _, c := range m.Calls {
		if !c.Local {
			m.Findings = append(m.Findings, SpecFinding{Resource: "module." + c.Name, Reason: fmt.Sprintf("calls %s, which is not read (only local child modules are): what it makes is evidence from the states alone", orDefault(c.Source, "a module with no static source"))})
			continue
		}
		child, err := readModule(filepath.Join(dir, c.Source), seen)
		if err != nil {
			return nil, fmt.Errorf("module %s: %w", c.Name, err)
		}
		m.Children[c.Name] = child
	}
	return m, nil
}

func readVariable(blk *hclsyntax.Block, text func(hclsyntax.Expression) string) (*ModVariable, error) {
	v := &ModVariable{Name: blk.Labels[0], Type: cty.DynamicPseudoType, Nullable: true}
	for name, a := range blk.Body.Attributes {
		switch name {
		case "type":
			v.TypeExpr = text(a.Expr)
			t, defs, d := typeexpr.TypeConstraintWithDefaults(a.Expr)
			if d.HasErrors() {
				return nil, fmt.Errorf("variable %s: %s", v.Name, d.Error())
			}
			v.Type, v.Defaults = t, defs
		case "default":
			val, d := a.Expr.Value(nil)
			if d.HasErrors() {
				return nil, fmt.Errorf("variable %s: default: %s", v.Name, d.Error())
			}
			v.HasDefault, v.Default = true, val
		case "description":
			v.Description = staticString(a.Expr)
		case "sensitive":
			v.Sensitive = staticBool(a.Expr)
		case "nullable":
			v.Nullable = staticBool(a.Expr)
		}
	}
	for _, b := range blk.Body.Blocks {
		if b.Type != "validation" {
			continue
		}
		var val ModValidation
		if a, ok := b.Body.Attributes["condition"]; ok {
			val.Condition = &ModExpr{Text: text(a.Expr), Expr: a.Expr}
			val.Allowed = allowedList(a.Expr, v.Name)
		}
		if a, ok := b.Body.Attributes["error_message"]; ok {
			val.ErrorMessage = staticString(a.Expr)
		}
		v.Validations = append(v.Validations, val)
	}
	if v.HasDefault && v.Type != cty.DynamicPseudoType && !v.Default.IsNull() {
		if v.Defaults != nil {
			v.Default = v.Defaults.Apply(v.Default)
		}
		conv, err := convertTo(v.Default, v.Type)
		if err != nil {
			return nil, fmt.Errorf("variable %s: default: %w", v.Name, err)
		}
		v.Default = conv
	}
	return v, nil
}

// allowedList reads contains([...], var.<name>), the usual enumeration.
func allowedList(e hclsyntax.Expression, name string) []any {
	call, ok := e.(*hclsyntax.FunctionCallExpr)
	if !ok || call.Name != "contains" || len(call.Args) != 2 {
		return nil
	}
	if t, ok := call.Args[1].(*hclsyntax.ScopeTraversalExpr); !ok || traversalName(t.Traversal) != "var."+name {
		return nil
	}
	list, d := call.Args[0].Value(nil)
	if d.HasErrors() || !list.CanIterateElements() {
		return nil
	}
	out, _ := ctyToAny(list).([]any)
	return out
}

// flattenBlocks records a nested block's arguments under its path.
func flattenBlocks(body *hclsyntax.Body, prefix string, r *ModResource, text func(hclsyntax.Expression) string) {
	for _, b := range body.Blocks {
		switch b.Type {
		case "lifecycle", "provisioner", "connection":
			continue
		}
		typ, inner := b.Type, b.Body
		if b.Type == "dynamic" && len(b.Labels) == 1 {
			typ = b.Labels[0]
			if a, ok := b.Body.Attributes["for_each"]; ok {
				r.Dynamic[prefix+typ] = &ModExpr{Text: text(a.Expr), Expr: a.Expr}
			}
			inner = nil
			for _, c := range b.Body.Blocks {
				if c.Type == "content" {
					inner = c.Body
				}
			}
			if inner == nil {
				continue
			}
		}
		p := prefix + typ + "."
		for name, a := range inner.Attributes {
			r.Attrs[p+name] = &ModExpr{Text: text(a.Expr), Expr: a.Expr}
		}
		flattenBlocks(inner, p, r, text)
	}
}

// analyzer fills in what each expression reads, resolving locals.
type analyzer struct {
	raw    map[string]hclsyntax.Expression
	locals map[string]*ModExpr
	busy   map[string]bool
}

func (a *analyzer) local(name string) *ModExpr {
	if e, ok := a.locals[name]; ok {
		return e
	}
	x, ok := a.raw[name]
	if !ok || a.busy[name] {
		return nil
	}
	a.busy[name] = true
	e := &ModExpr{Expr: x}
	a.fill(e)
	delete(a.busy, name)
	a.locals[name] = e
	return e
}

func (a *analyzer) fill(e *ModExpr) {
	if e == nil || e.Expr == nil || e.Kind != "" {
		return
	}
	vars, refs := map[string]bool{}, map[string]bool{}
	for _, t := range e.Expr.Variables() {
		switch root := t.RootName(); root {
		case "var":
			if n := attrStep(t, 1); n != "" {
				vars[n] = true
			}
		case "local":
			if l := a.local(attrStep(t, 1)); l != nil {
				for _, v := range l.Vars {
					vars[v] = true
				}
				for _, r := range l.Refs {
					refs[r] = true
				}
				e.Each = e.Each || l.Each
			}
		case "each", "count":
			e.Each = true
		case "path", "terraform", "self":
		case "module":
			refs["module."+attrStep(t, 1)] = true
		case "data":
			refs["data."+attrStep(t, 1)+"."+attrStep(t, 2)] = true
		default:
			// A resource: <type>.<name>. A name local to a for
			// expression or a dynamic block's iterator is not one.
			if strings.Contains(root, "_") && attrStep(t, 1) != "" {
				refs[root+"."+attrStep(t, 1)] = true
			}
		}
	}
	e.Vars, e.Refs = sortedKeys(vars), sortedKeys(refs)
	e.Kind = a.kind(e.Expr, e)
}

// kind says what the expression is built from (see the Expr constants).
func (a *analyzer) kind(x hclsyntax.Expression, e *ModExpr) string {
	if len(e.Refs) > 0 {
		return ExprReference
	}
	if len(e.Vars) == 0 {
		return ExprLiteral
	}
	switch t := unwrap(x).(type) {
	case *hclsyntax.ScopeTraversalExpr:
		switch t.Traversal.RootName() {
		case "var":
			if len(t.Traversal) == 2 {
				return ExprVariable
			}
		case "local":
			if l := a.local(attrStep(t.Traversal, 1)); l != nil && len(t.Traversal) == 2 {
				return a.kind(l.Expr, l)
			}
		}
	case *hclsyntax.ConditionalExpr:
		return ExprConditional
	}
	return ExprInterpolated
}

// unwrap removes parentheses and a template that is only one expression
// ("${var.x}").
func unwrap(x hclsyntax.Expression) hclsyntax.Expression {
	for {
		switch t := x.(type) {
		case *hclsyntax.ParenthesesExpr:
			x = t.Expression
		case *hclsyntax.TemplateWrapExpr:
			x = t.Wrapped
		default:
			return x
		}
	}
}

// VarOf names the variable an expression is, whole ("" when it is not
// one variable).
func (e *ModExpr) VarOf() string {
	if e == nil || e.Kind != ExprVariable || len(e.Vars) != 1 {
		return ""
	}
	return e.Vars[0]
}

func attrStep(t hcl.Traversal, i int) string {
	if len(t) <= i {
		return ""
	}
	if s, ok := t[i].(hcl.TraverseAttr); ok {
		return s.Name
	}
	return ""
}

func traversalName(t hcl.Traversal) string {
	parts := []string{t.RootName()}
	for _, s := range t[1:] {
		if a, ok := s.(hcl.TraverseAttr); ok {
			parts = append(parts, a.Name)
		}
	}
	return strings.Join(parts, ".")
}

func staticString(e hclsyntax.Expression) string {
	v, d := e.Value(nil)
	if d.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.String {
		return ""
	}
	return v.AsString()
}

func staticBool(e hclsyntax.Expression) bool {
	v, d := e.Value(nil)
	if d.HasErrors() || v.IsNull() || !v.IsKnown() || v.Type() != cty.Bool {
		return false
	}
	return v.True()
}

// Variable gives a declared variable by name.
func (m *Module) Variable(name string) *ModVariable {
	for _, v := range m.Variables {
		if v.Name == name {
			return v
		}
	}
	return nil
}

// Resource gives a resource or data block by its address in the module.
func (m *Module) Resource(addr string) *ModResource {
	for _, r := range m.Resources {
		if r.Address() == addr {
			return r
		}
	}
	return nil
}

// Call gives a module block by name.
func (m *Module) Call(name string) *ModCall {
	for _, c := range m.Calls {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Conditionals are the resources and calls a count or for_each switches
// on or multiplies, with the variables that decide it.
func (m *Module) Conditionals() map[string][]string {
	out := map[string][]string{}
	for _, r := range m.Resources {
		for _, e := range []*ModExpr{r.Count, r.ForEach} {
			if e != nil {
				out[r.Address()] = e.Vars
			}
		}
	}
	for _, c := range m.Calls {
		for _, e := range []*ModExpr{c.Count, c.ForEach} {
			if e != nil {
				out["module."+c.Name] = e.Vars
			}
		}
	}
	return out
}

// NamesFrom are the variables a resource's name is built from: those an
// argument called name, or ending in _name or _id (account_id), reads,
// here or in a local child module through its caller's arguments.
func (m *Module) NamesFrom() map[string]bool {
	out := map[string]bool{}
	nameArg := func(a string) bool {
		return a == "name" || strings.HasSuffix(a, "_name") || strings.HasSuffix(a, "_id") && a != "project_id"
	}
	for _, r := range m.Resources {
		for a, e := range r.Attrs {
			if nameArg(a) {
				for _, v := range e.Vars {
					out[v] = true
				}
			}
		}
	}
	for _, c := range m.Calls {
		child := m.Children[c.Name]
		if child == nil {
			continue
		}
		for cv := range child.NamesFrom() {
			if arg := c.Args[cv]; arg != nil {
				for _, v := range arg.Vars {
					out[v] = true
				}
			}
		}
	}
	return out
}
