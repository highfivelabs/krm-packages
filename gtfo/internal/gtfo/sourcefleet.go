// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Fleet mode with the module's source (BND-216, "State plus module
// source"). The states remain the evidence of what is deployed, and the
// zero-diff proof against each of them is unchanged; the source is the
// evidence of what the module's authors made configurable:
//
//   - A declared variable that varies across the fleet is a value named
//     for it, with its declared type, default and description, bound to
//     every field the source sets from it.
//   - A declared variable every instance sets alike is unused
//     flexibility: an optional value with the declared default, and a
//     question for the customer.
//   - A field that varies with no variable behind it is a finding: drift
//     (the source hardcodes another value), or set outside the source
//     (the provider, or a module call the reader does not read).
//   - A field the source builds from variables is derived, however few
//     instances there are; a field the source sets from one variable is
//     that variable's value, even when it happens to follow another
//     value's pattern. Neither is asked about.
//   - A count or for_each that reads one variable names the list or
//     toggle value after it.
//
// The source is optional: without it, fleet mode works from the states
// alone (fleet.go), unchanged.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// SpecModuleSource is the module source a chart was composed with.
type SpecModuleSource struct {
	// Dir is the module's directory as given; Module the module call
	// whose source it is ("" for the root module).
	Dir    string `json:"dir"`
	Module string `json:"module,omitempty"`
	// Variables are its declared variables against the fleet.
	Variables []VarEvidence `json:"variables"`
	// Cases are the representative inputs a chart composed from the
	// source alone is verified against (one instance each).
	Cases []InputCase `json:"cases,omitempty"`
}

// sourceFor reads the source evidence for one flavor: the root module's
// for the root module or a single chart, a local child module's for a
// call's chart. nil, with a finding, when there is none to read.
func sourceFor(fl *fleetFlavor, opt FleetOptions) (*SourceEvidence, string, []SpecFinding) {
	m := opt.Source
	call := fl.members[0].callKey
	states := map[string]*State{}
	if call == "" || opt.Single != "" {
		for _, mb := range fl.members {
			states[mb.inst.Name] = mb.inst.State
		}
		return m.Evidence(states), "", nil
	}
	child := m.Children[call]
	if child == nil {
		src := "a module with no static source"
		if c := m.Call(call); c != nil {
			src = orDefault(c.Source, src)
		}
		return nil, call, []SpecFinding{{Reason: fmt.Sprintf("module.%s calls %s, which is not read: this chart is composed from the states alone", call, src)}}
	}
	for _, mb := range fl.members {
		byKey := CallStates(mb.inst.State, call)
		if len(byKey) != 1 {
			return nil, call, []SpecFinding{{Reason: fmt.Sprintf("module.%s has %d instances in %s: its source is read only for a call made once per state", call, len(byKey), mb.inst.Name)}}
		}
		for _, st := range byKey {
			states[mb.inst.Name] = st
		}
	}
	return child.Evidence(states), call, nil
}

// sourceKey groups instances by the module source when the states do not
// say where they came from: every instance of a fleet given with --source
// runs that source.
func applySourceGrouping(insts []*FleetInstance, m *Module) {
	for _, in := range insts {
		if in.Source == "" {
			in.Source = sourceLabel(m)
		}
		for _, c := range m.Calls {
			if in.Modules == nil {
				in.Modules = map[string]ModuleSource{}
			}
			if _, ok := in.Modules[c.Name]; !ok && c.Source != "" {
				in.Modules[c.Name] = ModuleSource{Source: c.Source, Ref: c.Version}
			}
		}
	}
}

