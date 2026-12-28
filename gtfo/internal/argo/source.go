// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"archive/tar"
	"bytes"
	"cmp"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/gobwas/glob"
	"sigs.k8s.io/yaml"
)

// pkg is a Package: what one source of an Application holds.
type pkg struct {
	name, version, engine string
	source                doc
	// files are what Bundt keeps itself, by name, where no Git folder or chart
	// gives the same.
	files map[string]string
	// objects are what it renders, for the providers and the kinds they need.
	objects []doc
	// tree is the digest of a chart's files, to tell two charts of one name and
	// version apart.
	tree string
}

// part is one component: a source of an Application with its settings.
type part struct {
	name   string
	app    app
	pkg    *pkg
	inputs doc
	hidden []string
	// large are the parameters with a number of seven digits or more.
	large     []large
	release   string
	namespace string
	// key is what the source is, whatever its revision.
	key string
}

// notes are what of an Application is not carried, or changes.
type notes struct {
	warnings []string
}

func (n *notes) warn(format string, args ...any) {
	n.warnings = append(n.warnings, scrubbed(fmt.Sprintf(format, args...)))
}

// sourcesOf are an Application's sources, and those that only lend a value
// file, by the name they are known by.
func sourcesOf(spec doc) (use []doc, refs map[string]doc) {
	refs = map[string]doc{}
	all := asList(spec["sources"])
	if len(all) == 0 && spec["source"] != nil {
		all = []any{spec["source"]}
	}
	for _, one := range all {
		s := asDoc(one)
		if ref := str(s["ref"]); ref != "" {
			refs["$"+ref] = s
			if s["path"] == nil && s["chart"] == nil {
				continue
			}
		}
		use = append(use, s)
	}
	return use, refs
}

// parts are the components of an Application, and the Applications one of its
// sources gives.
func (im *importer) parts(a app, n *notes) (out []part, children []doc, err error) {
	// Its name becomes part of a file's, and of a command.
	for _, name := range []string{a.name, a.namespace} {
		if len(name) > 253 || !dnsName.MatchString(name) {
			return nil, nil, fmt.Errorf("its name or namespace %q is none that Kubernetes takes", name)
		}
	}
	use, refs := sourcesOf(a.spec)
	if len(use) == 0 {
		return nil, nil, fmt.Errorf("it has no source")
	}
	for i, s := range use {
		p := part{name: a.name, app: a, namespace: cmp.Or(str(dig(a.spec, "destination", "namespace")), "default"), release: a.name}
		if len(use) > 1 {
			p.name = fmt.Sprintf("%s-%d", a.name, i+1)
		}
		found, err := im.source(&p, s, refs, n)
		if err != nil {
			return nil, nil, err
		}
		children = append(children, found...)
		if p.pkg != nil {
			out = append(out, p)
		}
	}
	return out, children, nil
}

func (im *importer) source(p *part, s doc, refs map[string]doc, n *notes) (children []doc, err error) {
	if s["plugin"] != nil {
		return nil, errPlugin
	}
	if chart := str(s["chart"]); chart != "" {
		return nil, im.published(p, s, refs, chart, n)
	}
	where := str(s["path"])
	repo, commit, tree, err := im.repos.at(str(s["repoURL"]), str(s["targetRevision"]))
	if err != nil {
		return nil, err
	}
	dir, err := inside(tree, where)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("its path %s is no folder", where)
	}
	clean := cmp.Or(strings.Trim(path.Clean("/"+where), "/"), ".")
	p.key = normalURL(repo.URL) + "//" + clean
	if m, err := submodule(tree, dir, repo.modules[commit]); err != nil {
		return nil, err
	} else if m != "" {
		return nil, fmt.Errorf("its folder has the Git submodule %s, whose files neither gtfo nor Bundt fetches: commit them in its place", m)
	}
	git := doc{"git": repo.URL, "commit": commit, "path": clean}
	if s, err = overridden(s, dir, p.app, n); err != nil {
		return nil, err
	}
	if s["plugin"] != nil {
		return nil, errPlugin
	}
	kind, err := kindOfSource(s, dir)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "helm":
		return im.chart(p, s, refs, dir, tree, git, n)
	case "kustomize":
		return im.kustomize(p, s, dir, tree, clean, git, n)
	}
	return im.folder(p, s, dir, git, n)
}

