// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// Variable evidence statuses: what the fleet shows of a declared variable.
const (
	// VarVaries: instances set it differently. A confirmed value, with
	// the declared type, default and description.
	VarVaries = "varies"
	// VarConstant: every instance that shows it holds the same value.
	// Unused flexibility: kept as an optional value, and asked about.
	VarConstant = "constant"
	// VarUnobserved: no state shows its value (it reaches no argument
	// the states hold, or only outputs).
	VarUnobserved = "unobserved"
	// VarSensitive: declared sensitive, so never read.
	VarSensitive = "sensitive"
)

// Source finding kinds.
const (
	// FindingDrift: an argument the source sets holds, in a state, what
	// the source does not give for that instance's inputs: changed
	// outside Terraform, or by another version of the module.
	FindingDrift = "drift"
	// FindingUndeclared: a field varies across the fleet and no declared
	// variable explains it.
	FindingUndeclared = "varies-undeclared"
	// FindingNotInSource: a state holds a resource the source does not
	// declare.
	FindingNotInSource = "not-in-source"
	// FindingUnreadModule: a state holds resources inside a module call
	// the source reader does not read; a parent's arguments or the
	// module's own code set them.
	FindingUnreadModule = "unread-module"
	// FindingConflict: two arguments of one state give one variable two
	// values.
	FindingConflict = "conflict"
	// FindingNotInferred: a required variable no argument shows, so the
	// instance cannot be checked against the source.
	FindingNotInferred = "not-inferred"
)

// SourceEvidence is a module's source read against a fleet of its states.
type SourceEvidence struct {
	Module    *Module                              `json:"-"`
	Instances []string                             `json:"instances"`
	Inferred  map[string]*Inference                `json:"inferred"`
	Variables []VarEvidence                        `json:"variables"`
	Findings  []SourceFinding                      `json:"findings,omitempty"`
	Questions []SourceQuestion                     `json:"questions,omitempty"`
	attrs     map[string]map[string]map[string]any // instance -> address -> attributes
}

// VarEvidence is one declared variable against the fleet.
type VarEvidence struct {
	Name        string         `json:"name"`
	Type        string         `json:"type,omitempty"`
	Required    bool           `json:"required,omitempty"`
	Default     any            `json:"default,omitempty"`
	Description string         `json:"description,omitempty"`
	Allowed     []any          `json:"allowed,omitempty"`
	Status      string         `json:"status"`
	Observed    map[string]any `json:"observed,omitempty"`
	// From is where the value was read in the first instance that shows
	// it.
	From string `json:"from,omitempty"`
	// Structural says it decides a count or for_each: which resources
	// exist, or how many.
	Structural bool `json:"structural,omitempty"`
	// Placement says the house rules make it a value whatever the fleet
	// shows (a project, region, zone, network, subnetwork, environment or
	// codename): never asked about.
	Placement bool `json:"placement,omitempty"`
	// Value is the chart value that carries the variable; NotExposed says
	// why none does. One of the two is set on a composed chart.
	Value      string `json:"value,omitempty"`
	NotExposed string `json:"notExposed,omitempty"`
}

// placementVar is a variable the house rules always expose, by what its
// name ends with: project_id, region, gke_zone, network_name, subnetwork,
// env. network_description is not one.
func placementVar(name string) bool {
	return placementNoun(name) != ""
}

// placementNoun is the placement value a variable's name ends with
// (projectId, region, network, subnetwork, environment, codeName), or "".
func placementNoun(name string) string {
	n := strings.ToLower(name)
	for _, sfx := range []string{"_self_link", "_name", "_id"} {
		if strings.HasSuffix(n, sfx) && len(n) > len(sfx) {
			n = strings.TrimSuffix(n, sfx)
			break
		}
	}
	words := strings.Split(n, "_")
	last := words[len(words)-1]
	if n == "code" || last == "codename" {
		return "codeName"
	}
	switch last {
	case "project":
		return "projectId"
	case "region", "zone":
		return "region"
	case "network", "vpc":
		return "network"
	case "subnetwork", "subnet":
		return "subnetwork"
	case "environment", "env":
		return "environment"
	}
	return ""
}

// SourceFinding is something the source and the states disagree on.
type SourceFinding struct {
	Kind     string `json:"kind"`
	Instance string `json:"instance,omitempty"`
	Resource string `json:"resource,omitempty"`
	Path     string `json:"path,omitempty"`
	Reason   string `json:"reason"`
}

