// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package coverage

import (
	"fmt"
	"sort"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// Module is one module of the corpus.
type Module struct {
	Module string `json:"module"`
	Repo   string `json:"repo"`
	Tag    string `json:"tag"`
	Cloud  string `json:"cloud"`
	// Downloads is the public registry's all-time count at the corpus's
	// snapshot: the weight of everything the module shows.
	Downloads int64 `json:"downloads"`
}

// Corpus is what is measured.
type Corpus struct {
	Snapshot string   `json:"snapshot"`
	Modules  []Module `json:"modules"`
}

// Example is one planned example, or why it could not be.
type Example struct {
	Module   string         `json:"module"`
	Name     string         `json:"name"`
	Error    string         `json:"error,omitempty"`
	Outcomes []gtfo.Outcome `json:"outcomes,omitempty"`
}

// Share is a count of cloud resources that convert.
type Share struct {
	Converted int `json:"converted"`
	// Total is the resources that name something in a cloud: converted,
	// gaps and refusals. Terraform-only and in-cluster ones are not counted.
	Total int `json:"total"`
}

func (s *Share) add(class string) {
	switch class {
	case gtfo.ClassConverted:
		s.Converted++
		s.Total++
	case gtfo.ClassGap, gtfo.ClassRefused:
		s.Total++
	}
}

func (s Share) percent() float64 {
	if s.Total == 0 {
		return 0
	}
	return 100 * float64(s.Converted) / float64(s.Total)
}

// ModuleResult is one module's measure.
type ModuleResult struct {
	Module
	Planned  int `json:"examplesPlanned"`
	Failed   int `json:"examplesNotPlanned"`
	GapFree  int `json:"examplesGapFree"`
	Examples int `json:"examples"`
	Share
}

// Gap is one resource type that does not convert.
type Gap struct {
	Type     string `json:"type"`
	Provider string `json:"provider"`
	// Weight is the downloads of the modules whose examples hold it.
	Weight    int64  `json:"weight"`
	Modules   int    `json:"modules"`
	Resources int    `json:"resources"`
	Reason    string `json:"reason"`
	// Kinds are the kinds that exist for the type; none puts it in the
	// extensions' backlog.
	Kinds []string `json:"kinds,omitempty"`
}

// ProviderType is one often used type of a provider, with the kinds that
// exist for it.
type ProviderType struct {
	Provider string   `json:"provider"`
	Type     string   `json:"type"`
	Kinds    []string `json:"kinds,omitempty"`
}

// ProviderTypes looks up each provider's often used types. Kubernetes' are
// Kubernetes objects already, and are left out.
func ProviderTypes(byProvider map[string][]string) []ProviderType {
	var providers []string
	for p := range byProvider {
		if p != "kubernetes" {
			providers = append(providers, p)
		}
	}
	sort.Strings(providers)
	var out []ProviderType
	for _, p := range providers {
		for _, t := range byProvider[p] {
			out = append(out, ProviderType{p, t, kindNames(gtfo.Outcome{Type: t})})
		}
	}
	return out
}

// Report is the benchmark's result.
type Report struct {
	Snapshot string `json:"corpusSnapshot"`
	// Headline is the percentage of cloud resources that convert with no
	// gap, each module's share weighted by its downloads.
	Headline float64            `json:"headlinePercent"`
	Clouds   map[string]float64 `json:"cloudPercent"`
	// All counts every planned cloud resource once, unweighted.
	All             Share          `json:"resources"`
	ExamplesPlanned int            `json:"examplesPlanned"`
	ExamplesFailed  int            `json:"examplesNotPlanned"`
	ExamplesGapFree int            `json:"examplesGapFree"`
	Modules         []ModuleResult `json:"modules"`
	// Gtfo is the converter's backlog: a kind exists and gtfo does not
	// carry the resource. Extensions is the types with no kind.
	Gtfo          []Gap          `json:"gtfoBacklog"`
	Extensions    []Gap          `json:"extensionsBacklog"`
	ProviderTypes []ProviderType `json:"providerTypes"`
}

// Measure counts what the examples came to.
func Measure(c Corpus, examples []Example) Report {
	r := Report{Snapshot: c.Snapshot, Clouds: map[string]float64{}}
	weighted, weights := map[string]float64{}, map[string]float64{}
	gaps := map[string]*Gap{}
	seen := map[string]bool{}
	for _, m := range c.Modules {
		mr := ModuleResult{Module: m}
		for _, e := range examples {
			if e.Module != m.Module {
				continue
			}
			mr.Examples++
			if e.Error != "" {
				mr.Failed++
				continue
			}
			mr.Planned++
			var one Share
			for _, o := range e.Outcomes {
				one.add(o.Class)
				mr.add(o.Class)
				r.All.add(o.Class)
				if o.Class != gtfo.ClassGap && o.Class != gtfo.ClassRefused {
					continue
				}
				name := o.Type
				if o.ARM != "" {
					name += " " + o.ARM
				}
				key := o.Provider + "/" + name
				g := gaps[key]
				if g == nil {
					g = &Gap{Type: name, Provider: o.Provider, Reason: o.Reason, Kinds: kindNames(o)}
					gaps[key] = g
				}
				g.Resources++
				if !seen[key+"|"+m.Module] {
					seen[key+"|"+m.Module] = true
					g.Modules++
					g.Weight += m.Downloads
				}
			}
			if one.Converted == one.Total {
				mr.GapFree++
			}
		}
		r.ExamplesPlanned += mr.Planned
		r.ExamplesFailed += mr.Failed
		r.ExamplesGapFree += mr.GapFree
		r.Modules = append(r.Modules, mr)
		if mr.Total > 0 {
			for _, k := range []string{"", m.Cloud} {
				weighted[k] += float64(m.Downloads) * mr.percent()
				weights[k] += float64(m.Downloads)
			}
		}
	}
	for k, w := range weights {
		p := round(weighted[k] / w)
		if k == "" {
			r.Headline = p
		} else {
			r.Clouds[k] = p
		}
	}
	var all []Gap
	for _, g := range gaps {
		all = append(all, *g)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		if a.Weight != b.Weight {
			return a.Weight > b.Weight
		}
		if a.Resources != b.Resources {
			return a.Resources > b.Resources
		}
		return a.Type < b.Type
	})
	for _, g := range all {
		if len(g.Kinds) > 0 {
			r.Gtfo = append(r.Gtfo, g)
		} else {
			r.Extensions = append(r.Extensions, g)
		}
	}
	return r
}

