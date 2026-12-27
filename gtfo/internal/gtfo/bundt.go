// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"

	"github.com/highfivelabs/catalog/tools/convert"
	"sort"
	"strings"
)

// BundtOptions name what the import lands in. The output shape is the
// design's draft (drafts/tf-offramp/README.md in Bundt, "Output shape"):
// documents as apps/bundt/spec defines them, with no field the specs lack.
type BundtOptions struct {
	// Name is the StackTemplate's and the StackInstance's name: the
	// Terraform root module's (its directory).
	Name    string
	Team    string
	Env     string
	Target  string
	Version string // the Packages' and the StackTemplate's version
	// Namespace is the Environment's namespace on its Target.
	Namespace string
	// KCCVersion is the Config Connector provider version the
	// Environment pins.
	KCCVersion string
	// Providers pins the other providers the objects need, by Bundt's
	// provider name (providers.md R10): hfl.kcc-extensions, aws.ack-<service>,
	// hfl.ack-extensions. One the objects need and this does not pin is
	// left out of the Environment, with a note.
	Providers map[string]string
	// Existing says that Bundt has the Environment, its Team and its Cluster
	// already: none of them is written, so the plan changes none of them.
	Existing bool
	// Graduation, when set, says which calls graduate to an input set of a
	// catalog chart (Graduate); the rest keep frozen Packages.
	Graduation *Graduation
	// DependsOn adds dependencies the state does not record, by component:
	// a Terragrunt unit's dependency and dependencies blocks, whose order
	// Terragrunt keeps between units (each with its own state).
	DependsOn map[string][]string
}

// Component is one StackTemplate component: the objects of one root module
// call, or of the root module itself.
type Component struct {
	Name      string
	Package   string
	Objects   []*Object
	DependsOn []string
	// Graduated is set when the call graduates to a catalog chart: the
	// component names that chart's Package, not a frozen one.
	Graduated *Graduated
}

// Bundle is what the converter writes for Bundt.
type Bundle struct {
	// Removed are the files of an earlier run that Write removed.
	Removed    []string
	Components []*Component
	// Catalog holds the Packages and the StackTemplate.
	Catalog []map[string]any
	// Record holds the Environment, unless Bundt has it, and the
	// StackInstance. One plan takes it with the catalog (PlanCommand).
	Record []map[string]any
	// Prereqs are the Team and the Target the record names, for a Bundt
	// that does not have them yet.
	Prereqs []map[string]any
	Notes   []string
	// Blocked says what stops the bundle from being planned: a cycle between
	// Components that cannot merge. Bundt blocks a cycle (plans.md), so the
	// converter says so and keeps every dependsOn.
	Blocked []string
	// Graduation is the check of each call against its chart, when made.
	Graduation *Graduation
}

// Group puts objects into components: one per root module call (its
// name), and `root` for what the root module declares itself. The
// StackTemplate's dependsOn follows Terraform's dependencies between calls.
func Group(objs []*Object, opt BundtOptions) *Bundle {
	byCall := map[string]*Component{}
	var order []string
	callOf := map[string]string{} // address without key -> component
	for _, o := range objs {
		name := componentName(o.Call)
		c := byCall[name]
		if c == nil {
			c = &Component{Name: name, Package: fitName(sanitize(opt.Name+"-"+name), "")}
			byCall[name] = c
			order = append(order, name)
		}
		c.Objects = append(c.Objects, o)
		callOf[stripKeys(o.Source)] = name
	}
	b := &Bundle{}
	for _, name := range order {
		c := byCall[name]
		deps := map[string]bool{}
		for _, o := range c.Objects {
			for _, d := range o.Deps {
				dc, ok := callOf[stripKeys(d)]
				if !ok {
					// A dependency on a data source or a terraform-only
					// resource: nothing to order.
					dc = componentName(rootCall(modulePart(d)))
					if _, known := byCall[dc]; !known {
						continue
					}
				}
				if dc != name {
					deps[dc] = true
				}
			}
		}
		for _, d := range opt.DependsOn[name] {
			if _, known := byCall[d]; known && d != name {
				deps[d] = true
			}
		}
		for d := range deps {
			c.DependsOn = append(c.DependsOn, d)
		}
		sort.Strings(c.DependsOn)
		b.Components = append(b.Components, c)
	}
	b.resolveCycles(opt)
	b.Graduation = opt.Graduation
	b.build(opt)
	return b
}

