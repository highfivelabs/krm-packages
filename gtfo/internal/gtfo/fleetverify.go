// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// FleetVerification is a fleet chart's proof: it lints, and renders every
// instance of its flavor, from that instance's values, with no difference
// from its state.
type FleetVerification struct {
	Chart      string
	Lint       string
	Err        string
	Collisions []string
	Instances  []InstanceVerification
}

// InstanceVerification is one instance's render against its state.
type InstanceVerification struct {
	Name        string
	Differences []Difference
	Err         string
}

// OK is a chart that lints and renders every instance exactly.
func (v *FleetVerification) OK() bool {
	if v.Err != "" || v.Lint != "" || len(v.Instances) == 0 {
		return false
	}
	for _, in := range v.Instances {
		if in.Err != "" || len(in.Differences) > 0 {
			return false
		}
	}
	return true
}

// VerifyFleet lints the chart, renders each instance with its values and
// compares the render with that instance's objects, then renders three new
// instances into one project and lists the identities they share.
func VerifyFleet(spec *ChartSpec, dir string, objs map[string][]*Object) *FleetVerification {
	v := &FleetVerification{Chart: spec.Chart.Name}
	cmd := exec.Command("helm", "lint", dir)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		v.Lint = strings.TrimSpace(out.String())
	}
	for _, in := range spec.Fleet.Instances {
		iv := InstanceVerification{Name: in.Name}
		rendered, err := renderChart(dir, proofRelease(spec.Chart.Name), "", instanceValues(spec, in))
		if err != nil {
			iv.Err = err.Error()
			v.Instances = append(v.Instances, iv)
			continue
		}
		want := make([]SpecRes, len(objs[in.Name]))
		for i, o := range objs[in.Name] {
			want[i] = SpecRes{Kind: o.Kind, Object: deepCopy(o.Obj).(map[string]any)}
		}
		internalRefs(want, false)
		var b []map[string]any
		for _, w := range want {
			b = append(b, w.Object)
		}
		iv.Differences = append(Compare(rendered, b), metaDiffs(rendered, b)...)
		v.Instances = append(v.Instances, iv)
	}
	v.Collisions, v.Err = collisions(spec, dir)
	return v
}

// renameDiagnosticPath keeps the chart identity in Helm's errors when a
// generated artifact is replayed in a different directory.
func (v *FleetVerification) renameDiagnosticPath(from, to string) {
	absolute, err := filepath.Abs(from)
	if err != nil {
		absolute = from
	}
	replace := strings.NewReplacer(absolute, to, from, to)
	v.Lint, v.Err = replace.Replace(v.Lint), replace.Replace(v.Err)
	for i := range v.Instances {
		v.Instances[i].Err = replace.Replace(v.Instances[i].Err)
	}
}

// FleetVerifyReport is the verification as markdown.
func FleetVerifyReport(v *FleetVerification) string {
	var b strings.Builder
	status := "**zero diff: the chart renders every instance exactly**"
	if !v.OK() {
		status = "**not proven**"
	}
	fmt.Fprintf(&b, "# Verify: %s\n\n%s\n\n", v.Chart, status)
	if v.Err != "" {
		fmt.Fprintf(&b, "Error: %s\n\n", v.Err)
	}
	if v.Lint != "" {
		fmt.Fprintf(&b, "## helm lint\n\n```\n%s\n```\n\n", v.Lint)
	} else {
		b.WriteString("- helm lint: passed\n")
	}
	for _, in := range v.Instances {
		if in.Err != "" {
			fmt.Fprintf(&b, "- %s: render failed: %s\n", in.Name, in.Err)
			continue
		}
		fmt.Fprintf(&b, "- %s (`instances/%s.yaml`): %d differences from its state\n", in.Name, in.Name, len(in.Differences))
		for _, d := range in.Differences {
			fmt.Fprintf(&b, "  - %s\n", d)
		}
	}
	fmt.Fprintf(&b, "- collisions across three new instances in one project: %d\n", len(v.Collisions))
	for _, c := range v.Collisions {
		fmt.Fprintf(&b, "  - %s\n", c)
	}
	return b.String()
}

// FleetReport summarizes a fleet's charts.
func FleetReport(r *FleetResult) string {
	var b strings.Builder
	b.WriteString("# Charts composed from a fleet of Terraform states\n\n| Chart | Flavor | Instances | Resources | Values | Questions | Verified |\n| --- | --- | --- | --- | --- | --- | --- |\n")
	for _, c := range r.Charts {
		ok := "yes"
		if !c.Verify.OK() {
			ok = "**no**"
		}
		var names []string
		for _, in := range c.Spec.Fleet.Instances {
			names = append(names, in.Name)
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %d | %d | %d | %s |\n", c.Spec.Chart.Name, c.Spec.Fleet.Flavor, strings.Join(names, ", "), len(c.Spec.Resources), len(c.Spec.Values), len(c.Spec.Questions), ok)
	}
	for _, c := range r.Charts {
		if len(c.Spec.Findings) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n## %s\n\n", c.Spec.Chart.Name)
		for _, f := range c.Spec.Findings {
			if f.Resource != "" {
				fmt.Fprintf(&b, "- `%s`: %s\n", f.Resource, f.Reason)
			} else {
				fmt.Fprintf(&b, "- %s\n", f.Reason)
			}
		}
	}
	if len(r.Findings) > 0 {
		b.WriteString("\n## Not carried by the conversion\n\n")
		for _, f := range r.Findings {
			fmt.Fprintf(&b, "- `%s` (%s, %s): %s\n", f.Source, f.Type, f.Class, f.markdownReason())
		}
	}
	if len(r.Blocked) > 0 {
		b.WriteString("\n## Blocked\n\nNo chart was written for these.\n\n")
		for _, x := range r.Blocked {
			fmt.Fprintf(&b, "- %s\n", x)
		}
	}
	return b.String()
}

// FleetQuestions is every chart's questions, for fleet.json.
type FleetQuestions struct {
	APIVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Charts     []FleetSummary `json:"charts"`
	// Blocked says what kept a chart from being written.
	Blocked []string `json:"blocked,omitempty"`
}

// FleetSummary is one chart in fleet.json.
type FleetSummary struct {
	Chart     string         `json:"chart"`
	Call      string         `json:"call"`
	Flavor    string         `json:"flavor"`
	Grouping  string         `json:"grouping"`
	Source    string         `json:"source,omitempty"`
	Ref       string         `json:"ref,omitempty"`
	Instances []string       `json:"instances"`
	Verified  bool           `json:"verified"`
	Findings  []SpecFinding  `json:"findings,omitempty"`
	Questions []SpecQuestion `json:"questions,omitempty"`
}

// Summary is the machine-readable fleet result: charts, findings and the
// questions an agent can ask the customer (BND-61).
func (r *FleetResult) Summary() FleetQuestions {
	out := FleetQuestions{APIVersion: ChartSpecAPIVersion, Kind: "FleetComposition", Blocked: r.Blocked}
	for _, c := range r.Charts {
		s := FleetSummary{Chart: c.Spec.Chart.Name, Call: orDefault(c.Spec.Source.Call, "root"), Flavor: c.Spec.Fleet.Flavor, Grouping: c.Spec.Fleet.Grouping,
			Source: c.Spec.Fleet.Source, Ref: c.Spec.Fleet.Ref, Verified: c.Verify.OK(), Findings: c.Spec.Findings, Questions: c.Spec.Questions}
		for _, in := range c.Spec.Fleet.Instances {
			s.Instances = append(s.Instances, in.Name)
		}
		out.Charts = append(out.Charts, s)
	}
	return out
}