// declareFromSource maps each declared variable to a chart value: a
// placement value it equals in every instance, else a value of its own.
// Structural variables (a count or for_each) name their shape's value
// instead (shapeValue).
func (f *fleetChooser) declareFromSource() {
	if f.src == nil {
		return
	}
	f.declared = map[string]string{}
	f.spec.ModuleSource = &SpecModuleSource{Dir: sourceLabel(f.src.Module), Module: f.srcCall, Variables: f.src.Variables}
	for _, fd := range f.src.Module.Findings {
		if strings.HasPrefix(fd.Resource, "module.") && f.srcCall == "" {
			// A call not read: its own chart says so (sourceFor).
			continue
		}
		f.spec.Findings = append(f.spec.Findings, fd)
	}
	for _, ve := range f.src.Variables {
		if ve.Status == VarUnobserved || ve.Status == VarSensitive {
			continue
		}
		// A placement value it equals in every instance.
		if p := f.placementValue(ve); p != "" {
			f.declared[ve.Name] = p
			v := f.value(p)
			v.Description = strings.TrimSpace(v.Description + " " + declaredNote(ve))
			continue
		}
		if ve.Structural || ve.Placement {
			continue
		}
		name := f.freeName(identName(ve.Name), "")
		def := ve.Default
		if def == nil {
			def = ve.Observed[f.ms[0].inst.Name]
		}
		typ := orDefault(jsonSchemaType(f.src.Module.Variable(ve.Name).Type), jsonTypeOfAny(def))
		v := SpecValue{Name: name, Tier: TierKnob, Type: typ, Default: def, Evidence: "varies", Enum: ve.Allowed,
			Description: strings.TrimSpace(orDefault(ve.Description, "Terraform variable "+ve.Name+".") + " " + declaredNote(ve))}
		if ve.Status == VarConstant {
			v.Evidence = "constant"
			v.Description += " Every instance sets it alike: an optional value."
		}
		f.put(v)
		f.declared[ve.Name] = name
		for _, m := range f.ms {
			m.vals[name] = ve.Observed[m.inst.Name]
		}
	}
}

func declaredNote(ve VarEvidence) string {
	return fmt.Sprintf("(Terraform variable `%s`, %s.)", ve.Name, orDefault(ve.Type, "any"))
}

func jsonTypeOfAny(v any) string {
	if v == nil {
		return "string"
	}
	return jsonType(v)
}

// placementValue is the placement value a varying declared variable
// equals in every instance (name is the codename), or "".
func (f *fleetChooser) placementValue(ve VarEvidence) string {
	if ve.Status != VarVaries && !ve.Placement {
		return ""
	}
	for _, p := range placementOrder(ve.Name, f.src.Module.NamesFrom()[ve.Name]) {
		match := len(ve.Observed) == len(f.ms)
		for _, m := range f.ms {
			if !match {
				break
			}
			s, ok := ve.Observed[m.inst.Name].(string)
			match = ok && s != "" && s == m.vals[p]
		}
		if match {
			return p
		}
	}
	return ""
}

// hint is what the source says about one field of a slot, or nil.
func (f *fleetChooser) hint(s *fslot, elems []*felem, path []string, vals []any, present []bool) *FieldEvidence {
	if f.src == nil || s.ranged() || len(path) < 2 {
		return nil
	}
	per := map[string]any{}
	addr := ""
	for i, e := range elems {
		if !present[i] {
			return nil
		}
		a := e.obj.Source
		if f.srcCall != "" {
			a = relAddress(a, f.srcCall)
		}
		if addr != "" && a != addr {
			return nil
		}
		addr = a
		per[f.ms[e.m].inst.Name] = vals[i]
	}
	return f.src.ExplainField(addr, snake(path[len(path)-1]), per)
}

// declaredValue is the chart value a field the source sets from one
// variable binds, or "": none, a placement value derive already finds,
// or a name, which follows the codename convention like every name (the
// names value overrides it).
func (f *fleetChooser) declaredValue(h *FieldEvidence, dotted string) string {
	if h == nil || h.Kind != ExprVariable || len(h.Vars) != 1 || dotted == "metadata.name" || dotted == "spec.resourceID" {
		return ""
	}
	name := f.declared[h.Vars[0]]
	if name == "" || f.value(name) == nil || f.value(name).Tier == TierPlacement {
		return ""
	}
	return name
}

// shapeValue names a count's or for_each's value after the variable it
// reads, when it reads one.
func (f *fleetChooser) shapeValue(s *fslot, fallback string) string {
	if f.src == nil {
		return fallback
	}
	block := s.block
	best, vars := "", []string(nil)
	for addr, vs := range f.src.Module.Conditionals() {
		if (block == addr || strings.HasPrefix(block, addr+".")) && len(addr) > len(best) {
			best, vars = addr, vs
		}
	}
	if len(vars) != 1 {
		return fallback
	}
	name := f.freeName(identName(vars[0]), strings.ToLower(s.kind))
	f.declared[vars[0]] = name
	return name
}

// shapeNote describes a list or toggle value from its variable.
func (f *fleetChooser) shapeNote(value string) string {
	if f.src == nil {
		return ""
	}
	for _, ve := range f.src.Variables {
		if f.declared[ve.Name] == value {
			return " " + strings.TrimSpace(ve.Description+" "+declaredNote(ve))
		}
	}
	return ""
}