// resolveCycles repairs a cycle between Components. A Terraform resource
// graph has none, so a cycle comes from grouping resources by call (A1 to B1
// to A2): the Components in it merge into one, named for its parts, which
// keeps every object and every other Component's order. A Component that
// graduates to a catalog chart cannot merge into another (its chart is its
// own), so a cycle through one blocks, with every dependsOn left in place.
func (b *Bundle) resolveCycles(opt BundtOptions) {
	graduates := func(name string) bool {
		if opt.Graduation == nil {
			return false
		}
		g := opt.Graduation.Calls[name]
		return g != nil && g.OK()
	}
	for {
		cyc := cycle(b.Components)
		if len(cyc) == 0 {
			return
		}
		for _, n := range cyc {
			if graduates(n) {
				b.Blocked = append(b.Blocked, fmt.Sprintf("the components %s depend on each other in a cycle, and %s graduates to a catalog chart, so they cannot merge; Bundt blocks a cycle (plans.md), so split the module call or ungraduate it", strings.Join(cyc, ", "), n))
				b.Notes = append(b.Notes, "blocked: "+b.Blocked[len(b.Blocked)-1])
				return
			}
		}
		in := map[string]bool{}
		for _, n := range cyc {
			in[n] = true
		}
		merged := &Component{Name: fitName(strings.Join(cyc, "-"), "")}
		merged.Package = fitName(sanitize(opt.Name+"-"+merged.Name), "")
		deps := map[string]bool{}
		var out []*Component
		placed := false
		for _, c := range b.Components {
			if !in[c.Name] {
				out = append(out, c)
				continue
			}
			merged.Objects = append(merged.Objects, c.Objects...)
			for _, d := range c.DependsOn {
				if !in[d] {
					deps[d] = true
				}
			}
			if !placed {
				out = append(out, merged)
				placed = true
			}
		}
		for _, c := range out {
			if c == merged {
				continue
			}
			set := map[string]bool{}
			for _, d := range c.DependsOn {
				if in[d] {
					d = merged.Name
				}
				set[d] = true
			}
			c.DependsOn = c.DependsOn[:0]
			for d := range set {
				c.DependsOn = append(c.DependsOn, d)
			}
			sort.Strings(c.DependsOn)
		}
		for d := range deps {
			merged.DependsOn = append(merged.DependsOn, d)
		}
		sort.Strings(merged.DependsOn)
		b.Components = out
		b.Notes = append(b.Notes, fmt.Sprintf("the components %s depended on each other in a cycle through Terraform's resource-level dependencies; they merged into %s, which keeps every object and every other component's order (Bundt blocks a cycle, plans.md)", strings.Join(cyc, ", "), merged.Name))
	}
}

func componentName(call string) string {
	if call == "" {
		return "root"
	}
	return sanitize(call)
}

// modulePart gives the module path of an address (without the resource).
func modulePart(addr string) string {
	parts := strings.Split(addr, ".")
	var out []string
	for i := 0; i+1 < len(parts); i += 2 {
		if parts[i] != "module" {
			break
		}
		out = append(out, parts[i], parts[i+1])
	}
	return strings.Join(out, ".")
}

