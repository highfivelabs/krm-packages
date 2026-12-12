// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// A module's output blocks become its Package's outputs, CEL over the
// chart's resources and values (BND-469 slice 3). An output is declared
// only where the expression it states has a place in the chart, checked
// against the state's recorded outputs where a state has them; anything
// else is a finding that says why, never a guess.

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// Output checks against the states' recorded outputs.
const (
	// OutputEqual: every instance's render gives the value its state
	// recorded.
	OutputEqual = "equal"
	// OutputCaptured: the value comes from the object's status, which no
	// render has; the path is in the kind's schema, and each state's
	// attribute equals its recorded output.
	OutputCaptured = "captured"
	// OutputUnknown: a state records no such output to compare with.
	OutputUnknown = "unknown"
)

// outputRef is where one output's value sits.
type outputRef struct {
	cel string
	// status is set for a value the object's status holds: address and
	// attribute are where the state holds it.
	status        bool
	address, attr string
}

// declareOutputs adds the module's outputs the chart can give.
func declareOutputs(spec *ChartSpec, m *Module, k *KCC) map[string]outputRef {
	refs := map[string]outputRef{}
	for _, o := range m.Outputs {
		skip := func(why string) {
			spec.Findings = append(spec.Findings, SpecFinding{Resource: "output." + o.Name, Reason: "not declared: " + why})
		}
		if o.Sensitive {
			skip("it is sensitive: a Package output is read by other Components, and a secret is passed only as a Secret reference")
			continue
		}
		if o.Value == nil || o.Value.Expr == nil {
			skip("it has no expression")
			continue
		}
		ref, why := resolveOutput(spec, m, k, "", o.Value.Expr, 0)
		if why != "" {
			skip(why)
			continue
		}
		refs[o.Name] = ref
		replaced := false
		for i := range spec.Outputs {
			if spec.Outputs[i].Name == o.Name {
				spec.Outputs[i] = SpecOutput{Name: o.Name, Value: ref.cel, Description: o.Description}
				replaced = true
			}
		}
		if !replaced {
			spec.Outputs = append(spec.Outputs, SpecOutput{Name: o.Name, Value: ref.cel, Description: o.Description})
		}
	}
	return refs
}

// resolveOutput finds an output expression's value in the chart. prefix is
// the module path the expression is read in.
func resolveOutput(spec *ChartSpec, m *Module, k *KCC, prefix string, x hclsyntax.Expression, depth int) (outputRef, string) {
	none := outputRef{}
	st, ok := x.(*hclsyntax.ScopeTraversalExpr)
	if !ok {
		return none, "it computes a value (a template, a function or a loop), which is not translated to CEL yet"
	}
	t := st.Traversal
	step := func(i int) string { return attrStep(t, i) }
	switch t.RootName() {
	case "var":
		name := step(1)
		if len(t) != 2 {
			return none, "it reads inside var." + name
		}
		if m.Variable(name) != nil && spec.ModuleSource != nil && prefix == "" {
			for _, v := range spec.ModuleSource.Variables {
				if v.Name == name && v.Value != "" {
					return outputRef{cel: "inputs." + v.Value}, ""
				}
			}
		}
		return none, "var." + name + " is not a value of the chart"
	case "module":
		child := m.Children[step(1)]
		if child == nil {
			return none, fmt.Sprintf("it reads module.%s, whose source is not read (give it with --source-map)", step(1))
		}
		if depth > 8 || len(t) != 3 {
			return none, "it reads more than one output of module." + step(1)
		}
		for _, o := range child.Outputs {
			if o.Name == step(2) && o.Value != nil {
				return resolveOutput(spec, child, k, joinAddr(prefix, "module."+step(1)), o.Value.Expr, depth+1)
			}
		}
		return none, fmt.Sprintf("module.%s has no output %s", step(1), step(2))
	case "local", "data", "each", "count", "path", "terraform", "self":
		return none, "it reads " + t.RootName() + ".*, which is not translated to CEL yet"
	}
	if len(t) != 3 {
		return none, "it reads something other than one attribute of one resource"
	}
	if _, ok := t[1].(hcl.TraverseAttr); !ok {
		return none, "it reads one instance of a resource made many times"
	}
	block, attr := joinAddr(prefix, t.RootName()+"."+step(1)), step(2)
	var found []*SpecRes
	for i := range spec.Resources {
		r := &spec.Resources[i]
		if r.Address == block {
			found = append(found, r)
		}
	}
	switch {
	case len(found) == 0:
		return none, "the chart has no resource for " + block
	case len(found) > 1 || found[0].ForEach != "" || found[0].When != "":
		return none, block + " is made many times or only sometimes"
	}
	r := found[0]
	res := fmt.Sprintf("resources[%q]", r.ID)
	ospec, _ := r.Object["spec"].(map[string]any)
	switch attr {
	case "name":
		if _, ok := ospec["resourceID"]; ok {
			return outputRef{cel: res + ".spec.resourceID"}, ""
		}
		return outputRef{cel: res + ".metadata.name"}, ""
	case "project":
		if dig(r.Object, "spec", "projectRef", "external") != nil {
			return outputRef{cel: res + ".spec.projectRef.external"}, ""
		}
		if dig(r.Object, "metadata", "annotations", annProject) != nil {
			return outputRef{cel: fmt.Sprintf("%s.metadata.annotations[%q]", res, annProject)}, ""
		}
	}
	field := camel(attr)
	if v, ok := ospec[field]; ok {
		switch v.(type) {
		case map[string]any, []any:
		default:
			return outputRef{cel: res + ".spec." + field}, ""
		}
	}
	crd := k.CRDs[r.Kind]
	if crd == nil || crd.Status == nil {
		return none, fmt.Sprintf("%s.%s: the %s schema shows no status to read it from", block, attr, r.Kind)
	}
	names := []string{field}
	switch attr {
	case "self_link":
		names = []string{"selfLink"}
	case "id":
		names = []string{"externalRef"}
	}
	for _, n := range names {
		if os := crd.Status.Properties["observedState"]; os != nil && os.Properties[n] != nil {
			return outputRef{cel: res + ".status.observedState." + n, status: true, address: block, attr: attr}, ""
		}
		if crd.Status.Properties[n] != nil {
			return outputRef{cel: res + ".status." + n, status: true, address: block, attr: attr}, ""
		}
	}
	return none, fmt.Sprintf("%s.%s has no field in the %s schema, or the chart does not set it", block, attr, r.Kind)
}