// undeclared records a field that varies with no variable behind it.
func (f *fleetChooser) undeclared(s *fslot, dotted string, h *FieldEvidence) {
	if f.src == nil || s.ranged() {
		// Each element of a count or for_each differs by its key.
		return
	}
	why := "the source does not set it: the provider, or something outside Terraform, chose it"
	switch {
	case h != nil && h.Kind == ExprLiteral:
		for _, d := range f.src.Findings {
			if d.Kind == FindingDrift && d.Path == h.Path && stripKey(lastResource(d.Resource)) == stripKey(lastResource(s.block)) {
				return // the drift finding names the instance
			}
		}
		why = fmt.Sprintf("the source hardcodes it (%s = %s): drift in the instances that differ", h.Path, h.Expr)
	case h != nil && (h.Kind == ExprInterpolated || h.Kind == ExprConditional):
		why = fmt.Sprintf("the source builds it (%s = %s) from %s, which this chart's values do not express: kept as a value of its own", h.Path, h.Expr, strings.Join(h.Vars, ", "))
	case h != nil && h.Kind == ExprReference:
		return
	}
	f.spec.Findings = append(f.spec.Findings, SpecFinding{Resource: s.id, Reason: fmt.Sprintf("%s varies across the fleet, but no declared variable sets it: %s", dotted, why)})
}

// sourceFindings and sourceQuestions carry the evidence's own: drift,
// unread modules, and the declared variables the fleet never varies.
func (f *fleetChooser) sourceFindings() {
	if f.src == nil {
		return
	}
	for _, fd := range f.src.Findings {
		r := fd.Reason
		if fd.Path != "" {
			r = fd.Path + " " + r
		}
		where := fd.Resource
		if where != "" {
			where = " " + where
		}
		f.spec.Findings = append(f.spec.Findings, SpecFinding{Reason: fmt.Sprintf("%s (%s)%s: %s", fd.Instance, fd.Kind, where, r)})
	}
	// A declared value no field reaches is not part of this chart.
	var kept []SpecValue
	for _, v := range f.spec.Values {
		if v.Uses == 0 && f.isDeclared(v.Name) && v.Tier == TierKnob {
			for _, m := range f.ms {
				delete(m.vals, v.Name)
			}
			continue
		}
		kept = append(kept, v)
	}
	f.spec.Values = kept
	for _, q := range f.src.Questions {
		var fields []SpecQuestionField
		var vars []string
		for _, name := range q.Variables {
			// Unused flexibility is asked where the variable is a value:
			// in the chart of the call it reaches, not its caller's.
			if q.Kind == "unused-flexibility" && f.value(f.declared[name]) == nil {
				continue
			}
			vars = append(vars, name)
		}
		if len(vars) == 0 {
			continue
		}
		if len(vars) != len(q.Variables) {
			q.Text = unusedFlexibilityText(vars, len(f.ms))
		}
		for _, name := range vars {
			ve := varEvidence(f.src, name)
			var val any
			if len(ve.Observed) > 0 {
				val = ve.Observed[f.ms[0].inst.Name]
			}
			fields = append(fields, SpecQuestionField{Path: "var." + name, Value: val})
		}
		var opts []SpecOption
		for _, o := range q.Options {
			opts = append(opts, SpecOption{Value: o, Label: optionLabel(o)})
		}
		f.spec.Questions = append(f.spec.Questions, SpecQuestion{ID: f.spec.Chart.Name + "." + q.Kind, Kind: q.Kind, Text: q.Text, Fields: fields, Options: opts, Default: q.Default})
	}
}

func (f *fleetChooser) isDeclared(value string) bool {
	for _, v := range f.declared {
		if v == value {
			return true
		}
	}
	return false
}

func optionLabel(o string) string {
	switch o {
	case OptionKeepOptional:
		return "Keep them as optional values, defaulting to the module's defaults"
	case OptionFix:
		return "Fix them to the fleet's values; no value"
	case OptionRequire:
		return "Make every instance set them"
	case "drop":
		return "Drop them from the chart"
	}
	return o
}

func varEvidence(ev *SourceEvidence, name string) VarEvidence {
	for _, v := range ev.Variables {
		if v.Name == name {
			return v
		}
	}
	return VarEvidence{}
}