// isUnder reports whether a path is a folder's or below it.
func isUnder(p, folder string) bool {
	return folder == "." || p == folder || strings.HasPrefix(p, folder+"/")
}

// submodule is the first Git submodule in a folder, or in one that a link in it
// leads to.
func submodule(tree, dir string, modules []string) (string, error) {
	if len(modules) == 0 {
		return "", nil
	}
	real, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return "", err
	}
	found := ""
	err = folders(dir, func(_, at string) error {
		rel, err := filepath.Rel(real, at)
		if err != nil {
			return err
		}
		for _, m := range modules {
			if found == "" && isUnder(m, filepath.ToSlash(rel)) {
				found = m
			}
		}
		return nil
	})
	return found, err
}

// folders calls do for a folder and each below it, through links as Helm goes,
// with the name it is reached by and where it is. One reached twice by the same
// name is taken once.
func folders(dir string, do func(name, at string) error) error {
	seen := map[[2]string]bool{}
	var walk func(p string) error
	walk = func(p string) error {
		at, err := filepath.EvalSymlinks(p)
		if err != nil {
			return err
		}
		if k := [2]string{filepath.Base(p), at}; seen[k] {
			return nil
		} else {
			seen[k] = true
		}
		if err := do(filepath.Base(p), at); err != nil {
			return err
		}
		entries, err := os.ReadDir(at)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if below := filepath.Join(at, e.Name()); isDir(below) {
				if err := walk(below); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return walk(dir)
}

var errPlugin = fmt.Errorf("its source is made by a plugin of Argo CD, which gtfo doesn't run")

// overridden is a source with what the files .argocd-source.yaml of its folder
// change, in which Argo CD's Image Updater keeps the images that run.
func overridden(s doc, dir string, a app, n *notes) (doc, error) {
	out := copied(s).(doc)
	// Its own is named after its namespace too where that isn't Argo CD's.
	own, long := ".argocd-source-"+a.name+".yaml", ".argocd-source-"+a.namespace+"_"+a.name+".yaml"
	if exists(dir, long) {
		if exists(dir, own) {
			n.warn("%s is read, and %s is not: they are for two Applications of one name", long, own)
		}
		own = long
	} else if a.namespace != argoNamespace && exists(dir, own) {
		n.warn("%s is read: Argo CD reads it for this Application only if Argo CD itself runs in the namespace %s", own, a.namespace)
	}
	for _, file := range []string{".argocd-source.yaml", own} {
		if !exists(dir, file) {
			continue
		}
		text, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			return nil, err
		}
		more, err := decodeMap(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		overlay(out, more)
	}
	for _, k := range []string{"repoURL", "path", "targetRevision", "chart", "ref"} {
		delete(out, k)
		if s[k] != nil {
			out[k] = s[k]
		}
	}
	return out, nil
}

// kindOfSource is the tool Argo CD would run: the one the source sets something
// for, or else the one its files are of.
func kindOfSource(s doc, dir string) (string, error) {
	var set []string
	for _, k := range []string{"directory", "helm", "kustomize"} {
		if slices.ContainsFunc(slices.Collect(maps.Values(asDoc(s[k]))), func(v any) bool { return v != nil && v != false && v != "" }) {
			set = append(set, k)
		}
	}
	switch {
	case len(set) > 1:
		return "", fmt.Errorf("its source has settings for %s: Argo CD takes one of them", strings.Join(set, " and "))
	case len(set) == 1:
		return set[0], nil
	case slices.ContainsFunc(kustomizations, func(f string) bool { return exists(dir, f) }):
		return "kustomize", nil // before a chart, as Argo CD does
	case exists(dir, "Chart.yaml"):
		return "helm", nil
	}
	return "directory", nil
}

func exists(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && info.Mode().IsRegular()
}

// exact is one version, and no range of them.
var exact = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.+-]+)?$`)

// published is a chart in a registry. Bundt pulls one by its digest, which only
// the registry knows, so a person gives it.
func (im *importer) published(p *part, s doc, refs map[string]doc, chart string, n *notes) error {
	version := str(s["targetRevision"])
	if !exact.MatchString(version) {
		return fmt.Errorf("the chart %s has the version %q, which more than one may meet: name the one that runs", chart, version)
	}
	name := strings.TrimPrefix(strings.TrimSuffix(bare(str(s["repoURL"])), "/"), "oci://") + "/" + chart
	pinned := im.opt.Charts[name+"@"+version]
	oci, digest, ok := strings.Cut(pinned, "@")
	if !ok {
		return fmt.Errorf("the chart %s %s is in a registry, and Bundt takes it by its digest: give it with --chart %s@%s=REPOSITORY@sha256:DIGEST, copied into a registry that speaks OCI where %s doesn't", chart, version, name, version, bare(str(s["repoURL"])))
	}
	p.key = name
	p.pkg = &pkg{name: path.Base(chart), version: version, engine: "helm", source: doc{"oci": strings.TrimPrefix(oci, "oci://"), "digest": digest}}
	err := im.values(p, s, refs, "", "", n)
	for _, l := range p.large {
		n.warn("its parameter %s is a large number, which a chart may print as 1e+06 where Argo CD has its digits: see that the plan changes nothing", l.name)
	}
	return err
}

// dnsName is a name that Kubernetes and Helm take, and no flag of a command.
var dnsName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)

func (im *importer) chart(p *part, s doc, refs map[string]doc, dir, tree string, git doc, n *notes) ([]doc, error) {
	var meta struct {
		Name, Version string
		Dependencies  []struct{ Name, Alias string }
	}
	text, err := os.ReadFile(filepath.Join(dir, "Chart.yaml"))
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(text, &meta); err != nil {
		return nil, fmt.Errorf("Chart.yaml can't be read%s", lineOf(err))
	}
	if meta.Name == "" || meta.Version == "" {
		return nil, fmt.Errorf("its chart has no name or no version")
	}
	if err := im.values(p, s, refs, dir, tree, n); err != nil {
		return nil, err
	}
	if err := noSchemas(dir); err != nil {
		return nil, err
	}
	if text, err := os.ReadFile(filepath.Join(dir, "requirements.yaml")); err == nil && len(meta.Dependencies) == 0 {
		if err := yaml.Unmarshal(text, &meta); err != nil {
			return nil, fmt.Errorf("requirements.yaml can't be read%s", lineOf(err))
		}
	}
	for _, d := range meta.Dependencies {
		if found, _ := filepath.Glob(filepath.Join(dir, "charts", d.Name+"*")); len(found) == 0 {
			return nil, fmt.Errorf("its chart needs the chart %s, which is not in its folder charts/: run helm dependency update and commit it, since Bundt renders what the commit holds", d.Name)
		}
	}
	objects, err := template_(p.release, dir, p.namespace, p.inputs)
	if err := p.exact(dir, n); err != nil {
		return nil, err
	}
	if err == nil && len(p.large) > 0 {
		objects, err = template_(p.release, dir, p.namespace, p.inputs)
	}
	if err != nil {
		// A value left out may be one the chart requires; Bundt renders with a
		// stand-in for it.
		if len(p.hidden) == 0 {
			return nil, err
		}
		n.warn("the chart could not be rendered here, since a value is left out (%s): %s", strings.Join(p.hidden, ", "), err)
	}
	children, own := parted(objects)
	if len(children) > 0 {
		if len(p.hidden) > 0 {
			return nil, fmt.Errorf("its chart gives Applications, and may give them what is left out of its values (%s). Give that by Secrets", strings.Join(p.hidden, ", "))
		}
		if len(own) > 0 {
			n.warn("the chart gives %d objects beside its Applications, which are not carried: %s", len(own), strings.Join(namesOf(own), ", "))
		}
		return children, nil
	}
	n.waves(own)
	for _, o := range own {
		if hookOf(o) == skipped {
			n.warn("%s/%s is one that Argo CD never applies (its hook is Skip), and Bundt applies it as any other object of the chart: turn it off in the values", str(o["kind"]), nameOf(o))
		} else if h := hookOf(o); h != "" {
			n.warn("%s/%s is a hook of Argo CD (%s), and Bundt applies it as any other object of the chart: turn it off in the values if it must not run again", str(o["kind"]), nameOf(o), h)
		}
	}
	digest, err := digestOf(dir)
	if err != nil {
		return nil, err
	}
	p.pkg = &pkg{name: meta.Name, version: meta.Version, engine: "helm", source: git, objects: own, tree: digest}
	return nil, nil
}

// large is a parameter with a number of seven digits or more. A chart that prints
// one of its values prints it as 1e+06, and one that Argo CD sets by its digits.
type large struct{ name, digits string }

func isLarge(v any) bool {
	switch v := v.(type) {
	case int64:
		return v <= -1000000 || v >= 1000000
	case []any:
		return slices.ContainsFunc(v, isLarge)
	}
	return false
}

// exact has each large number of the parameters in the form, a number or a text,
// in which the chart gives what it gives Argo CD. A chart may need a value that is
// left out, so each of those has a stand-in here.
func (p *part) exact(dir string, n *notes) error {
	render := func(inputs doc, more ...string) ([]doc, error) {
		full := copied(inputs).(doc)
		for _, h := range p.hidden {
			keys, err := keysOf(h)
			if err != nil {
				return nil, err
			}
			full = asDoc(stood(full, keys))
		}
		return template_(p.release, dir, p.namespace, full, more...)
	}
	for _, l := range p.large {
		keys, err := keysOf(l.name)
		if err != nil || !reflect.DeepEqual(lookup(p.inputs, keys), typed(l.digits)) {
			continue // it is left out, or another stands in its place
		}
		refused := fmt.Errorf("its chart may give another object for the parameter %s as a value than Argo CD gets: give the number as a text, or have the chart read it with int64", l.name)
		// Two readings of one input differ in what the chart makes up, such as a
		// password or the time. What is compared to them is read between the two.
		asSet := func() ([]doc, error) { return render(p.inputs, "--set="+l.name+"="+l.digits) }
		one, err := asSet()
		if err != nil {
			return fmt.Errorf("%w (%w)", refused, err)
		}
		got, bad := render(p.inputs)
		other, err := asSet()
		if err != nil {
			return err
		}
		long := inShort(lookup(p.inputs, keys))
		if bad == nil && alike(asAny(got), asAny(one), asAny(other), long) {
			continue
		}
		as := copied(p.inputs).(doc)
		if err := setAt(as, l.name, texted(typed(l.digits)), true); err != nil {
			return err
		}
		got, bad = render(as)
		last, err := asSet()
		if err != nil {
			return err
		}
		if bad != nil || !alike(asAny(got), asAny(other), asAny(last), long) {
			return refused
		}
		n.warn("its parameter %s is a text here: as a number the chart would print it as 1e+06", l.name)
		p.inputs = as
	}
	return nil
}

func asAny(objects []doc) any {
	out := make([]any, len(objects))
	for i, o := range objects {
		out[i] = o
	}
	return out
}

// stood has a stand-in at a place in the values, in each entry of a list. A chart
// may want a password to have 12 characters or more, or no more than 16.
func stood(v any, keys []any) any {
	if list, isList := v.([]any); isList {
		for i, x := range list {
			list[i] = stood(x, keys)
		}
		return list
	}
	if len(keys) == 0 {
		return "Stand1n0forAPass"
	}
	d, isMap := v.(map[string]any)
	if !isMap {
		if v != nil {
			return v
		}
		d = doc{}
	}
	key := fmt.Sprint(keys[0])
	d[key] = stood(d[key], keys[1:])
	return d
}

// inShort finds the numbers of a value as a chart prints them: 1.5e+06, also with
// something else in the place of the plus.
func inShort(v any) *regexp.Regexp {
	var all []string
	for _, x := range append(slices.Clone(asList(v)), v) {
		if n, isNumber := x.(int64); isNumber {
			short, power, _ := strings.Cut(strconv.FormatFloat(float64(n), 'e', -1, 64), "e+")
			all = append(all, regexp.QuoteMeta(short)+`[eE](?:%2[Bb]|[\W_])?`+power)
		}
	}
	return regexp.MustCompile(`[eE]\+\d\d|` + strings.Join(all, "|"))
}

// alike reports whether got is what one and other are, but for each text or number
// in which those two differ. Such a text may have no number in its short form.
func alike(got, one, other any, short *regexp.Regexp) bool {
	switch one := one.(type) {
	case map[string]any:
		got, other := asDoc(got), asDoc(other)
		if got == nil || other == nil || len(got) != len(one) || len(other) != len(one) {
			return false
		}
		for k := range one {
			if _, has := got[k]; !has || !alike(got[k], one[k], other[k], short) {
				return false
			}
		}
		return true
	case []any:
		got, other := asList(got), asList(other)
		if len(got) != len(one) || len(other) != len(one) {
			return false
		}
		for i := range one {
			if !alike(got[i], one[i], other[i], short) {
				return false
			}
		}
		return true
	case string:
		if text, isText := got.(string); isText && one != other {
			for _, packed := range inBase64.FindAllString(text, -1) {
				if plain, err := base64.RawStdEncoding.DecodeString(packed); err == nil && short.Match(plain) {
					return false
				}
			}
			return !short.MatchString(text)
		}
	case int64:
		if _, isNumber := got.(int64); isNumber && one != other {
			return true
		}
	}
	return reflect.DeepEqual(got, one)
}

// inBase64 is what may be a text in base64.
var inBase64 = regexp.MustCompile(`[A-Za-z0-9+/]{8,}`)

// texted has each number of a value as its digits.
func texted(v any) any {
	switch v := v.(type) {
	case int64:
		return fmt.Sprint(v)
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = texted(x)
		}
		return out
	}
	return v
}

// template_ renders a chart as Helm does, with no cluster to ask.
func template_(release, dir, namespace string, values doc, more ...string) ([]doc, error) {
	f, err := os.CreateTemp("", "gtfo-values-*.yaml")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	text, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(text); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	args := append([]string{"template", "--namespace=" + namespace, "--values=" + f.Name(), "--include-crds"}, more...)
	out, err := run("helm", append(args, "--", release, dir)...)
	if err != nil {
		return nil, err
	}
	return readDocs(out)
}

// run runs a command that may reach no network. Its error says where a template
// fails, and never what its output quotes.
func run(name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=none", "NO_PROXY=", "no_proxy=")
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		cmd.Env = append(cmd.Env, k+"=http://127.0.0.1:1", strings.ToLower(k)+"=http://127.0.0.1:1")
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, fmt.Errorf("%s is not installed", name)
	}
	if err != nil {
		return nil, fmt.Errorf("%s %s fails%s: run it to see why", name, args[0], strings.Join(whereFails.FindAllString(stderr.String(), 1), ""))
	}
	return out, nil
}

// whereFails is the place in a chart that Helm's error names.
var whereFails = regexp.MustCompile(` \(?[\w./-]+/templates/[\w./-]+:\d+(:\d+)?`)

// parted splits what a source gives: the Applications and ApplicationSets, and
// the rest but Argo CD's own.
func parted(objects []doc) (children, own []doc) {
	for _, o := range objects {
		switch kindOf(o) {
		case "Application", "ApplicationSet":
			children = append(children, o)
		case "AppProject":
			children = append(children, o)
		default:
			if str(o["kind"]) != "" {
				own = append(own, o)
			}
		}
	}
	if !slices.ContainsFunc(children, func(o doc) bool { return kindOf(o) != "AppProject" }) {
		return nil, own
	}
	return children, own
}

func namesOf(objects []doc) []string {
	var out []string
	for _, o := range objects {
		out = append(out, str(o["kind"])+"/"+nameOf(o))
	}
	return out
}

// values are a chart's inputs, laid over each other as Argo CD does: the value
// files in their order, values, valuesObject, then parameters. One that reads
// like a password is left out and marked, so the cluster keeps its own.
func (im *importer) values(p *part, s doc, refs map[string]doc, dir, tree string, n *notes) error {
	h := asDoc(s["helm"])
	p.release = cmp.Or(str(h["releaseName"]), p.release)
	if len(p.release) > 53 || !dnsName.MatchString(p.release) {
		return fmt.Errorf("its release name %q is none that Helm takes", p.release)
	}
	if other := str(h["namespace"]); other != "" && other != p.namespace {
		return fmt.Errorf("its chart is rendered for the namespace %s and deployed to %s, which Bundt doesn't do", other, p.namespace)
	}
	if len(asList(h["fileParameters"])) > 0 {
		return fmt.Errorf("its helm.fileParameters are not read")
	}
	for _, k := range []string{"skipCrds", "skipSchemaValidation", "skipTests", "kubeVersion", "apiVersions", "version"} {
		if h[k] != nil && h[k] != false {
			n.warn("helm.%s has no counterpart: Bundt renders the chart for the Cluster it goes to", k)
		}
	}
	values := doc{}
	for _, one := range asList(h["valueFiles"]) {
		name := str(one)
		base, root := dir, tree
		if first, rest, ok := strings.Cut(name, "/"); ok && strings.HasPrefix(name, "$") {
			ref := refs[first]
			if ref == nil {
				return fmt.Errorf("its value file %s names a source it doesn't have", name)
			}
			_, _, at, err := im.repos.at(str(ref["repoURL"]), str(ref["targetRevision"]))
			if err != nil {
				return err
			}
			base, root, name = at, at, "/"+rest
		}
		if root == "" || strings.Contains(name, "://") {
			return fmt.Errorf("its value file %s is not in a repository checked out here", name)
		}
		file, err := valueFile(root, base, name)
		if err != nil {
			if h["ignoreMissingValueFiles"] == true {
				continue
			}
			return err
		}
		text, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		more, err := decodeMap(text)
		if err != nil {
			return fmt.Errorf("its value file %s: %w", name, err)
		}
		overlay(values, more)
	}
	// Argo CD reads one of the two.
	if text := str(h["values"]); text != "" && h["valuesObject"] == nil {
		more, err := decodeMap([]byte(text))
		if err != nil {
			return fmt.Errorf("its helm.values: %w", err)
		}
		overlay(values, more)
	}
	overlay(values, asDoc(h["valuesObject"]))
	for _, one := range asList(h["valueFiles"]) {
		if strings.Contains(str(one), "$ARGOCD_") || strings.Contains(str(one), "${") {
			return errVariable
		}
	}
	for _, one := range asList(h["parameters"]) {
		name, value := str(dig(one, "name")), dig(one, "value")
		p.large = slices.DeleteFunc(p.large, func(l large) bool { return l.name == name })
		if text, isText := value.(string); isText {
			if strings.Contains(strings.ReplaceAll(text, "$$", ""), "$") {
				return errVariable
			}
			text = strings.ReplaceAll(text, "$$", "$")
			if value = text; dig(one, "forceString") != true && isLarge(typed(text)) {
				p.large = append(p.large, large{name, text})
			}
		}
		if err := setAt(values, name, value, dig(one, "forceString") == true); err != nil {
			return err
		}
	}
	hidden, err := hide(values)
	if err != nil {
		return err
	}
	if len(hidden) > 0 {
		n.warn("what may be a password in its values is left out, and the Cluster keeps its own: %s", strings.Join(hidden, ", "))
	}
	p.inputs, p.hidden = values, hidden
	return nil
}

var errVariable = fmt.Errorf("its Helm settings use a variable of Argo CD's build, such as $ARGOCD_APP_REVISION, which gtfo doesn't fill in: write its value")

// noSchemas refuses a packed chart whose schema of values refers to another
// file: Helm 3 may fetch it. One that isn't packed has no schema by now.
func noSchemas(dir string) error {
	return folders(dir, func(name, at string) error {
		if name != "charts" {
			return nil
		}
		files, err := os.ReadDir(at)
		if err != nil {
			return err
		}
		for _, f := range files {
			if filepath.Ext(f.Name()) != ".tgz" {
				continue
			}
			if err := noSchemasIn(filepath.Join(at, f.Name())); err != nil {
				return err
			}
		}
		return nil
	})
}

func noSchemasIn(p string) error {
	refused := fmt.Errorf("the packed chart %s can't be checked, or refers to a schema elsewhere: unpack it", filepath.Base(p))
	f, err := os.Open(p)
	if err != nil {
		return refused
	}
	defer f.Close()
	zipped, err := gzip.NewReader(f)
	if err != nil {
		return refused
	}
	// No more than a chart may hold, so a small file can't fill the memory.
	in := tar.NewReader(io.LimitReader(zipped, 100<<20))
	for {
		h, err := in.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return refused
		}
		// Helm takes a backslash for a slash.
		name := path.Base(strings.ReplaceAll(h.Name, "\\", "/"))
		if path.Ext(name) == ".tgz" {
			return refused
		}
		if name != "values.schema.json" {
			continue
		}
		text, err := io.ReadAll(in)
		if err != nil {
			return refused
		}
		v, err := decode(text)
		if err != nil || refersOut(v) {
			return refused
		}
	}
}

// refersOut reports whether a schema refers to anything outside itself.
func refersOut(v any) bool {
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			if (k == "$ref" || k == "$dynamicRef" || k == "$recursiveRef" || k == "$schema" && !strings.Contains(str(x), "json-schema.org/")) && !strings.HasPrefix(str(x), "#") {
				return true
			}
			if refersOut(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, refersOut)
	}
	return false
}

// valueFile is a value file: from the chart's folder, or from the root of the
// repository where it starts with a slash.
func valueFile(tree, dir, name string) (string, error) {
	real, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(name, "/") {
		base, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return "", err
		}
		rel, err := filepath.Rel(real, filepath.Join(base, name))
		if err != nil {
			return "", err
		}
		name = filepath.ToSlash(rel)
	}
	return inside(tree, strings.TrimPrefix(name, "/"))
}

// overlay lays one set of values over another, map by map.
func overlay(under, over doc) {
	for k, v := range over {
		a, b := asDoc(under[k]), asDoc(v)
		if a != nil && b != nil {
			overlay(a, b)
			continue
		}
		under[k] = v
	}
}

// setAt sets a parameter as helm --set reads its name: dots between keys, a
// backslash before one that is part of a key, and [n] for an item of a list.
func setAt(values doc, name string, value any, text bool) error {
	keys, err := keysOf(name)
	if err != nil {
		return err
	}
	if s, isText := value.(string); isText {
		if value = escaped.ReplaceAllString(s, "$1"); !text {
			value = typed(s)
		}
	}
	_, err = put(values, keys, value)
	return err
}

func keysOf(name string) ([]any, error) {
	var keys []any
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			keys = append(keys, word.String())
			word.Reset()
		}
	}
	for i := 0; i < len(name); i++ {
		switch c := name[i]; {
		case c == '\\' && i+1 < len(name):
			i++
			word.WriteByte(name[i])
		case c == '.':
			flush()
		case c == '[':
			end := strings.IndexByte(name[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("its parameter %s has no closing bracket", name)
			}
			n, err := strconv.Atoi(name[i+1 : i+end])
			if err != nil || n < 0 || n > 1000 {
				return nil, fmt.Errorf("its parameter %s names no item of a list", name)
			}
			flush()
			keys = append(keys, n)
			i += end
		default:
			word.WriteByte(c)
		}
	}
	flush()
	if len(keys) == 0 {
		return nil, fmt.Errorf("a parameter has no name")
	}
	return keys, nil
}

// lookup is the value that setAt set, nil for none.
func lookup(v any, keys []any) any {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			v = asDoc(v)[k]
		case int:
			list := asList(v)
			if k >= len(list) {
				return nil
			}
			v = list[k]
		}
	}
	return v
}

// escaped is a character after a backslash, which helm --set drops.
var escaped = regexp.MustCompile(`(?s)\\(.)`)

// itemsOf are the items of a list, parted by a comma that has no backslash before it.
var itemsOf = regexp.MustCompile(`(?s)(?:\\.|[^,\\])+`)

// typed is a parameter's value as helm --set reads it.
func typed(s string) any {
	if inner, ok := strings.CutPrefix(s, "{"); ok && strings.HasSuffix(inner, "}") {
		list := []any{}
		for _, one := range itemsOf.FindAllString(strings.TrimSuffix(inner, "}"), -1) {
			list = append(list, typed(one))
		}
		return list
	}
	s = escaped.ReplaceAllString(s, "$1")
	switch strings.ToLower(s) {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && (s == "0" || !strings.HasPrefix(s, "0")) {
		return n
	}
	return s
}

func put(v any, keys []any, value any) (any, error) {
	if len(keys) == 0 {
		return value, nil
	}
	if i, isItem := keys[0].(int); isItem {
		list := slices.Clone(asList(v))
		for len(list) <= i {
			list = append(list, nil)
		}
		one, err := put(list[i], keys[1:], value)
		list[i] = one
		return list, err
	}
	d, ok := v.(map[string]any)
	if !ok {
		d = doc{}
	}
	key := keys[0].(string)
	one, err := put(d[key], keys[1:], value)
	d[key] = one
	return d, err
}

// leaf names a Package after its folder, or after the Application where the
// folder is the repository.
func leaf(clean, name string) string {
	if clean == "." {
		return name
	}
	return normalized(path.Base(clean))
}

// folder is a folder of manifests. Bundt reads it from Git where it would apply
// the same: every file below the folder, with nothing left out.
func (im *importer) folder(p *part, s doc, dir string, git doc, n *notes) ([]doc, error) {
	d := asDoc(s["directory"])
	if d["jsonnet"] != nil {
		return nil, fmt.Errorf("its source is Jsonnet, which gtfo doesn't run")
	}
	var objects []doc
	all, plain := true, true
	err := filepath.WalkDir(dir, func(at string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, at)
		if err != nil {
			return err
		}
		if e.IsDir() {
			return nil
		}
		if strings.HasSuffix(at, ".jsonnet") {
			return fmt.Errorf("its source is Jsonnet, which gtfo doesn't run")
		}
		if !isYAML(at) {
			return nil
		}
		in := d["recurse"] == true || !strings.Contains(filepath.ToSlash(rel), "/")
		if include := str(d["include"]); include != "" && !named(include, rel) {
			in = false
		}
		if exclude := str(d["exclude"]); exclude != "" && named(exclude, rel) {
			in = false
		}
		if !in {
			all = false
			return nil
		}
		if !e.Type().IsRegular() {
			plain = false
		}
		text, err := os.ReadFile(at)
		if err != nil {
			return err
		}
		if bytes.Contains(text, []byte("+argocd:skip-file-rendering")) {
			all = false
			return nil
		}
		docs, err := readDocs(text)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.ToSlash(rel), err)
		}
		objects = append(objects, docs...)
		plain = plain && !bytes.Contains(text, []byte("${")) && !bytes.Contains(text, []byte("List\n"))
		return nil
	})
	if err != nil {
		return nil, err
	}
	children, own := parted(objects)
	if len(children) > 0 {
		if len(own) > 0 {
			n.warn("the folder holds %d objects beside its Applications, which are not carried: %s", len(own), strings.Join(namesOf(own), ", "))
		}
		return children, nil
	}
	if len(own) == 0 {
		return nil, fmt.Errorf("its folder %s holds no object", str(git["path"]))
	}
	p.pkg = &pkg{name: leaf(str(git["path"]), p.app.name), version: im.opt.Version, objects: own}
	n.waves(own)
	if all && plain && !changes(own) {
		p.pkg.engine, p.pkg.source = "manifests", git
		return nil, nil
	}
	return nil, im.kept(p, own, n)
}

// named reports whether a pattern of an Application's directory names a file. A
// star in it crosses folders.
func named(pattern, rel string) bool {
	g, err := glob.Compile(pattern)
	return err == nil && g.Match(filepath.ToSlash(rel))
}

// waves says that the order in which Argo CD applies the objects is not carried.
func (n *notes) waves(objects []doc) {
	var in []doc
	for _, o := range objects {
		if dig(o, "metadata", "annotations", waveAnnotation) != nil {
			in = append(in, o)
		}
	}
	if len(in) > 0 {
		n.warn("the sync waves of %s are not carried: Bundt orders the objects of a Component by their kinds", strings.Join(namesOf(in), ", "))
	}
}