func kindNames(o gtfo.Outcome) []string {
	var out []string
	for _, k := range gtfo.Kinds(o.Type, o.ARM) {
		name := k.Kind + " (" + k.Owner + ")"
		if k.Field != "" {
			name = k.Kind + " " + k.Field + " (" + k.Owner + ")"
		}
		out = append(out, name)
	}
	return out
}

func round(f float64) float64 { return float64(int(f*10+0.5)) / 10 }

// Markdown is the report for people.
func (r Report) Markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Terraform coverage\n\n**gtfo converts %.1f%% of the cloud resources in the most used public Terraform modules.**\n\n", r.Headline)
	b.WriteString("| Cloud | gtfo converts |\n| --- | --- |\n")
	for _, c := range []string{"aws", "google", "azure"} {
		if p, ok := r.Clouds[c]; ok {
			fmt.Fprintf(&b, "| %s | %.1f%% |\n", c, p)
		}
	}
	b.WriteString("\nConverted means an object that fits its kind's schema and carries every configured attribute. Generated by `task gtfo-coverage`; do not edit. How it is measured, and what it does not show: [README.md](README.md).\n\n")
	fmt.Fprintf(&b, "Each module's share is weighted by its registry downloads (corpus of %s). Unweighted, %d of %d planned cloud resources convert (%.1f%%). %d of %d planned examples convert whole; %d more could not be planned and are not counted.\n",
		r.Snapshot, r.All.Converted, r.All.Total, r.All.percent(), r.ExamplesGapFree, r.ExamplesPlanned, r.ExamplesFailed)
	table(&b, "gtfo backlog: a kind exists and gtfo does not carry the resource", "Kinds", r.Gtfo, func(g Gap) string {
		k := g.Kinds
		if len(k) > 3 {
			k = k[:3]
		}
		return strings.Join(k, ", ")
	}, true)
	table(&b, "Extensions backlog: no kind exists", "", r.Extensions, nil, false)
	b.WriteString("\n## Often used types of each provider\n\nNo registry publishes per-type usage, so these are chosen by hand (types.json).\n\n| Provider | Types with a kind | No kind |\n| --- | --- | --- |\n")
	have, of, missing := map[string]int{}, map[string]int{}, map[string][]string{}
	var providers []string
	for _, t := range r.ProviderTypes {
		if of[t.Provider] == 0 {
			providers = append(providers, t.Provider)
		}
		of[t.Provider]++
		if len(t.Kinds) > 0 {
			have[t.Provider]++
		} else {
			missing[t.Provider] = append(missing[t.Provider], "`"+t.Type+"`")
		}
	}
	for _, p := range providers {
		fmt.Fprintf(&b, "| %s | %d of %d | %s |\n", p, have[p], of[p], strings.Join(missing[p], ", "))
	}
	b.WriteString("\n## Modules\n\n| Module | Version | Converts | Resources | Examples planned | Whole |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, m := range r.Modules {
		share := "n/a"
		if m.Total > 0 {
			share = fmt.Sprintf("%.1f%%", m.percent())
		}
		fmt.Fprintf(&b, "| `%s` | %s | %s | %d | %d of %d | %d |\n", m.Module.Module, m.Tag, share, m.Total, m.Planned, m.Examples, m.GapFree)
	}
	return b.String()
}

// table writes one backlog, ranked by use.
func table(b *strings.Builder, title, extra string, gaps []Gap, cell func(Gap) string, why bool) {
	fmt.Fprintf(b, "\n## %s\n\n%d types. Use is the downloads, in millions, of the modules whose examples hold the type.\n\n", title, len(gaps))
	head, rule := "| # | Type | Use (M) | Modules | Resources |", "| --- | --- | --- | --- | --- |"
	if extra != "" {
		head, rule = head+" "+extra+" |", rule+" --- |"
	}
	if why {
		head, rule = head+" Why |", rule+" --- |"
	}
	b.WriteString(head + "\n" + rule + "\n")
	for i, g := range gaps {
		fmt.Fprintf(b, "| %d | `%s` | %.0f | %d | %d |", i+1, g.Type, float64(g.Weight)/1e6, g.Modules, g.Resources)
		if extra != "" {
			fmt.Fprintf(b, " %s |", cell(g))
		}
		if why {
			fmt.Fprintf(b, " %s |", strings.ReplaceAll(g.Reason, "|", "\\|"))
		}
		b.WriteString("\n")
	}
}