// SourceQuestion is something to ask the customer, machine-readable so an
// agent can ask it and apply the answer.
type SourceQuestion struct {
	ID        string   `json:"id"`
	Kind      string   `json:"kind"`
	Text      string   `json:"text"`
	Variables []string `json:"variables"`
	Options   []string `json:"options"`
	// Default is the option the composer applied; an answer replaces it.
	Default string `json:"default"`
}

// Question options for unused flexibility.
const (
	OptionKeepOptional = "keep-optional" // an optional value with the declared default
	OptionFix          = "fix"           // hardcode the fleet's value; drop the value
	OptionRequire      = "require"       // a value every instance must set
)

// Evidence reads the source against a fleet of states (by instance name).
func (m *Module) Evidence(states map[string]*State) *SourceEvidence {
	ev := &SourceEvidence{Module: m, Inferred: map[string]*Inference{}, attrs: map[string]map[string]map[string]any{}}
	ev.Instances = sortedKeys(states)
	for _, name := range ev.Instances {
		st := states[name]
		inf := m.Infer(st)
		ev.Inferred[name] = inf
		ev.attrs[name] = map[string]map[string]any{}
		for _, r := range st.Instances() {
			if r.Mode == "managed" {
				ev.attrs[name][r.Address] = r.Attrs
			}
		}
		for _, c := range inf.Conflicts {
			ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingConflict, Instance: name, Resource: c.Resource, Reason: c.Reason})
		}
		for _, a := range inf.Unknown {
			ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingNotInSource, Instance: name, Resource: a, Reason: "the state holds it, but the source declares no such resource: imported, made by another version of the module, or left behind"})
		}
		unread := map[string]int{}
		for _, a := range inf.Unread {
			unread[moduleOf(a)]++
		}
		for _, mod := range sortedKeys(unread) {
			src := ""
			if c := m.Call(firstCall(mod)); c != nil {
				src = " (" + c.Source + ")"
			}
			ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingUnreadModule, Instance: name, Resource: mod, Reason: fmt.Sprintf("%d resources inside %s%s, which is not read: its arguments from this module, or the module's own code, set them; they are evidence from the states alone", unread[mod], mod, src)})
		}
		ev.drift(name, st, inf)
	}

	structural := map[string]bool{}
	for _, vars := range m.Conditionals() {
		for _, v := range vars {
			structural[v] = true
		}
	}
	for _, v := range m.Variables {
		ve := VarEvidence{Name: v.Name, Type: orDefault(v.TypeExpr, "any"), Required: v.Required(), Default: v.DefaultJSON(),
			Description: v.Description, Observed: map[string]any{}, Structural: structural[v.Name], Placement: placementVar(v.Name)}
		for _, val := range v.Validations {
			if val.Allowed != nil {
				ve.Allowed = val.Allowed
			}
		}
		if v.Sensitive {
			// Its default and what any state shows of it are never read
			// into the evidence, which the chart keeps.
			ve.Status, ve.Default, ve.Allowed, ve.Observed = VarSensitive, nil, nil, nil
			ev.Variables = append(ev.Variables, ve)
			continue
		}
		for _, inst := range ev.Instances {
			if x, ok := ev.Inferred[inst].Values[v.Name]; ok {
				ve.Observed[inst] = x
				if ve.From == "" {
					ve.From = ev.Inferred[inst].From[v.Name]
				}
			}
		}
		switch {
		case len(ve.Observed) == 0:
			ve.Status = VarUnobserved
		case allEqual(ve.Observed):
			ve.Status = VarConstant
		default:
			ve.Status = VarVaries
		}
		ev.Variables = append(ev.Variables, ve)
	}
	ev.questions()
	return ev
}

// drift evaluates the source with an instance's inputs and compares the
// arguments the source sets with what the state holds.
func (ev *SourceEvidence) drift(inst string, st *State, inf *Inference) {
	var missing []string
	for _, v := range ev.Module.Variables {
		if _, ok := inf.Values[v.Name]; !ok && v.Required() {
			missing = append(missing, v.Name)
		}
	}
	if len(missing) > 0 {
		ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingNotInferred, Instance: inst, Reason: fmt.Sprintf("no argument in the state shows %s, so the instance is not checked against the source", strings.Join(missing, ", "))})
		return
	}
	model, err := ev.Module.Evaluate(inf.Values)
	if err != nil {
		ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingDrift, Instance: inst, Reason: fmt.Sprintf("the inputs read from the state are refused by the source: %v", err)})
		return
	}
	held := ev.attrs[inst]
	for _, r := range model.State.Instances() {
		src := sourceResource(ev.Module, r.Module, r.Type+"."+r.Name)
		if src == nil {
			continue
		}
		got, ok := held[r.Address]
		if !ok {
			ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingDrift, Instance: inst, Resource: r.Address,
				Reason: "the source makes it for this instance's inputs, but the state does not hold it"})
			continue
		}
		for _, p := range sortedKeys(src.Attrs) {
			want, wok := attrAt(r.Attrs, p)
			have, hok := attrAt(got, p)
			if !wok && !hok {
				continue
			}
			if wok && hok && sameValue(want, have) {
				continue
			}
			if !wok {
				// The source leaves it unknown (computed), or its
				// block holds several elements: not compared.
				continue
			}
			e := src.Attrs[p]
			ev.Findings = append(ev.Findings, SourceFinding{Kind: FindingDrift, Instance: inst, Resource: r.Address, Path: p,
				Reason: fmt.Sprintf("holds %s, but the source (%s = %s) gives %s for this instance's inputs", jsonText(have), p, e.Text, jsonText(want))})
		}
	}
}

