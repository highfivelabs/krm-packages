// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
)

const bundtAPI = "bundt.hfl.dev/v1beta1"

// Options say what is imported, and where it lands in Bundt.
type Options struct {
	// Repo is a checkout, URL its address in the Applications, and Path the
	// folder below which the Applications are.
	Repo, URL, Path, Revision string
	// Checkouts are more repositories, by address.
	Checkouts map[string]string
	Clusters  []Cluster
	// Charts are the digests of charts in registries: REPOSITORY/CHART@VERSION
	// to REPOSITORY@sha256:DIGEST.
	Charts map[string]string
	Team   string
	// Environments name the Environment and the Cluster of a destination.
	Environments map[string]Place
	// Version is that of the StackTemplates, and of a Package that has none.
	Version string
	// Existing: Bundt has the Team, the Clusters and the Environments.
	Existing bool
}

// Place is where a destination of Argo CD is in Bundt.
type Place struct{ Env, Cluster string }

// Entry is what became of one Application, ApplicationSet or other document of
// Argo CD.
type Entry struct {
	Object string `json:"object"`
	File   string `json:"file,omitempty"`
	// From is the ApplicationSet or the app of apps that makes it.
	From string `json:"from,omitempty"`
	// Component is the one it became, as TEAM/ENVIRONMENT/STACKINSTANCE/COMPONENT.
	Component []string `json:"component,omitempty"`
	Package   []string `json:"package,omitempty"`
	// Why it is not converted, and what of it is not carried.
	Why   string   `json:"why,omitempty"`
	Notes []string `json:"notes,omitempty"`
}

// Result is an import.
type Result struct {
	Prereqs, Catalog, Record []doc
	// Packages are the Packages whose files Bundt keeps, by name and version.
	Packages map[string]map[string]string
	Ledger   []Entry
}

// Left are the documents that are not converted.
func (r *Result) Left() []Entry {
	return slices.DeleteFunc(slices.Clone(r.Ledger), func(e Entry) bool { return e.Why == "" })
}

type importer struct {
	opt   Options
	repos *repos
	out   *Result
	// packages are the Packages so far, by name and version.
	packages map[string]*pkg
	names    map[string]bool
	seen     map[string]bool
	used     map[string]map[string]bool // the namespaces of each environment
}

// stack is what becomes one StackTemplate: an app of apps, an ApplicationSet or
// a lone Application.
type stack struct {
	name  string
	parts []part
}

