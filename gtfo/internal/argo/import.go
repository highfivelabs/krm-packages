// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path"
	"reflect"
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
	before   map[string][]given         // what is read so far, by kind and name
	places   map[string]string          // the destination of each Environment that has its name from one
	used     map[string]map[string]bool // the namespaces of each environment
	tree     string                     // the files of the commit that is imported
	// builds are the files of it that the kustomization of an app of apps builds
	// on, each with those apps: what it declares is there only as they give it.
	builds map[string][]string
	// gives are the apps of apps that give an Application or ApplicationSet,
	// whether or not it is read there.
	gives map[string][]string
	// makes has the ApplicationSet that makes an Application. A file with one of its
	// name is another Application, and is read first.
	makes map[string]string
	// known has what a first reading of the same commit found: every app of apps,
	// whichever gives it, and what each of them gives and builds on.
	known *importer
}

// stack is what becomes one StackTemplate: an app of apps, an ApplicationSet or
// a lone Application.
type stack struct {
	name  string
	parts []part
}

func newImporter(opt Options, from *repos) *importer {
	return &importer{
		opt: opt, repos: from, out: &Result{Packages: map[string]map[string]string{}},
		packages: map[string]*pkg{}, names: map[string]bool{}, seen: map[string]bool{}, before: map[string][]given{}, places: map[string]string{}, used: map[string]map[string]bool{}, builds: map[string][]string{}, gives: map[string][]string{}, makes: map[string]string{},
	}
}

// Import reads the Applications of a repository.
func Import(opt Options) (*Result, error) {
	work, err := os.MkdirTemp("", "gtfo-argo-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	im := newImporter(opt, &repos{by: map[string]*Repo{}, work: work})
	if err := im.repos.add(opt.URL, opt.Repo); err != nil {
		return nil, err
	}
	for _, address := range slices.Sorted(maps.Keys(opt.Checkouts)) {
		if err := im.repos.add(address, opt.Checkouts[address]); err != nil {
			return nil, err
		}
	}
	repo, commit, tree, err := im.repos.at(opt.URL, opt.Revision)
	if err != nil {
		return nil, err
	}
	found, err := scan(tree, opt.Path)
	if err != nil {
		return nil, err
	}
	if len(found.apps)+len(found.sets) == 0 {
		return nil, fmt.Errorf("no Application or ApplicationSet of Argo CD is in %s of %s", cmp.Or(opt.Path, "."), bare(opt.URL))
	}
	first := newImporter(opt, im.repos)
	first.known, first.tree = first, tree
	first.read(found)
	im.known, im.tree = first, tree
	im.read(found)
	under := cmp.Or(strings.Trim(path.Clean("/"+opt.Path), "/"), ".")
	for _, m := range repo.modules[commit] {
		if isUnder(m, under) {
			im.out.Ledger = append(im.out.Ledger, Entry{Object: "Submodule/" + m, File: m, Notes: []string{"its files are in another repository, which gtfo doesn't fetch: what it declares of Argo CD is not read"}})
		}
	}
	for _, e := range found.twice {
		if len(im.known.builds[e.File]) == 0 {
			im.out.Ledger = append(im.out.Ledger, e)
		}
	}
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
		homeless bool // its file names no namespace
		parts    []part
		children []doc
		notes    notes
		err      error
	}
	var all []read
	for _, d := range found.apps {
		r := read{app: appOf(d, file(d), argoNamespace), homeless: namespaceOf(d) == ""}
		r.parts, r.children, r.err = im.parts(r.app, &r.notes)
		for _, c := range r.children {
			im.give(called(kindOf(c), cmp.Or(namespaceOf(c), im.lands(r.app)), nameOf(c)), r.app.id())
		}
		all = append(all, r)
	}
	place := func(r read) {
		if already, same := im.already("Application", r.app.name, r.app.id(), r.app.spec, r.homeless); already {
			if !same {
				im.left(r.app, r.notes, errTwice)
			}
			return
		}
		if by := im.givenBy("Application", r.app.name); by != "" && r.homeless {
			im.left(r.app, r.notes, errOther(by))
			return
		}
		im.see(r.app, r.homeless)
		im.settings(r.app, &r.notes)
		switch {
		case r.err != nil:
			im.left(r.app, r.notes, r.err)
		case len(r.children) > 0:
			if n := len(r.parts); n > 0 {
				r.notes.warn("%d sources beside its Applications are not carried", n)
			}
			im.children(r.app, r.children, r.notes, []string{r.app.id()})
		default:
			im.place(stack{name: r.app.name, parts: r.parts}, map[string]notes{r.app.id(): r.notes})
		}
	}
	placeSet := func(d doc) {
		id := called("ApplicationSet", cmp.Or(namespaceOf(d), argoNamespace), nameOf(d))
		if already, _ := im.already("ApplicationSet", nameOf(d), id, asDoc(d["spec"]), namespaceOf(d) == ""); !already && namespaceOf(d) == "" {
			if by := im.givenBy("ApplicationSet", nameOf(d)); by != "" {
				im.out.Ledger = append(im.out.Ledger, Entry{Object: id, File: file(d), Why: errOther(by).Error()})
				return
			}
		}
		im.set(d, app{namespace: argoNamespace}, file(d))
	}
	// One that another gives comes last: by then it is a component there.
	var later []declaration
	for _, r := range all {
		later = im.now(later, declaration{r.app.id(), r.app.file, r.homeless, func() { place(r) }})
	}
	for _, d := range found.sets {
		later = im.now(later, declaration{called("ApplicationSet", cmp.Or(namespaceOf(d), argoNamespace), nameOf(d)), file(d), namespaceOf(d) == "", func() { placeSet(d) }})
	}
	im.rest(later)
	for _, d := range found.others {
		im.other(d, "", file(d))
	}
}