// sourceResource finds a resource block by a state module path and
// address, through the local child modules.
func sourceResource(m *Module, module, addr string) *ModResource {
	for _, st := range moduleSteps(module) {
		m = m.Children[st.name]
		if m == nil {
			return nil
		}
	}
	return m.Resource(addr)
}

func moduleOf(addr string) string {
	steps := moduleSteps(addr)
	var parts []string
	for _, s := range steps {
		parts = append(parts, "module."+s.name+s.key)
	}
	return strings.Join(parts, ".")
}

func firstCall(module string) string {
	if s := moduleSteps(module); len(s) > 0 {
		return s[0].name
	}
	return ""
}

func allEqual(m map[string]any) bool {
	var first any
	n := 0
	for _, k := range sortedKeys(m) {
		if n == 0 {
			first = m[k]
		} else if !sameValue(first, m[k]) {
			return false
		}
		n++
	}
	return true
}

// sameValue compares JSON-shaped values; numbers by value, and a list of
// scalars as a set (a state does not say whether an attribute is a set).
func sameValue(a, b any) bool {
	na, nb := normJSON(a), normJSON(b)
	if reflect.DeepEqual(na, nb) {
		return true
	}
	la, ok1 := na.([]any)
	lb, ok2 := nb.([]any)
	if !ok1 || !ok2 || len(la) != len(lb) {
		return false
	}
	sa, sb := scalarStrings(la), scalarStrings(lb)
	if sa == nil || sb == nil {
		return false
	}
	sort.Strings(sa)
	sort.Strings(sb)
	return reflect.DeepEqual(sa, sb)
}

func normJSON(v any) any {
	var out any
	if err := jsonUnmarshalStr(jsonText(v), &out); err != nil {
		return v
	}
	return out
}

func scalarStrings(l []any) []string {
	out := make([]string, 0, len(l))
	for _, x := range l {
		switch x.(type) {
		case map[string]any, []any:
			return nil
		}
		out = append(out, jsonText(x))
	}
	return out
}

// questions asks about each declared variable the fleet never varies:
// keep it as an optional value (applied), fix it, or require it.
func (ev *SourceEvidence) questions() {
	var constant, unobserved []string
	for _, v := range ev.Variables {
		if v.Placement {
			continue
		}
		switch v.Status {
		case VarConstant:
			constant = append(constant, v.Name)
		case VarUnobserved:
			unobserved = append(unobserved, v.Name)
		}
	}
	if len(constant) > 0 {
		ev.Questions = append(ev.Questions, SourceQuestion{
			ID:        "source.unused-flexibility",
			Kind:      "unused-flexibility",
			Text:      unusedFlexibilityText(constant, len(ev.Instances)),
			Variables: constant,
			Options:   []string{OptionKeepOptional, OptionFix, OptionRequire},
			Default:   OptionKeepOptional,
		})
	}
	if len(unobserved) > 0 {
		ev.Questions = append(ev.Questions, SourceQuestion{
			ID:        "source.unobserved",
			Kind:      "unobserved",
			Text:      fmt.Sprintf("No state shows %s. Keep %s as optional values with the module's defaults, or drop %s?", listWords(unobserved), pronoun(len(unobserved)), pronoun(len(unobserved))),
			Variables: unobserved,
			Options:   []string{OptionKeepOptional, "drop"},
			Default:   OptionKeepOptional,
		})
	}
}

func listWords(ss []string) string {
	q := make([]string, len(ss))
	for i, s := range ss {
		q[i] = "`" + s + "`"
	}
	switch len(q) {
	case 1:
		return q[0]
	case 2:
		return q[0] + " and " + q[1]
	}
	return strings.Join(q[:len(q)-1], ", ") + " and " + q[len(q)-1]
}

