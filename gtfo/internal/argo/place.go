// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// placeOf is where a destination of Argo CD is in Bundt.
func (im *importer) placeOf(a app) (Place, error) {
	to := asDoc(a.spec["destination"])
	if isOwn(to) && a.within != nil {
		to = a.within
	}
	name, server := str(to["name"]), str(to["server"])
	if name == "" && server == "" {
		return Place{}, fmt.Errorf("it has no destination cluster")
	}
	if name == "" && server == inClusterServer {
		name = inCluster
	}
	for _, c := range im.opt.Clusters {
		if name == "" && strings.TrimRight(c.Server, "/") == strings.TrimRight(server, "/") {
			name = c.Name
		}
	}
	for _, key := range []string{name, server} {
		if p, ok := im.opt.Environments[key]; ok && key != "" {
			return p, nil
		}
	}
	if name == "" {
		return Place{}, fmt.Errorf("its destination %s is a cluster gtfo has no name for: give it with --environment %s=ENVIRONMENT@CLUSTER", server, server)
	}
	slug := slugOf(name)
	if len(notSlug.ReplaceAllString(name, "-")) > 63 {
		return Place{}, fmt.Errorf("the name of its destination %s is too long for an Environment: give one with --environment %s=ENVIRONMENT@CLUSTER", name, name)
	}
	if other := im.places[slug]; other != "" && other != name {
		return Place{}, fmt.Errorf("its destination %s would have the name of %s: give each its own with --environment %s=ENVIRONMENT@CLUSTER", name, other, name)
	}
	im.places[slug] = name
	return Place{Env: slug, Cluster: slug}, nil
}

// isOwn reports whether a destination is the cluster that Argo CD runs in.
func isOwn(to doc) bool {
	return str(to["name"]) == inCluster || strings.TrimRight(str(to["server"]), "/") == inClusterServer
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// slugOf is a text as a name in Bundt.
func slugOf(s string) string {
	s = strings.Trim(notSlug.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

// instance is what becomes one StackInstance.
type instance struct {
	place Place
	// apart tells it from another one in the same Environment.
	apart string
	parts []part
}

// place writes a stack: a StackInstance for each Environment, and for each
// namespace of one where two Applications deploy the same source. Those that run
// the same Packages share a StackTemplate.
func (im *importer) place(s stack, said map[string]notes) {
	var instances []*instance
	entries := map[string]*Entry{}
	var order []string
	for _, p := range s.parts {
		if entries[p.app.id()] == nil {
			entries[p.app.id()] = &Entry{Object: p.app.id(), File: p.app.file, From: p.app.parent, Notes: said[p.app.id()].warnings}
			order = append(order, p.app.id())
		}
	}
	twice := map[string]map[string]int{}
	placed := map[string]Place{}
	for _, p := range s.parts {
		at, err := im.placeOf(p.app)
		if err != nil {
			entries[p.app.id()].Why = scrubbed(err.Error())
			continue
		}
		placed[p.app.id()] = at
		k := at.Env + "\x00" + at.Cluster
		if twice[k] == nil {
			twice[k] = map[string]int{}
		}
		twice[k][p.key]++
	}
	for _, p := range s.parts {
		at, ok := placed[p.app.id()]
		if !ok {
			continue
		}
		apart := ""
		if slices.ContainsFunc(slices.Collect(maps.Values(twice[at.Env+"\x00"+at.Cluster])), func(n int) bool { return n > 1 }) {
			apart = p.namespace
			if slices.ContainsFunc(s.parts, func(o part) bool {
				return o.app.id() != p.app.id() && placed[o.app.id()] == at && o.namespace == p.namespace && o.key == p.key
			}) {
				apart = p.app.name
			}
		}
		i := slices.IndexFunc(instances, func(one *instance) bool { return one.place == at && one.apart == apart })
		if i < 0 {
			i, instances = len(instances), append(instances, &instance{place: at, apart: apart})
		}
		instances[i].parts = append(instances[i].parts, p)
	}
	// The components of instances that run the same sources have one name.
	type template struct {
		name       string
		components map[string]string
	}
	var templates []*template
	for _, in := range instances {
		components := map[string]string{}
		named := map[string]part{}
		for _, p := range in.parts {
			name := slugOf(p.name)
			if len(instances) > 1 {
				name = slugOf(p.pkg.name)
				if len(in.parts) == 1 {
					name = slugOf(s.name)
				}
			}
			for i := 2; named[name].pkg != nil; i++ {
				name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, fmt.Sprintf("-%d", i-1)), i)
			}
			named[name], components[name] = p, im.pack(p.pkg)
		}
		i := slices.IndexFunc(templates, func(t *template) bool { return maps.Equal(t.components, components) })
		if i < 0 {
			name := slugOf(s.name)
			if len(templates) > 0 {
				name = slugOf(strings.Join(slices.DeleteFunc([]string{s.name, in.place.Env, in.apart}, func(s string) bool { return s == "" }), "-"))
			}
			i, templates = len(templates), append(templates, &template{name: im.unique("StackTemplate", name), components: components})
			im.out.Catalog = append(im.out.Catalog, stackTemplate(templates[i].name, im.opt.Version, components))
		}
		name := slugOf(s.name)
		if in.apart != "" && in.apart != s.name {
			name = slugOf(s.name + "-" + in.apart)
			if strings.HasPrefix(in.apart, s.name+"-") {
				name = slugOf(in.apart)
			}
		}
		name = im.unique("StackInstance/"+in.place.Env, name)
		im.record(name, in, templates[i].name, named)
		for component, p := range named {
			e := entries[p.app.id()]
			e.Component = append(e.Component, strings.Join([]string{im.opt.Team, in.place.Env, name, component}, "/"))
			e.Package = append(e.Package, components[component])
			slices.Sort(e.Component)
		}
	}
	for _, id := range order {
		im.out.Ledger = append(im.out.Ledger, *entries[id])
	}
}

// unique is a name no other document of its kind has.
func (im *importer) unique(kind, name string) string {
	for i := 2; im.names[kind+"/"+name]; i++ {
		name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, fmt.Sprintf("-%d", i-1)), i)
	}
	im.names[kind+"/"+name] = true
	return name
}