// argoNamespace is where Argo CD runs unless somebody chose otherwise.
const argoNamespace = "argocd"

// given is an Application or ApplicationSet that is read. One is homeless whose
// file names no namespace: which it has depends on who applies it. by is the app
// of apps that gives it.
type given struct {
	id, by   string
	spec     doc
	homeless bool
}

// see notes that an Application is read.
func (im *importer) see(a app, homeless bool) {
	im.seen[a.id()] = true
	im.before["Application/"+a.name] = append(im.before["Application/"+a.name], given{a.id(), a.parent, a.spec, homeless})
}

// givenBy is the app of apps that gives one of this name, if any does.
func (im *importer) givenBy(kind, name string) string {
	for _, g := range im.before[kind+"/"+name] {
		if g.by != "" {
			return g.by
		}
	}
	return ""
}

// declaration is an Application or ApplicationSet in a file.
type declaration struct {
	id, file string
	homeless bool // it names no namespace
	read     func()
}

// give notes that an app of apps gives an Application or ApplicationSet. One may
// manage itself.
func (im *importer) give(id, by string) {
	if id != by && !slices.Contains(im.gives[id], by) {
		im.gives[id] = append(im.gives[id], by)
	}
}

// builders are the other apps of apps whose kustomization builds on a file: what
// it declares is read only as they give it.
func (im *importer) builders(d declaration) []string {
	return slices.DeleteFunc(slices.Clone(im.known.builds[d.file]), func(by string) bool { return by == d.id || !im.known.seen[by] })
}

// givers are all that give what a file declares. Where the file names no
// namespace, they may give it in any.
func (im *importer) givers(d declaration) []string {
	out := append(im.builders(d), im.known.gives[d.id]...)
	if d.homeless {
		kind, _, _ := strings.Cut(d.id, "/")
		name := d.id[strings.LastIndex(d.id, "/"):]
		for _, id := range slices.Sorted(maps.Keys(im.known.gives)) {
			if strings.HasPrefix(id, kind+"/") && strings.HasSuffix(id, name) {
				out = append(out, im.known.gives[id]...)
			}
		}
	}
	return slices.DeleteFunc(out, func(by string) bool { return by == d.id })
}

// now reads a declaration that nothing gives, and adds any other to later.
func (im *importer) now(later []declaration, d declaration) []declaration {
	if len(im.givers(d)) > 0 {
		return append(later, d)
	}
	d.read()
	return later
}