func pronoun(n int) string {
	if n == 1 {
		return "it"
	}
	return "them"
}

// FieldEvidence is what the source says about one field of a resource
// across the fleet.
type FieldEvidence struct {
	// Path is the Terraform argument (node_config.machine_type).
	Path string `json:"path"`
	// Expr is its source text; Kind what it is built from (Expr*).
	Expr string   `json:"expr"`
	Kind string   `json:"kind"`
	Vars []string `json:"vars,omitempty"`
}

// Derived says the field is computed from variables, not a value of its
// own: an interpolation, a function or a conditional over them.
func (f *FieldEvidence) Derived() bool {
	return f != nil && (f.Kind == ExprInterpolated || f.Kind == ExprConditional)
}

// Explain finds the argument of a resource (by its Terraform address,
// with its key) that holds the given value in every instance, and says
// what the source builds it from. It settles a field the fleet alone
// cannot: with two instances a name and a codename can vary together by
// coincidence, but "${var.name}-nodes" is derived however few there are.
// A child module's argument that is one of its variables is followed up
// to what its caller passes, so the answer is in this module's terms.
// nil when no argument the source sets holds those values, or when
// several do and the source builds them differently.
func (ev *SourceEvidence) Explain(address string, perInstance map[string]any) *FieldEvidence {
	return ev.ExplainField(address, "", perInstance)
}

// ExplainField is Explain for one field of a converted object: an
// argument named like the field (leaf, snake_case: machine_type) is
// preferred, so two arguments that happen to hold the same values do not
// make the answer ambiguous.
func (ev *SourceEvidence) ExplainField(address, leaf string, perInstance map[string]any) *FieldEvidence {
	steps, rest := splitModules(address)
	src := sourceResource(ev.Module, moduleOf(address), stripKey(rest))
	if src == nil || len(perInstance) == 0 {
		return nil
	}
	var named, any []*FieldEvidence
	for _, p := range sortedKeys(src.Attrs) {
		match := true
		for inst, want := range perInstance {
			got, ok := attrAt(ev.attrs[inst][address], p)
			if !ok || !sameValue(got, want) {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		e := resolveUp(ev.Module, steps, src.Attrs[p])
		f := &FieldEvidence{Path: p, Expr: e.Text, Kind: e.Kind, Vars: e.Vars}
		any = append(any, f)
		if leaf != "" && (p == leaf || strings.HasSuffix(p, "."+leaf)) {
			named = append(named, f)
		}
	}
	// A value every instance holds alike, or a bool or number, says
	// little by itself (false is many arguments' value): only an
	// argument named like the field counts.
	sets := [][]*FieldEvidence{named, any}
	if allEqual(perInstance) || !allStrings(perInstance) {
		sets = sets[:1]
	}
	for _, set := range sets {
		if len(set) == 0 {
			continue
		}
		for _, f := range set[1:] {
			if f.Kind != set[0].Kind || !reflect.DeepEqual(f.Vars, set[0].Vars) {
				return nil
			}
		}
		return set[0]
	}
	return nil
}

// resolveUp follows an expression that is one variable of a child module
// to the argument its caller passes, up to the root module.
func resolveUp(root *Module, steps []modStep, e *ModExpr) *ModExpr {
	for len(steps) > 0 && e.Kind == ExprVariable {
		parent := root
		for _, st := range steps[:len(steps)-1] {
			parent = parent.Children[st.name]
		}
		c := parent.Call(steps[len(steps)-1].name)
		arg := c.Args[e.VarOf()]
		if arg == nil {
			return e
		}
		e, steps = arg, steps[:len(steps)-1]
	}
	return e
}

// lastResource is an address without its module path:
// module.a[0].google_x.y["k"] is google_x.y["k"].
func lastResource(addr string) string {
	_, rest := splitModules(addr)
	return rest
}

func stripKey(addr string) string {
	if k := keyOf(addr); k != "" {
		return strings.TrimSuffix(addr, k)
	}
	return addr
}

func allStrings(m map[string]any) bool {
	for _, v := range m {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

func unusedFlexibilityText(vars []string, n int) string {
	return fmt.Sprintf("The module declares %s, but all %d instances set %s the same. Keep %s as optional values with the module's defaults, fix %s to the fleet's values, or make every instance set %s?",
		listWords(vars), n, pronoun(len(vars)), pronoun(len(vars)), pronoun(len(vars)), pronoun(len(vars)))
}