// pack writes a Package once, and returns it as NAME@VERSION. Two that differ
// don't share a name and version.
func (im *importer) pack(p *pkg) string {
	name := slugOf(p.name)
	for i := 2; ; i++ {
		ref := name + "@" + p.version
		held := im.packages[ref]
		if held == p || held != nil && held.engine == p.engine && held.tree == p.tree && (p.tree != "" || fmt.Sprint(held.source) == fmt.Sprint(p.source)) {
			return ref
		}
		if held == nil {
			im.packages[ref] = p
			spec := doc{"version": p.version, "engine": p.engine, "source": p.source}
			if providers := providersOf(p.objects); len(providers) > 0 {
				spec["providers"] = providers
			}
			im.out.Catalog = append(im.out.Catalog, doc{
				"apiVersion": bundtAPI, "kind": "Package", "metadata": doc{"name": name}, "spec": spec,
			})
			if p.files != nil {
				im.out.Packages[ref] = p.files
			}
			return ref
		}
		name = fmt.Sprintf("%s-%d", slugOf(p.name), i)
	}
}

func providersOf(objects []doc) []any {
	seen := map[string]bool{}
	for _, o := range objects {
		if p := gtfo.ProviderOf(str(o["apiVersion"])); p != "" {
			seen[p] = true
		}
	}
	var out []any
	for _, p := range slices.Sorted(maps.Keys(seen)) {
		out = append(out, p)
	}
	return out
}

func stackTemplate(name, version string, components map[string]string) doc {
	all := doc{}
	for component, ref := range components {
		pkg, v, _ := strings.Cut(ref, "@")
		all[component] = doc{"package": doc{"name": pkg, "version": v}}
	}
	return doc{"apiVersion": bundtAPI, "kind": "StackTemplate", "metadata": doc{"name": name}, "spec": doc{"version": version, "components": all}}
}

// record writes a StackInstance that takes over what its Applications deploy.
func (im *importer) record(name string, in *instance, template string, named map[string]part) {
	components := doc{}
	var hidden []string
	k := in.place.Env + "@" + in.place.Cluster
	if im.used[k] == nil {
		im.used[k] = map[string]bool{}
	}
	for component, p := range named {
		one := doc{"namespace": p.namespace}
		if p.pkg.engine == "helm" {
			one["releaseName"] = p.release
			if len(p.inputs) > 0 {
				one["inputs"] = gtfo.Literal(p.inputs)
			}
		}
		for _, h := range p.hidden {
			hidden = append(hidden, "spec.components."+component+".inputs."+h)
		}
		components[component] = one
		im.used[k][p.namespace] = true
		for _, o := range p.pkg.objects {
			if n := namespaceOf(o); n != "" {
				im.used[k][n] = true
			}
		}
	}
	meta := doc{"name": name, "scope": im.opt.Team + "/" + in.place.Env}
	if len(hidden) > 0 {
		slices.Sort(hidden)
		meta["annotations"] = doc{sensitiveMark: strings.Join(hidden, ",")}
	}
	im.out.Record = append(im.out.Record, doc{
		"apiVersion": bundtAPI, "kind": "StackInstance", "metadata": meta,
		"spec": doc{"stackTemplate": doc{"name": template, "version": im.opt.Version}, "adopt": true, "components": components},
	})
}

// prereqs are the Team, the Clusters and the Environments.
func (im *importer) prereqs() error {
	at := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(im.used)) {
		env, cluster, _ := strings.Cut(k, "@")
		if other := at[env]; other != "" && other != cluster {
			return fmt.Errorf("the Environment %s would be on two Clusters, %s and %s: give each destination its own with --environment", env, other, cluster)
		}
		at[env] = cluster
	}
	if im.opt.Existing || len(im.used) == 0 {
		return nil
	}
	im.out.Prereqs = []doc{{"apiVersion": bundtAPI, "kind": "Team", "metadata": doc{"name": im.opt.Team, "displayName": im.opt.Team}, "spec": doc{}}}
	home := map[string]string{}
	for _, k := range slices.Sorted(maps.Keys(im.used)) {
		env, cluster, _ := strings.Cut(k, "@")
		home[cluster] = cmp.Or(home[cluster], im.opt.Team+"/"+env)
	}
	for _, cluster := range slices.Sorted(maps.Keys(home)) {
		im.out.Prereqs = append(im.out.Prereqs, doc{"apiVersion": bundtAPI, "kind": "Cluster", "metadata": doc{"name": cluster}, "spec": doc{"homeEnvironment": home[cluster]}})
	}
	for _, k := range slices.Sorted(maps.Keys(im.used)) {
		env, cluster, _ := strings.Cut(k, "@")
		var namespaces []any
		for _, n := range slices.Sorted(maps.Keys(im.used[k])) {
			namespaces = append(namespaces, n)
		}
		im.out.Prereqs = append(im.out.Prereqs, doc{"apiVersion": bundtAPI, "kind": "Environment", "metadata": doc{"name": env, "scope": im.opt.Team}, "spec": doc{"clusters": doc{cluster: doc{"namespaces": namespaces}}}})
	}
	return nil
}