// Import reads the Applications of a repository.
func Import(opt Options) (*Result, error) {
	work, err := os.MkdirTemp("", "gtfo-argo-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	im := &importer{
		opt: opt, repos: &repos{by: map[string]*Repo{}, work: work}, out: &Result{Packages: map[string]map[string]string{}},
		packages: map[string]*pkg{}, names: map[string]bool{}, seen: map[string]bool{}, used: map[string]map[string]bool{},
	}
	if err := im.repos.add(opt.URL, opt.Repo); err != nil {
		return nil, err
	}
	for _, address := range slices.Sorted(maps.Keys(opt.Checkouts)) {
		if err := im.repos.add(address, opt.Checkouts[address]); err != nil {
			return nil, err
		}
	}
	_, _, tree, err := im.repos.at(opt.URL, opt.Revision)
	if err != nil {
		return nil, err
	}
	found, err := scan(tree, opt.Path)
	if err != nil {
		return nil, err
	}
	if len(found.apps)+len(found.sets) == 0 {
		return nil, fmt.Errorf("no Application or ApplicationSet of Argo CD is in %s of %s", cmp.Or(opt.Path, "."), opt.URL)
	}
	im.read(found)
	im.out.Ledger = append(im.out.Ledger, found.twice...)
	if err := im.prereqs(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(im.out.Ledger, func(a, b Entry) int { return cmp.Compare(a.Object, b.Object) })
	return im.out, nil
}

// read turns what a repository declares into stacks. An app of apps is read
// first, so an Application it makes is no lone one.
func (im *importer) read(found declared) {
	file := func(d doc) string { return found.file[called(str(d["kind"]), namespaceOf(d), nameOf(d))] }
	type read struct {
		app      app
		parts    []part
		children []doc
		notes    notes
		err      error
	}
	var all []read
	made := map[string]bool{}
	for _, d := range found.apps {
		r := read{app: appOf(d, file(d))}
		r.parts, r.children, r.err = im.parts(r.app, &r.notes)
		for _, c := range r.children {
			made[called(str(c["kind"]), cmp.Or(namespaceOf(c), r.app.namespace), nameOf(c))] = true
		}
		all = append(all, r)
	}
	// One that another gives comes last: by then it is a component there.
	slices.SortStableFunc(all, func(a, b read) int {
		last := func(r read) int { return map[bool]int{true: 1}[made[r.app.id()]] }
		return cmp.Compare(last(a), last(b))
	})
	for _, r := range all {
		if im.seen[r.app.id()] {
			continue
		}
		im.seen[r.app.id()] = true
		im.settings(r.app, &r.notes)
		switch {
		case r.err != nil:
			im.left(r.app, r.notes, r.err)
		case len(r.children) > 0:
			if n := len(r.parts); n > 0 {
				r.notes.warn("%d sources beside its Applications are not carried", n)
			}
			im.children(r.app, r.children, r.notes, 0)
		default:
			im.place(stack{name: r.app.name, parts: r.parts}, map[string]notes{r.app.id(): r.notes})
		}
	}
	for _, d := range found.sets {
		if !made[called("ApplicationSet", namespaceOf(d), nameOf(d))] {
			im.set(d, "", file(d))
		}
	}
	for _, d := range found.others {
		im.other(d, "", file(d))
	}
}

func appOf(d doc, file string) app {
	return app{name: nameOf(d), namespace: namespaceOf(d), file: file, spec: asDoc(d["spec"]), annotations: asDoc(dig(d, "metadata", "annotations"))}
}

func (im *importer) left(a app, n notes, why error) {
	im.out.Ledger = append(im.out.Ledger, Entry{Object: a.id(), File: a.file, From: a.parent, Why: why.Error(), Notes: n.warnings})
}

// deepest is how many apps of apps may stand in one another.
const deepest = 5

// children are the Applications of an app of apps: one StackTemplate.
func (im *importer) children(parent app, docs []doc, n notes, depth int) {
	im.out.Ledger = append(im.out.Ledger, Entry{Object: parent.id(), File: parent.file, From: parent.parent, Notes: append(n.warnings, "an app of apps: its Applications are the components of "+parent.name)})
	s := stack{name: parent.name}
	said := map[string]notes{}
	for _, d := range docs {
		switch kindOf(d) {
		case "ApplicationSet":
			im.set(d, parent.id(), parent.file)
			continue
		case "Application":
		default:
			im.other(d, parent.id(), parent.file)
			continue
		}
		a := appOf(d, "")
		a.parent, a.namespace = parent.id(), cmp.Or(a.namespace, parent.namespace)
		if im.seen[a.id()] {
			continue
		}
		im.seen[a.id()] = true
		var its notes
		im.settings(a, &its)
		parts, below, err := im.parts(a, &its)
		switch {
		case err == nil && len(below) > 0 && depth == deepest:
			err = fmt.Errorf("more than %d apps of apps stand in one another", deepest)
			fallthrough
		case err != nil:
			im.left(a, its, err)
		case len(below) > 0:
			im.children(a, below, its, depth+1)
		default:
			s.parts, said[a.id()] = append(s.parts, parts...), its
		}
	}
	im.place(s, said)
}

// set is an ApplicationSet: a StackTemplate, and a StackInstance for each
// environment it makes one for.
func (im *importer) set(d doc, parent, file string) {
	e := Entry{Object: called("ApplicationSet", namespaceOf(d), nameOf(d)), File: file, From: parent}
	if im.seen[e.Object] {
		return
	}
	im.seen[e.Object] = true
	apps, err := im.generate(d)
	if err == nil && len(apps) == 0 {
		err = fmt.Errorf("its generators make no Application")
	}
	if err != nil {
		e.Why = err.Error()
		im.out.Ledger = append(im.out.Ledger, e)
		return
	}
	if strategy := asDoc(dig(d, "spec", "strategy")); strategy != nil {
		e.Notes = append(e.Notes, "its rollout in steps (spec.strategy) is not carried: a promotion in Bundt moves one Environment after another")
	}
	im.out.Ledger = append(im.out.Ledger, e)
	s := stack{name: nameOf(d)}
	said := map[string]notes{}
	for _, a := range apps {
		a.parent = e.Object
		im.seen[a.id()] = true
		var n notes
		im.settings(a, &n)
		parts, children, err := im.parts(a, &n)
		if err != nil {
			im.left(a, n, err)
			continue
		}
		if len(children) > 0 {
			im.children(a, children, n, 1)
			continue
		}
		s.parts, said[a.id()] = append(s.parts, parts...), n
	}
	im.place(s, said)
}

func (im *importer) other(d doc, parent, file string) {
	e := Entry{Object: called(str(d["kind"]), namespaceOf(d), nameOf(d)), File: file, From: parent}
	if im.seen[e.Object] {
		return
	}
	im.seen[e.Object] = true
	switch {
	case str(d["why"]) != "":
		e.Why = str(d["why"])
	case str(d["kind"]) == "AppProject":
		e.Why = "Bundt says who may do what with Teams, roles and Policies: write those this project stands for"
	default:
		e.Why = "gtfo doesn't read this kind"
	}
	im.out.Ledger = append(im.out.Ledger, e)
}

// settings says which settings of an Application have no counterpart.
func (im *importer) settings(a app, n *notes) {
	if len(asList(a.spec["ignoreDifferences"])) > 0 {
		n.warn("its ignoreDifferences are not carried: name each field that something else sets in fieldOwners")
	}
	if w := a.annotations[waveAnnotation]; w != nil {
		n.warn("its sync wave %v is not carried: say what waits for what with dependsOn, or read a value of the other component", w)
	}
	for _, o := range asList(dig(a.spec, "syncPolicy", "syncOptions")) {
		name, value, _ := strings.Cut(str(o), "=")
		if value == "true" && !slices.Contains([]string{"CreateNamespace", "ServerSideApply", "PruneLast", "ApplyOutOfSyncOnly", "Validate"}, name) {
			n.warn("its sync option %s is not carried", o)
		}
	}
	if m := asDoc(dig(a.spec, "syncPolicy", "managedNamespaceMetadata")); m != nil {
		n.warn("the labels and annotations it gives its namespace are not carried")
	}
}