// covered says the module's source declares the resource a chart
// resource comes from, so a field the source does not set is the
// provider's, not a value that has not varied yet.
func (f *fleetChooser) covered(id string) bool {
	if f.src == nil {
		return false
	}
	for _, s := range f.slots {
		if s.id != id {
			continue
		}
		block := s.block
		_, rest := splitModules(block)
		return sourceResource(f.src.Module, moduleOf(block), rest) != nil
	}
	return false
}

// settled says the source settles a field the fleet would ask about: a
// constant the source hardcodes, or a pattern the source builds.
func settled(fd SpecField) bool { return fd.SourceExpr != "" }

// ComposeFromSource composes a chart from a module's source with no
// states: each representative set of inputs (RepresentativeInputs) is
// evaluated into a synthetic instance, the fleet is composed from those
// with the source as evidence, and the chart must render every instance
// exactly.
func ComposeFromSource(m *Module, k *KCC, opt FleetOptions) (*FleetResult, error) {
	cases, findings := m.RepresentativeInputs()
	if len(cases) == 0 {
		var why []string
		for _, f := range findings {
			why = append(why, f.Reason)
		}
		return nil, fmt.Errorf("no inputs to evaluate the module with: %s", strings.Join(why, "; "))
	}
	var insts []*FleetInstance
	var evalFindings []SpecFinding
	for _, c := range cases {
		ev, err := m.Evaluate(c.Inputs)
		if err != nil {
			return nil, fmt.Errorf("case %s: %w", c.Name, err)
		}
		for _, f := range ev.Findings {
			evalFindings = append(evalFindings, SpecFinding{Resource: f.Resource, Reason: "case " + c.Name + ": " + f.Reason})
		}
		insts = append(insts, &FleetInstance{Name: caseName(c.Name), StatePath: "case:" + c.Name, State: ev.State, Source: sourceLabel(m)})
	}
	opt.Source = m
	opt.cases = cases
	opt.caseFindings = append(findings, dedupeFindings(evalFindings)...)
	return ComposeFleet(insts, k, opt)
}

// caseName is an input case as an instance name (case-machine-type).
func caseName(n string) string {
	return "case-" + strings.ReplaceAll(n, "_", "-")
}

func dedupeFindings(fs []SpecFinding) []SpecFinding {
	seen := map[string]bool{}
	var out []SpecFinding
	for _, f := range fs {
		k := f.Resource + "\x00" + f.Reason
		if !seen[k] {
			seen[k] = true
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Resource < out[j].Resource })
	return out
}

// placementOrder is the placement values a variable may be: the one its
// name ends with, and the codename for a variable a resource's name is
// built from (name, prefix). A variable that only happens to hold the
// same values (a description equal to the codename in every instance)
// is not one.
func placementOrder(name string, namesVar bool) []string {
	var out []string
	if p := placementNoun(name); p != "" {
		out = append(out, p)
	}
	if namesVar && (len(out) == 0 || out[0] != "codeName") {
		out = append(out, "codeName")
	}
	return out
}

// sourceLabel is a module directory as a module source: its path as
// given, so the chart is named for the module (app), and no absolute
// path of the machine that composed it reaches the chart.
func sourceLabel(m *Module) string {
	d := filepath.ToSlash(filepath.Clean(m.Dir))
	if d == "." || strings.HasPrefix(d, "..") {
		if abs, err := filepath.Abs(m.Dir); err == nil {
			return filepath.Base(abs)
		}
	}
	return d
}

// accountForVariables says of every declared variable which chart value
// carries it, or why none does.
func (f *fleetChooser) accountForVariables() {
	if f.src == nil || f.spec.ModuleSource == nil {
		return
	}
	vars := append([]VarEvidence(nil), f.spec.ModuleSource.Variables...)
	for i := range vars {
		v := &vars[i]
		if name := f.declared[v.Name]; name != "" && f.value(name) != nil {
			v.Value = name
			continue
		}
		switch v.Status {
		case VarSensitive:
			v.NotExposed = "sensitive: a chart takes a secret only as a Secret reference, on the resource field it fills"
		case VarUnobserved:
			v.NotExposed = "no state shows where it goes, so a value could not be bound and would be silently ignored"
		default:
			v.NotExposed = "no field of the chart's resources takes it"
		}
	}
	f.spec.ModuleSource.Variables = vars
}