// stripKeys removes instance keys: a.b["x"].c[0] is a.b.c.
func stripKeys(addr string) string {
	var b strings.Builder
	depth := 0
	inStr := false
	for i := 0; i < len(addr); i++ {
		c := addr[i]
		switch {
		case inStr:
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
		case c == '[':
			depth++
		case c == ']':
			depth--
		case c == '"' && depth > 0:
			inStr = true
		case depth == 0:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func cycle(cs []*Component) []string {
	deps := map[string][]string{}
	for _, c := range cs {
		deps[c.Name] = c.DependsOn
	}
	state := map[string]int{}
	var stack, found []string
	var visit func(string) bool
	visit = func(n string) bool {
		state[n] = 1
		stack = append(stack, n)
		for _, d := range deps[n] {
			if state[d] == 1 {
				for i, s := range stack {
					if s == d {
						found = append([]string(nil), stack[i:]...)
					}
				}
				return true
			}
			if state[d] == 0 && visit(d) {
				return true
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = 2
		return false
	}
	for _, c := range cs {
		if state[c.Name] == 0 && visit(c.Name) {
			sort.Strings(found)
			return found
		}
	}
	return nil
}

// bundtAPI is the apiVersion of the Bundt documents the converter writes.
const bundtAPI = "bundt.hfl.dev/v1beta1"

func (b *Bundle) build(opt BundtOptions) {
	kccVersion := opt.KCCVersion
	tcomps := map[string]any{}
	instValues := map[string]any{}
	graduated := map[string]bool{}
	for _, c := range b.Components {
		if opt.Graduation != nil {
			for _, g := range opt.Graduation.Calls {
				if g.Component == c.Name && g.OK() {
					c.Graduated = g
					graduated[c.Name] = true
				}
			}
		}
	}
	for _, c := range b.Components {
		if g := c.Graduated; g != nil {
			c.Package = g.Chart.Package
			inputs := map[string]any{}
			for _, p := range append(append(convertOrdered{}, g.Inputs...), g.Import...) {
				inputs[p.Key] = literalIfFrozen(p, g, graduated)
			}
			tc := map[string]any{
				"package": map[string]any{"name": g.Chart.Package, "version": g.Chart.Version},
				"inputs":  inputs,
			}
			if len(c.DependsOn) > 0 {
				var d []any
				for _, x := range c.DependsOn {
					d = append(d, x)
				}
				tc["dependsOn"] = d
			}
			tcomps[c.Name] = tc
			if len(g.Values) > 0 {
				vals := map[string]any{}
				for _, p := range g.Values {
					vals[p.Key] = literalIfFrozen(p, g, graduated)
				}
				instValues[c.Name] = map[string]any{"inputs": vals}
			}
			continue
		}
		pkg := map[string]any{
			"apiVersion": bundtAPI,
			"kind":       "Package",
			"metadata": map[string]any{
				"name":        c.Package,
				"annotations": map[string]any{"gtfo.hfl.dev/manifests": "packages/" + c.Package + "/manifests"},
			},
			"spec": map[string]any{
				"version": opt.Version,
				"engine":  "manifests",
				// Bundt keeps the files itself: they go with the plan
				// (PlanCommand), and no registry is needed.
				"source":    map[string]any{"stored": true},
				"outputs":   map[string]any{},
				"providers": providerList(c.Objects),
			},
		}
		if fo := fieldOwners(c.Objects); len(fo) > 0 {
			pkg["spec"].(map[string]any)["fieldOwners"] = fo
		}
		b.Catalog = append(b.Catalog, pkg)
		tc := map[string]any{
			"package": map[string]any{"name": c.Package, "version": opt.Version},
			"inputs":  map[string]any{},
		}
		if len(c.DependsOn) > 0 {
			var d []any
			for _, x := range c.DependsOn {
				d = append(d, x)
			}
			tc["dependsOn"] = d
		}
		tcomps[c.Name] = tc
	}
	b.Catalog = append(b.Catalog, map[string]any{
		"apiVersion": bundtAPI,
		"kind":       "StackTemplate",
		"metadata":   map[string]any{"name": opt.Name},
		"spec":       map[string]any{"version": opt.Version, "components": tcomps},
	})
	project := commonProject(b.Components)
	pins := map[string]any{}
	for _, c := range b.Components {
		objs := c.Objects
		if c.Graduated != nil {
			pins[kccProvider] = kccVersion // the catalog's charts render Config Connector's kinds
		}
		for _, n := range providerNames(objs) {
			if n == kccProvider {
				pins[n] = kccVersion
			} else if v := opt.Providers[n]; v != "" {
				pins[n] = v
			} else if _, seen := pins[n]; !seen {
				pins[n] = nil
			}
		}
	}
	for _, n := range sortedKeys(pins) {
		if pins[n] == nil {
			delete(pins, n)
			b.Notes = append(b.Notes, fmt.Sprintf("the objects need the provider %s, which no --provider pins: add it to the Environment's providers (environments.md R3 R15) before the plan", n))
		}
	}
	env := map[string]any{
		// spec.clusters is the only form (environments.md R27).
		"clusters":  map[string]any{opt.Target: map[string]any{"namespaces": []any{opt.Namespace}}},
		"providers": pins,
	}
	if project != "" {
		env["cloud"] = map[string]any{"gcp": map[string]any{"project": project}}
	}
	// The import's StackInstance adopts: it takes over what it meets and
	// keeps every cloud resource when something is deleted.
	instance := map[string]any{
		"stackTemplate":  map[string]any{"name": opt.Name, "version": opt.Version},
		"adopt":          true,
		"cloudResources": "keep",
	}
	// A component goes in the namespace named after its StackInstance unless
	// told otherwise, and the Environment has another one.
	if opt.Namespace != "" {
		for _, c := range b.Components {
			v, _ := instValues[c.Name].(map[string]any)
			if v == nil {
				v = map[string]any{}
				instValues[c.Name] = v
			}
			v["namespace"] = opt.Namespace
		}
	}
	if len(instValues) > 0 {
		instance["components"] = instValues
	}
	b.Record = []map[string]any{
		{"apiVersion": bundtAPI, "kind": "Environment", "metadata": map[string]any{"name": opt.Env, "scope": opt.Team}, "spec": env},
		{"apiVersion": bundtAPI, "kind": "StackInstance", "metadata": map[string]any{"name": opt.Name, "scope": opt.Team + "/" + opt.Env}, "spec": instance},
	}
	if opt.Existing {
		b.Record = b.Record[1:]
		return
	}
	b.Prereqs = []map[string]any{
		{"apiVersion": bundtAPI, "kind": "Team", "metadata": map[string]any{"name": opt.Team, "displayName": opt.Team}, "spec": map[string]any{}},
		// Only a Cluster's home Environment may set its providers' versions.
		{"apiVersion": bundtAPI, "kind": "Cluster", "metadata": map[string]any{"name": opt.Target}, "spec": map[string]any{"homeEnvironment": opt.Team + "/" + opt.Env}},
	}
}

// fieldOwners lists fields another controller sets on what the component
// renders (BND-529: fieldOwners replaces managedElsewhere): a node pool's
// size under its autoscaler. A Package's entries are defaults for every
// component built from it.
func fieldOwners(objs []*Object) []any {
	var out []any
	seen := map[string]bool{}
	for _, o := range objs {
		if o.Kind == "ContainerNodePool" && dig(o.Obj, "spec", "autoscaling") != nil && !seen["np"] {
			seen["np"] = true
			out = append(out, map[string]any{
				"kind":   "ContainerNodePool",
				"path":   "spec.nodeCount",
				"owner":  "gke-node-pool-autoscaler",
				"reason": "The node pool's autoscaler sets the node count.",
			})
		}
	}
	return out
}

// commonProject is the project most objects name, for the Environment's
// cloud account.
func commonProject(cs []*Component) string {
	count := map[string]int{}
	for _, c := range cs {
		for _, o := range c.Objects {
			p := str(dig(o.Obj, "metadata", "annotations", "cnrm.cloud.google.com/project-id"))
			if p == "" {
				p = strings.TrimPrefix(str(dig(o.Obj, "spec", "projectRef", "external")), "projects/")
			}
			if p != "" {
				count[p]++
			}
		}
	}
	best, n := "", 0
	for _, p := range sortedKeys(count) {
		if count[p] > n {
			best, n = p, count[p]
		}
	}
	return best
}

type convertOrdered = convert.Ordered

// literalIfFrozen writes a value that reads another component's output as
// the value it resolved to, when that component stays a frozen Package
// (which has no outputs).
func literalIfFrozen(p convert.Pair, g *Graduated, graduated map[string]bool) any {
	for _, r := range refsIn(p.Value) {
		if !graduated[r] {
			if v, ok := g.Effective[p.Key]; ok {
				return v
			}
		}
	}
	return p.Value
}

// kccProvider is Config Connector's name in Bundt.
const kccProvider = "google.kcc"

// providerOf is the Bundt provider (providers.md R10) an object's
// apiVersion belongs to: Config Connector's,
// config-connector-extensions', one ACK controller's, ack-extensions' or
// github-krm-extensions'.
func providerOf(apiVersion string) string {
	g, _, _ := strings.Cut(apiVersion, "/")
	switch {
	case strings.HasSuffix(g, ".cnrm.cloud.google.com"):
		return kccProvider
	case strings.HasSuffix(g, ".gcp.hfl.dev"):
		return "hfl.kcc-extensions"
	case strings.HasSuffix(g, ".services.k8s.aws"):
		return "aws.ack-" + strings.TrimSuffix(g, ".services.k8s.aws")
	case strings.HasSuffix(g, ".aws.hfl.dev"):
		return "hfl.ack-extensions"
	case strings.HasSuffix(g, ".github.hfl.dev"):
		return "hfl.github-krm-extensions"
	case strings.HasSuffix(g, ".azure.com"):
		return "azure.aso"
	case strings.HasSuffix(g, ".azure.hfl.dev"):
		return "hfl.aso-extensions"
	}
	return ""
}

// providerNames lists the providers objects need, sorted.
func providerNames(objs []*Object) []string {
	seen := map[string]bool{}
	for _, o := range objs {
		if n := providerOf(str(o.Obj["apiVersion"])); n != "" {
			seen[n] = true
		}
	}
	return sortedKeys(seen)
}

// providerList is providerNames as a Package's spec.providers.
func providerList(objs []*Object) []any {
	var out []any
	for _, n := range providerNames(objs) {
		out = append(out, n)
	}
	return out
}