// checkOutputs compares each declared module output with what every
// instance's state recorded for it. One that differs anywhere is taken out
// (a wrong output is worse than none) and the chart is to be written again.
func checkOutputs(spec *ChartSpec, dir string, members []*fleetMember, refs map[string]outputRef) (changed bool, err error) {
	if len(refs) == 0 {
		return false, nil
	}
	defaults := map[string]any{}
	for _, v := range spec.Values {
		defaults[v.Name] = v.Default
	}
	got := map[string][]any{} // output -> per instance value (nil: none)
	for _, m := range members {
		var values map[string]any
		for _, in := range spec.Fleet.Instances {
			if in.Name == m.inst.Name {
				values = instanceValues(spec, in)
			}
		}
		rendered, err := renderChart(dir, "r", "default", values)
		if err != nil {
			return false, fmt.Errorf("%s: %w", m.inst.Name, err)
		}
		ev := evalOutputs(dir, deepCopy(defaults).(map[string]any), values, rendered, nil, nil)
		for name, ref := range refs {
			v := ev[name]
			if ref.status {
				v = nil
				for _, r := range m.inst.State.Instances() {
					if stripKeys(r.Address) == ref.address {
						v = r.Attrs[ref.attr]
					}
				}
			}
			got[name] = append(got[name], v)
		}
	}
	verdict := map[string]string{}
	drop := map[string]string{}
	for _, name := range sortedKeys(refs) {
		verdict[name] = OutputEqual
		if refs[name].status {
			verdict[name] = OutputCaptured
		}
		for i, m := range members {
			rec, ok := m.inst.State.Outputs[name]
			if !ok || rec.Sensitive {
				verdict[name] = OutputUnknown
				continue
			}
			if !outputsEqual(rec.Value, got[name][i]) {
				drop[name] = fmt.Sprintf("not declared: instance %s recorded a different value than the chart gives (%s)", m.inst.Name, refs[name].cel)
				break
			}
		}
	}
	var keep []SpecOutput
	for _, o := range spec.Outputs {
		if why, ok := drop[o.Name]; ok {
			spec.Findings = append(spec.Findings, SpecFinding{Resource: "output." + o.Name, Reason: why})
			changed = true
			continue
		}
		o.Check = verdict[o.Name]
		keep = append(keep, o)
	}
	spec.Outputs = keep
	sort.Slice(spec.Outputs, func(i, j int) bool { return spec.Outputs[i].Name < spec.Outputs[j].Name })
	return changed, nil
}

func outputsEqual(a, b any) bool {
	norm := func(v any) any {
		j, err := json.Marshal(v)
		if err != nil {
			return v
		}
		var out any
		_ = json.Unmarshal(j, &out)
		return out
	}
	x, y := norm(a), norm(b)
	if s, ok := x.(string); ok {
		if t, ok := y.(string); ok {
			return strings.TrimSpace(s) == strings.TrimSpace(t)
		}
	}
	return reflect.DeepEqual(x, y)
}