// rest reads what others give, or says that they do. Two may give each other, as
// where Argo CD manages itself: then nothing outside gives either, and one is
// read from its file. So every declaration is read, or another that gives it is.
func (im *importer) rest(later []declaration) {
	by := maps.Clone(im.known.gives)
	for id, set := range im.known.makes {
		by[id] = append(slices.Clone(by[id]), set)
	}
	for _, d := range later {
		by[d.id] = im.givers(d)
	}
	above := func(id string) map[string]bool {
		all := map[string]bool{}
		for next := slices.Clone(by[id]); len(next) > 0; next = next[1:] {
			if !all[next[0]] {
				all[next[0]] = true
				next = append(next, by[next[0]]...)
			}
		}
		return all
	}
	// first is one that only those give which it gives itself, or else any.
	first := func(unread []declaration) declaration {
		for _, d := range unread {
			if !slices.ContainsFunc(slices.Collect(maps.Keys(above(d.id))), func(id string) bool { return !above(id)[d.id] }) {
				return d
			}
		}
		return unread[0]
	}
	done := map[string]bool{} // by name and file, since two files may have one name
	for {
		// What one that is read gives is read before any other, and gives in its turn.
		for _, d := range later {
			if !done[d.id+" "+d.file] && !im.seen[d.id] && len(im.builders(d)) == 0 && slices.ContainsFunc(by[d.id], func(id string) bool { return im.seen[id] }) {
				done[d.id+" "+d.file] = true
				d.read()
			}
		}
		unread := slices.DeleteFunc(slices.Clone(later), func(d declaration) bool {
			return done[d.id+" "+d.file] || im.seen[d.id] || slices.ContainsFunc(by[d.id], func(id string) bool { return im.seen[id] })
		})
		if len(unread) == 0 {
			break
		}
		d := first(unread)
		done[d.id+" "+d.file] = true
		d.read()
	}
	for _, d := range later {
		switch {
		case done[d.id+" "+d.file]:
		case len(im.builders(d)) == 0:
			d.read()
		case !im.seen[d.id]:
			im.out.Ledger = append(im.out.Ledger, Entry{Object: d.id, File: d.file, Notes: []string{"the kustomization of an app of apps builds on this file: only what that gives is read"}})
		}
	}
}

// already reports whether an Application or ApplicationSet is read, and whether
// that one is the same document: by its namespace and name, or by its name and
// all it says where the file of one of the two names no namespace.
func (im *importer) already(kind, name, id string, spec doc, homeless bool) (already, same bool) {
	for _, g := range im.before[kind+"/"+name] {
		equal := reflect.DeepEqual(g.spec, spec)
		if g.id == id || equal && (g.homeless || homeless) {
			return true, equal
		}
	}
	return false, false
}

// lands is the namespace that an app of apps applies an Application to that
// names none.
func (im *importer) lands(parent app) string {
	return cmp.Or(str(dig(parent.spec, "destination", "namespace")), parent.namespace, argoNamespace)
}

func appOf(d doc, file, namespace string) app {
	return app{name: nameOf(d), namespace: cmp.Or(namespaceOf(d), namespace), file: file, spec: asDoc(d["spec"]), annotations: asDoc(dig(d, "metadata", "annotations"))}
}

// within is the cluster that the Applications of an app of apps call their own.
func within(parent app) doc {
	if to := asDoc(parent.spec["destination"]); to != nil && !isOwn(to) {
		return to
	}
	return parent.within
}

func (im *importer) left(a app, n notes, why error) {
	im.out.Ledger = append(im.out.Ledger, Entry{Object: a.id(), File: a.file, From: a.parent, Why: scrubbed(why.Error()), Notes: n.warnings})
}

// errTwice is why an Application is not converted that has another's name.
var errTwice = fmt.Errorf("another Application of its name and namespace is read already: import each from a folder of its own with --path")

// errOther is why one is not converted whose file names no namespace, where an app
// of apps gives one of its name that says something else.
func errOther(by string) error {
	return fmt.Errorf("%s gives one of its name with other settings, which is read: if this is another, name its namespace, or import its folder with --path", by)
}

