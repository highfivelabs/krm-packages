// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Wiring and literals (BND-469 slice 4, negotiation points 4 and 8). Each
// template's component inputs read the outputs of the Components they
// depend on. Each StackInstance overlays the literal values its states hold:
// a Component whose inputs
// wait on another renders nothing in a plan, so the first import is
// reviewed with every value written. A second plan, the StackInstance
// without the literals on wired inputs, moves them to the references. An
// input is wired only where the producer's state shows the output gives the
// value the consumer's state holds, so that plan renders no change. An edge
// that leaves its StackInstance stays literal, marked pinned-external.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
)

// Wiring statuses.
const (
	// WireCaptured: the first import writes the literal; the wiring plan
	// replaces it with the reference.
	WireCaptured = "captured"
	// WireLiteral: the input stays literal, for the reason given.
	WireLiteral = "literal"
	// WirePinned: the edge leaves the StackInstance.
	WirePinned = "pinned-external"
)

// WireResult is what became of one dependency read by an input.
type WireResult struct {
	Mechanism string `json:"mechanism,omitempty"`
	Stack     string `json:"stack"`
	Component string `json:"component"`
	Input     string `json:"input,omitempty"`
	// Value is the chart value the input is, when it is one.
	Value  string `json:"value,omitempty"`
	From   string `json:"from"` // stack/component of the producer
	Output string `json:"output,omitempty"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// producer is the producing Component's name inside the stack.
	producer string
}

// WiringOptions name what the documents land in.
type WiringOptions struct {
	Team    string // legacy override for maps with no Team
	Version string // the StackTemplates' version
}

// Wiring is the documents and what became of each edge.
type Wiring struct {
	// Import holds each stack's StackTemplate and StackInstance; Plan each
	// StackInstance of the wiring plan, only for stacks with a wired input.
	Import, Plan map[string][]map[string]any
	Edges        []WireResult
	// Blocked says which stacks have no documents, and why.
	Blocked []string
}

type instanceWiring struct {
	stack          *MapStack
	components     map[string]any
	values, inputs map[string]map[string]any
	pinned         []string
	cutover        string
	edges          []WireResult
}

// Wire writes the stacks' documents from the map and the units' charts.
func Wire(m *StructureMap, units []*TGUnit, charts *UnitCharts, opt WiringOptions) *Wiring {
	opt.Team = orDefault(m.Team, orDefault(opt.Team, DefaultTeam))
	if opt.Version == "" {
		opt.Version = "0.1.0"
	}
	byRel := map[string]*TGUnit{}
	for _, u := range units {
		byRel[u.Rel] = u
	}
	out := &Wiring{Import: map[string][]map[string]any{}, Plan: map[string][]map[string]any{}}
	templates := map[string][]*instanceWiring{}
	for _, st := range m.Stacks {
		in := &instanceWiring{stack: st, components: map[string]any{}, values: map[string]map[string]any{}, inputs: map[string]map[string]any{}}
		var blocked []string
		compUnit := map[string]*UnitInstance{}
		for _, c := range st.Components {
			if len(c.Units) != 1 {
				blocked = append(blocked, fmt.Sprintf("%s holds %d states: its values cannot be laid on one chart yet", c.Name, len(c.Units)))
				continue
			}
			ui := charts.Units[c.Units[0]]
			if ui == nil {
				blocked = append(blocked, c.Name+": its Package has no chart")
				continue
			}
			// Documents that adopt are written only for a proven chart.
			if v := ui.Chart.Verify; v == nil || !v.OK() {
				blocked = append(blocked, fmt.Sprintf("%s: chart %s is not proven against its states", c.Name, ui.Chart.Spec.Chart.Name))
				continue
			}
			compUnit[c.Name] = ui
		}
		if len(blocked) > 0 {
			out.Blocked = append(out.Blocked, fmt.Sprintf("stack %s: %s", st.Reference(), strings.Join(blocked, "; ")))
			continue
		}
		var cutover []string
		for _, c := range st.Components {
			ui := compUnit[c.Name]
			values := unitValues(ui)
			if states := m.TFCutover[c.Units[0]]; len(states) > 0 {
				names := slices.Clone(states)
				sort.Strings(names)
				cutover = append(cutover, c.Name+"="+strings.Join(names, "+"))
			}
			tc := map[string]any{"package": map[string]any{"name": orDefault(ui.Chart.Spec.Metadata.Package, ui.Chart.Spec.Chart.Name), "version": ui.Chart.Spec.Chart.Version}}
			if len(c.DependsOn) > 0 {
				tc["dependsOn"] = anyList(c.DependsOn)
			}
			inputs := map[string]any{}
			for _, w := range c.Wires {
				r := WireResult{producer: w.Component, Mechanism: w.Mechanism, Stack: st.Reference(), Component: c.Name, Input: w.Input, From: st.Reference() + "/" + w.Component, Output: w.Output, Status: WireLiteral}
				r.Value, r.Reason = wireInput(byRel[c.Units[0]], ui, compUnit[w.Component], w, values)
				if r.Reason == "" {
					r.Status = WireCaptured
					inputs[r.Value] = "${" + componentRef(w.Component) + ".outputs." + w.Output + "}"
				}
				in.edges = append(in.edges, r)
			}
			for _, e := range c.External {
				to := e.Unit
				if _, p := m.Component(e.Unit); p != nil {
					to = p.Name
				}
				from := orDefault(e.Stack, "not-imported") // a unit of no stack
				r := WireResult{Mechanism: e.Mechanism, Stack: st.Reference(), Component: c.Name, Input: e.Input, From: from + "/" + to, Output: e.Output, Status: WirePinned}
				if e.Input != "" {
					r.Value = valueOf(ui, e.Input)
					in.pinned = append(in.pinned, fmt.Sprintf("%s.%s<-%s/%s.%s", c.Name, orDefault(r.Value, e.Input), from, to, e.Output))
				}
				in.edges = append(in.edges, r)
			}
			in.inputs[c.Name] = inputs
			in.components[c.Name] = tc
			in.values[c.Name] = values
		}
		sort.Strings(cutover)
		in.cutover = strings.Join(cutover, ",")
		templates[st.Name] = append(templates[st.Name], in)
	}
	for _, name := range sortedKeys(templates) {
		out.addTemplate(name, templates[name], opt, m.Environment)
	}
	return out
}

// addTemplate emits one template for all its proven instances. A reference
// can live in that template only when every instance proves it.
func (w *Wiring) addTemplate(name string, instances []*instanceWiring, opt WiringOptions, fallbackEnv string) {
	first := instances[0]
	for _, in := range instances[1:] {
		if !reflect.DeepEqual(first.components, in.components) {
			w.Blocked = append(w.Blocked, fmt.Sprintf("template %s: instance %s has different Packages or dependencies; give it its own template", name, in.stack.Reference()))
			return
		}
	}
	hasWiring := false
	for component, inputs := range first.inputs {
		for input, expression := range inputs {
			for _, in := range instances[1:] {
				if in.inputs[component][input] != expression {
					delete(inputs, input)
					break
				}
			}
		}
		if len(inputs) > 0 {
			first.components[component].(map[string]any)["inputs"] = inputs
			hasWiring = true
		}
	}
	{
		// BND-528: dependsOn is written only where no value reference gives
		// the order. The map's DependsOn holds the order-only edges. A wire
		// whose input stays literal gives no reference, so its producer is
		// added here, once the references that survive are known.
		for _, in := range instances {
			for _, e := range in.edges {
				if e.producer == "" || e.Status == WirePinned {
					continue
				}
				if e.Status == WireCaptured && first.inputs[e.Component][e.Value] != nil {
					continue
				}
				tc, ok := first.components[e.Component].(map[string]any)
				if !ok {
					continue
				}
				var deps []string
				if d, ok := tc["dependsOn"].([]any); ok {
					for _, x := range d {
						deps = append(deps, x.(string))
					}
				}
				if !slices.Contains(deps, e.producer) {
					deps = append(deps, e.producer)
					sort.Strings(deps)
					tc["dependsOn"] = anyList(deps)
				}
			}
		}
	}
	w.Import[name] = []map[string]any{{
		"apiVersion": bundtAPI, "kind": "StackTemplate", "metadata": map[string]any{"name": name},
		"spec": map[string]any{"version": opt.Version, "components": first.components},
	}}
	for _, in := range instances {
		literals, after := map[string]any{}, map[string]any{}
		for component, values := range in.values {
			if len(values) > 0 {
				literals[component] = map[string]any{"inputs": values}
				keep := copyMap(values)
				for input := range first.inputs[component] {
					delete(keep, input)
				}
				if len(keep) > 0 {
					after[component] = map[string]any{"inputs": keep}
				}
			}
		}
		for _, e := range in.edges {
			if e.Status == WireCaptured && first.inputs[e.Component][e.Value] == nil {
				e.Status, e.Reason = WireLiteral, "the reference is not proven in every StackInstance of the template"
			}
			w.Edges = append(w.Edges, e)
		}
		w.Import[name] = append(w.Import[name], in.document(literals, opt, fallbackEnv))
		if hasWiring {
			w.Plan[name] = append(w.Plan[name], in.document(after, opt, fallbackEnv))
		}
	}
}

func (in *instanceWiring) document(comps map[string]any, opt WiringOptions, fallbackEnv string) map[string]any {
	st := in.stack
	env := orDefault(st.Environment, orDefault(fallbackEnv, ImportedEnvironment))
	md := map[string]any{"name": st.instanceName(), "scope": orDefault(st.Team, opt.Team) + "/" + env}
	if len(st.Labels) > 0 {
		md["labels"] = st.Labels
	}
	annotations := map[string]any{}
	if len(in.pinned) > 0 {
		sort.Strings(in.pinned)
		annotations["gtfo.hfl.dev/pinned-external"] = strings.Join(in.pinned, ",")
	}
	// Both documents carry the request. Applying the wiring document
	// changes inputs without requesting a cutover close.
	if in.cutover != "" {
		annotations["hfl.dev/tf-cutover"] = in.cutover
	}
	if len(annotations) > 0 {
		md["annotations"] = annotations
	}
	spec := map[string]any{"stackTemplate": map[string]any{"name": st.Name, "version": opt.Version}, "adopt": true, "cloudResources": "keep"}
	if len(comps) > 0 {
		spec["components"] = comps
	}
	return map[string]any{"apiVersion": bundtAPI, "kind": "StackInstance", "metadata": md, "spec": spec}
}

// unitValues are the literal values that render the unit's state: those
// that differ from the chart's defaults.
func unitValues(ui *UnitInstance) map[string]any {
	for _, in := range ui.Chart.Spec.Fleet.Instances {
		if in.Name == ui.Name {
			return instanceValues(ui.Chart.Spec, in)
		}
	}
	return map[string]any{}
}

// valueOf is the chart value a module variable is, or "".
func valueOf(ui *UnitInstance, variable string) string {
	if ms := ui.Chart.Spec.ModuleSource; ms != nil {
		for _, v := range ms.Variables {
			if v.Name == variable {
				return v.Value
			}
		}
	}
	return ""
}

// wireInput says which chart value an input's reference would set, and why
// it cannot when it cannot.
func wireInput(u *TGUnit, consumer, producer *UnitInstance, w MapWire, values map[string]any) (string, string) {
	if w.Mechanism == RemoteStateMechanism {
		return "", "the Terraform expression has no proven chart value binding"
	}
	value := valueOf(consumer, w.Input)
	if value == "" {
		return "", "the chart has no value for var." + w.Input
	}
	if !wholeReference(u, w.Input, w.Output) {
		return value, "the input is more than the one output (a list, a map or a template holds it)"
	}
	if producer == nil {
		return value, "the producer is not in this stack"
	}
	var declared *SpecOutput
	for i, o := range producer.Chart.Spec.Outputs {
		if o.Name == w.Output {
			declared = &producer.Chart.Spec.Outputs[i]
		}
	}
	if declared == nil || declared.Check == "" {
		return value, fmt.Sprintf("the producer's Package declares no output %s", w.Output)
	}
	rec, ok := producer.State.Outputs[w.Output]
	if !ok || rec.Sensitive {
		return value, fmt.Sprintf("the producer's state records no output %s, so the reference cannot be shown to give the same value", w.Output)
	}
	held, ok := values[value]
	if !ok {
		for _, v := range consumer.Chart.Spec.Values {
			if v.Name == value {
				held = v.Default
			}
		}
	}
	if !outputsEqual(rec.Value, held) {
		return value, fmt.Sprintf("the producer's %s is not what this state holds: the value moved since the last apply, or something between them changes it", w.Output)
	}
	return value, ""
}

// wholeReference says the input is exactly the dependency's output.
func wholeReference(u *TGUnit, input, output string) bool {
	if u == nil {
		return false
	}
	v, ok := u.Inputs[input]
	if !ok || v.IsNull() || !v.IsKnown() || v.Type().FriendlyName() != "string" {
		return false
	}
	s := v.AsString()
	if !strings.HasPrefix(s, depMark) || !strings.HasSuffix(s, depMark) || strings.Count(s, depMark) != 2 {
		return false
	}
	_, path, ok := strings.Cut(strings.Trim(s, depMark), "\x1f")
	return ok && path == output && !strings.ContainsAny(path, ".[")
}

// componentRef is how a CEL expression names a Component.
func componentRef(name string) string {
	if strings.Contains(name, "-") {
		return fmt.Sprintf("components[%q]", name)
	}
	return "components." + name
}

func anyList(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

func copyMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

// generatedMark starts every document file, so a later run can remove the
// ones it no longer writes.
const generatedMark = "# Generated by `gtfo units`: do not edit.\n"

// removeGenerated removes the document files an earlier run wrote under
// dir, leaving any other file.
func removeGenerated(dir string) error {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return err
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if strings.HasPrefix(string(b), generatedMark) {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
	}
	return nil
}

// Write writes bundt/<stack>.yaml, bundt/wiring/<stack>.yaml and
// wiring.json under dir, removing what an earlier run wrote and this one
// does not: a stale wiring plan would drop literals that no longer match.
func (w *Wiring) Write(dir string) error {
	for _, sub := range []string{"bundt", filepath.Join("bundt", "wiring")} {
		if err := removeGenerated(filepath.Join(dir, sub)); err != nil {
			return err
		}
	}
	for sub, docs := range map[string]map[string][]map[string]any{"bundt": w.Import, filepath.Join("bundt", "wiring"): w.Plan} {
		if len(docs) == 0 {
			continue
		}
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return err
		}
		for stack, ds := range docs {
			var b strings.Builder
			b.WriteString(generatedMark)
			for i, d := range ds {
				y, err := yaml.Marshal(d)
				if err != nil {
					return err
				}
				if i > 0 {
					b.WriteString("---\n")
				}
				b.Write(y)
			}
			if err := os.WriteFile(filepath.Join(dir, sub, stack+".yaml"), []byte(b.String()), 0o644); err != nil {
				return err
			}
		}
	}
	j, err := json.MarshalIndent(w.Edges, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "wiring.json"), append(j, '\n'), 0o644)
}
