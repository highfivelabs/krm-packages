// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

// Representative inputs for a module with no states (BND-216, "Terraform
// module source"): without instances there is nothing to prove zero diff
// against, so the chart is checked against the source itself for a set
// of inputs that exercises each variable. The set is a baseline (every
// default, a placeholder for each required variable) and, for each
// variable, one case that changes only it: a flipped bool, the next
// allowed value, a list with one more element. Every case passes the
// module's own validations. Each case is evaluated (modeval.go) into a
// synthetic instance, and the composed chart must render every instance
// from that instance's values.

import (
	"fmt"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// InputCase is one set of inputs to a module.
type InputCase struct {
	// Name is "baseline", or the variable the case changes.
	Name   string         `json:"name"`
	Inputs map[string]any `json:"inputs"`
}

// RepresentativeInputs is the baseline and one case per variable. A
// variable no valid value can be found for is reported, not varied.
func (m *Module) RepresentativeInputs() ([]InputCase, []SpecFinding) {
	var findings []SpecFinding
	base := map[string]any{}
	for _, v := range m.Variables {
		if v.HasDefault && !v.Default.IsNull() {
			base[v.Name] = v.DefaultJSON()
			continue
		}
		found := false
		for _, c := range candidates(v) {
			if m.validVar(v, c) {
				base[v.Name] = c
				found = true
				break
			}
		}
		if !found {
			if v.HasDefault {
				continue // null default: leave it null
			}
			findings = append(findings, SpecFinding{Reason: fmt.Sprintf("variable %s is required and no placeholder passes its type and validation; give the composer an example value", v.Name)})
		}
	}
	if _, err := m.prepareVars(toCty(base)); err != nil {
		findings = append(findings, SpecFinding{Reason: fmt.Sprintf("the baseline inputs are refused: %v", err)})
		return nil, findings
	}
	cases := []InputCase{{Name: "baseline", Inputs: base}}
	for _, v := range m.Variables {
		varied := false
		for _, c := range candidates(v) {
			if sameValue(c, base[v.Name]) {
				continue
			}
			in := copyInputs(base)
			in[v.Name] = c
			if _, err := m.prepareVars(toCty(in)); err != nil {
				continue
			}
			cases = append(cases, InputCase{Name: v.Name, Inputs: in})
			varied = true
			break
		}
		if !varied {
			findings = append(findings, SpecFinding{Reason: fmt.Sprintf("variable %s: no second value passes its type and validation, so no case varies it", v.Name)})
		}
	}
	return cases, findings
}

// validVar checks one value against a variable's type and validations,
// the other variables unknown (a condition that reads them is skipped).
func (m *Module) validVar(v *ModVariable, x any) bool {
	val, err := anyToCty(x, cty.DynamicPseudoType)
	if err != nil {
		return false
	}
	if v.Type != cty.DynamicPseudoType {
		if val, err = convertTo(val, v.Type); err != nil {
			return false
		}
	}
	single := &Module{Variables: []*ModVariable{v}}
	_, err = single.prepareVars(map[string]cty.Value{v.Name: val})
	return err == nil
}

func toCty(in map[string]any) map[string]cty.Value {
	out := map[string]cty.Value{}
	for k, x := range in {
		if v, err := anyToCty(x, cty.DynamicPseudoType); err == nil {
			out[k] = v
		}
	}
	return out
}

func copyInputs(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// candidates are values to try for a variable, in order: the allowed
// ones when a validation enumerates them, else values of its type shaped
// by its name (a region looks like a region).
func candidates(v *ModVariable) []any {
	for _, val := range v.Validations {
		if len(val.Allowed) > 0 {
			return val.Allowed
		}
	}
	var def any
	if v.HasDefault {
		def = v.DefaultJSON()
	}
	return valuesOf(v.Type, v.Name, def)
}

var (
	regionSamples = []any{"us-central1", "europe-west1", "us-east1"}
	zoneSamples   = []any{"us-central1-a", "us-central1-b", "europe-west1-b"}
)

func valuesOf(t cty.Type, name string, def any) []any {
	base := token(name)
	switch {
	case t == cty.Bool:
		return []any{true, false}
	case t == cty.Number:
		out := []any{}
		if f, ok := def.(float64); ok {
			out = append(out, f+1, f*2)
		}
		if i, ok := def.(int64); ok {
			out = append(out, i+1, i*2)
		}
		return append(out, int64(1), int64(2), int64(3), int64(0))
	case t == cty.String, t == cty.DynamicPseudoType:
		n := strings.ToLower(name)
		switch {
		case strings.Contains(n, "zone"):
			return zoneSamples
		case strings.Contains(n, "region") || n == "location":
			return regionSamples
		case strings.Contains(n, "project"):
			return []any{"example-project", "example-project-b"}
		case strings.Contains(n, "member") || strings.Contains(n, "reader") || strings.Contains(n, "principal"):
			return []any{"user:" + base + "a@example.com", "user:" + base + "b@example.com"}
		}
		return []any{base + "a", base + "b", "alpha", "bravo"}
	case t.IsListType() || t.IsSetType():
		elems := valuesOf(t.ElementType(), strings.TrimSuffix(name, "s"), nil)
		out := []any{[]any{}}
		if l, ok := def.([]any); ok && len(l) > 0 {
			out = []any{append(append([]any{}, l...), elems[len(elems)-1])}
		}
		return append(out, []any{elems[0]}, []any{elems[0], elems[1%len(elems)]})
	case t.IsMapType():
		elems := valuesOf(t.ElementType(), name, nil)
		out := []any{map[string]any{}}
		if mm, ok := def.(map[string]any); ok && len(mm) > 0 {
			c := map[string]any{}
			for k, x := range mm {
				c[k] = x
			}
			c[base] = elems[0]
			out = []any{c}
		}
		return append(out, map[string]any{base: elems[0]})
	case t.IsObjectType():
		obj := map[string]any{}
		for an, at := range t.AttributeTypes() {
			if t.AttributeOptional(an) {
				continue
			}
			obj[an] = valuesOf(at, an, nil)[0]
		}
		return []any{obj}
	}
	return nil
}

// token is a variable's name as a lowercase name fragment (8 characters
// at most, so names built from it stay short).
func token(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == "" || s[0] < 'a' || s[0] > 'z' {
		s = "v" + s
	}
	if len(s) > 8 {
		s = s[:8]
	}
	return s
}