// deepest is how many apps of apps may stand in one another.
const deepest = 5

// children are the Applications of an app of apps: one StackTemplate.
// above are the apps of apps it is in, itself the last.
func (im *importer) children(parent app, docs []doc, n notes, above []string) {
	im.out.Ledger = append(im.out.Ledger, Entry{Object: parent.id(), File: parent.file, From: parent.parent, Notes: append(n.warnings, "an app of apps: its Applications are the components of "+parent.name)})
	s := stack{name: parent.name}
	said := map[string]notes{}
	for _, d := range docs {
		im.give(called(kindOf(d), cmp.Or(namespaceOf(d), im.lands(parent)), nameOf(d)), parent.id())
	}
	for _, d := range docs {
		switch kindOf(d) {
		case "ApplicationSet":
			if id := called("ApplicationSet", cmp.Or(namespaceOf(d), im.lands(parent)), nameOf(d)); !slices.Contains(above, id) { // it may make this one
				im.set(d, parent, parent.file)
			}
			continue
		case "Application":
		default:
			im.other(d, parent.id(), parent.file)
			continue
		}
		a := appOf(d, "", im.lands(parent))
		a.parent, a.within = parent.id(), within(parent)
		if slices.Contains(above, a.id()) {
			continue // it manages itself
		}
		if already, _ := im.already("Application", a.name, a.id(), a.spec, namespaceOf(d) == ""); already {
			im.left(a, notes{}, errTwice)
			continue
		}
		im.see(a, namespaceOf(d) == "")
		var its notes
		im.settings(a, &its)
		parts, below, err := im.parts(a, &its)
		switch {
		case err == nil && len(below) > 0 && apps(above) == deepest:
			err = fmt.Errorf("more than %d apps of apps stand in one another", deepest)
			fallthrough
		case err != nil:
			im.left(a, its, err)
		case len(below) > 0:
			im.children(a, below, its, append(slices.Clone(above), a.id()))
		default:
			s.parts, said[a.id()] = append(s.parts, parts...), its
		}
	}
	im.place(s, said)
}

// apps is how many of the names are of Applications.
func apps(names []string) (n int) {
	for _, one := range names {
		if strings.HasPrefix(one, "Application/") {
			n++
		}
	}
	return n
}

// set is an ApplicationSet: a StackTemplate, and a StackInstance for each
// environment it makes one for.
func (im *importer) set(d doc, parent app, file string) {
	from := ""
	if parent.name != "" {
		from = parent.id()
	}
	in := cmp.Or(namespaceOf(d), im.lands(parent))
	e := Entry{Object: called("ApplicationSet", in, nameOf(d)), File: file, From: from}
	if already, same := im.already("ApplicationSet", nameOf(d), e.Object, asDoc(d["spec"]), namespaceOf(d) == ""); already {
		// Two apps of apps that give one of a name would each undo the other's.
		if from != "" || !same {
			e.Why = errTwice.Error()
			im.out.Ledger = append(im.out.Ledger, e)
		}
		return
	}
	im.seen[e.Object] = true
	im.before["ApplicationSet/"+nameOf(d)] = append(im.before["ApplicationSet/"+nameOf(d)], given{e.Object, from, asDoc(d["spec"]), namespaceOf(d) == ""})
	apps, err := im.generate(d)
	if err == nil && len(apps) == 0 {
		err = fmt.Errorf("its generators make no Application")
	}
	if err != nil {
		e.Why = scrubbed(err.Error())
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
		a.parent, a.namespace, a.within = e.Object, in, within(parent)
		im.makes[a.id()] = e.Object
		if im.seen[a.id()] {
			im.left(a, notes{}, errTwice)
			continue
		}
		im.see(a, false)
		var n notes
		im.settings(a, &n)
		parts, children, err := im.parts(a, &n)
		if err != nil {
			im.left(a, n, err)
			continue
		}
		if len(children) > 0 {
			im.children(a, children, n, []string{e.Object, a.id()})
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
