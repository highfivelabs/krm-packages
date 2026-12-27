// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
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

	"gopkg.in/yaml.v3"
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
	// from is where it comes from, for people, and tree the digest of a chart's
	// files, to tell two charts of one name and version apart.
	from, tree string
}

// part is one component: a source of an Application with its settings.
type part struct {
	name      string
	app       app
	pkg       *pkg
	inputs    doc
	hidden    []string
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
	n.warnings = append(n.warnings, fmt.Sprintf(format, args...))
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
		return nil, fmt.Errorf("its source is made by a plugin of Argo CD, which gtfo doesn't run")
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
	git := doc{"git": repo.URL, "commit": commit, "path": clean}
	from := fmt.Sprintf("%s at %s, %s", clean, commit[:min(12, len(commit))], repo.URL)
	switch {
	case exists(dir, "Chart.yaml"):
		return im.chart(p, s, refs, dir, tree, git, from, n)
	case slices.ContainsFunc([]string{"kustomization.yaml", "kustomization.yml", "Kustomization"}, func(f string) bool { return exists(dir, f) }):
		return im.kustomize(p, s, dir, tree, clean, git, from, n)
	}
	return im.folder(p, s, dir, git, from, n)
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
	name := strings.TrimPrefix(strings.TrimSuffix(str(s["repoURL"]), "/"), "oci://") + "/" + chart
	pinned := im.opt.Charts[name+"@"+version]
	oci, digest, ok := strings.Cut(pinned, "@")
	if !ok {
		return fmt.Errorf("the chart %s %s is in a registry, and Bundt takes it by its digest: give it with --chart %s@%s=REPOSITORY@sha256:DIGEST, copied into a registry that speaks OCI where %s doesn't", chart, version, name, version, str(s["repoURL"]))
	}
	p.key = name
	p.pkg = &pkg{name: path.Base(chart), version: version, engine: "helm", source: doc{"oci": strings.TrimPrefix(oci, "oci://"), "digest": digest}, from: name + " " + version}
	return im.values(p, s, refs, "", "", n)
}

func (im *importer) chart(p *part, s doc, refs map[string]doc, dir, tree string, git doc, from string, n *notes) ([]doc, error) {
	var meta struct {
		Name, Version string
		Dependencies  []struct{ Name, Alias string }
	}
	text, err := os.ReadFile(filepath.Join(dir, "Chart.yaml"))
	if err != nil {
		return nil, err
	}
	if err := yaml.Unmarshal(text, &meta); err != nil {
		return nil, fmt.Errorf("Chart.yaml: %w", err)
	}
	if meta.Name == "" || meta.Version == "" {
		return nil, fmt.Errorf("its chart has no name or no version")
	}
	if err := im.values(p, s, refs, dir, tree, n); err != nil {
		return nil, err
	}
	if text, err := os.ReadFile(filepath.Join(dir, "requirements.yaml")); err == nil && len(meta.Dependencies) == 0 {
		if err := yaml.Unmarshal(text, &meta); err != nil {
			return nil, fmt.Errorf("requirements.yaml: %w", err)
		}
	}
	for _, d := range meta.Dependencies {
		if found, _ := filepath.Glob(filepath.Join(dir, "charts", d.Name+"*")); len(found) == 0 {
			return nil, fmt.Errorf("its chart needs the chart %s, which is not in its folder charts/: run helm dependency update and commit it, since Bundt renders what the commit holds", d.Name)
		}
	}
	objects, err := template_(p.release, dir, p.namespace, p.inputs)
	if err != nil {
		// A value left out may be one the chart requires; Bundt renders with a
		// stand-in for it.
		if len(p.hidden) == 0 {
			return nil, err
		}
		n.warn("the chart was not rendered here without %s: %s", strings.Join(p.hidden, ", "), err)
	}
	children, own := parted(objects)
	if len(children) > 0 {
		if len(own) > 0 {
			n.warn("the chart gives %d objects beside its Applications, which are not carried: %s", len(own), strings.Join(namesOf(own), ", "))
		}
		return children, nil
	}
	for _, o := range own {
		if h := hookOf(o); h != "" {
			n.warn("%s/%s is a hook of Argo CD (%s), and Bundt applies it as any other object of the chart: turn it off in the values if it must not run again", str(o["kind"]), nameOf(o), h)
		}
	}
	digest, err := digestOf(dir)
	if err != nil {
		return nil, err
	}
	p.pkg = &pkg{name: meta.Name, version: meta.Version, engine: "helm", source: git, objects: own, from: from, tree: digest}
	return nil, nil
}

// template_ renders a chart as Helm does, with no cluster to ask.
func template_(release, dir, namespace string, values doc) ([]doc, error) {
	f, err := os.CreateTemp("", "gtfo-values-*.yaml")
	if err != nil {
		return nil, err
	}
	defer os.Remove(f.Name())
	text, err := yaml.Marshal(values)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(text); err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	out, err := run("", "helm", "template", release, dir, "--namespace", namespace, "--values", f.Name(), "--include-crds")
	if err != nil {
		return nil, err
	}
	return readDocs(out)
}

func run(dir, name string, args ...string) ([]byte, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %s", name, args[0], cmp.Or(whatFailed(stderr.String()), err.Error()))
	}
	return out, nil
}

// whatFailed is the line of an output that says why a command failed.
func whatFailed(out string) string {
	for line := range strings.Lines(out) {
		if rest, ok := strings.CutPrefix(strings.ToLower(line), "error: "); ok {
			return strings.TrimSpace(line[len(line)-len(rest):])
		}
	}
	return firstLine(out)
}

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
		var more doc
		if err := yaml.Unmarshal(text, &more); err != nil {
			return fmt.Errorf("its value file %s: %w", name, err)
		}
		overlay(values, more)
	}
	if text := str(h["values"]); text != "" {
		var more doc
		if err := yaml.Unmarshal([]byte(text), &more); err != nil {
			return fmt.Errorf("its helm.values: %w", err)
		}
		overlay(values, more)
	}
	overlay(values, asDoc(h["valuesObject"]))
	for _, one := range asList(h["parameters"]) {
		if err := setAt(values, str(dig(one, "name")), dig(one, "value"), dig(one, "forceString") == true); err != nil {
			return err
		}
	}
	hidden, err := hide(values, "", false)
	if err != nil {
		return err
	}
	p.inputs, p.hidden = values, hidden
	return nil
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
				return fmt.Errorf("its parameter %s has no closing bracket", name)
			}
			n, err := strconv.Atoi(name[i+1 : i+end])
			if err != nil || n < 0 || n > 1000 {
				return fmt.Errorf("its parameter %s names no item of a list", name)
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
		return fmt.Errorf("a parameter has no name")
	}
	if s, isText := value.(string); isText && !text {
		value = typed(s)
	}
	_, err := put(values, keys, value)
	return err
}

// typed is a parameter's value as helm --set reads it.
func typed(s string) any {
	switch s {
	case "true":
		return true
	case "false":
		return false
	case "null":
		return nil
	}
	if inner, ok := strings.CutPrefix(s, "{"); ok && strings.HasSuffix(inner, "}") {
		list := []any{}
		for one := range strings.SplitSeq(strings.TrimSuffix(inner, "}"), ",") {
			if one != "" {
				list = append(list, typed(one))
			}
		}
		return list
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

// credentialNames are what the name of a credential holds, as Bundt's outpost
// reads one. A text has one in it where withPassword finds a connection string
// with a password, a private key, or a setting of a file that names a credential.
var (
	credentialNames = []string{"password", "passwd", "secret", "token", "credential", "apikey", "privatekey"}
	withPassword    = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://[^\s/:@]*:[^\s/@]+@|-----BEGIN [A-Z ]*PRIVATE KEY|(?im:^[\s"'-]*[\w.-]*(?:password|passwd|secret|secret[_-]?key|api[_-]?key|token|private[_-]?key)["']?\s*[:=]\s*["']?[^\s"'${\[]{3,})`)
)

// holdsMany reports whether every text below a name is a credential, as in
// secrets: {apiKey: ..., other: ...}.
func holdsMany(name string) bool {
	name = strings.ToLower(name)
	return !strings.HasSuffix(name, "pullsecrets") && slices.ContainsFunc([]string{"secrets", "passwords", "tokens", "credentials", "stringdata", "secretdata"}, func(w string) bool { return strings.HasSuffix(name, w) })
}

// isCredential reports whether a value under a name may be a credential.
func isCredential(name string, v any, many bool) bool {
	switch v := v.(type) {
	case string:
		return v != "" && (many && name != "name" || readsLikeCredential(name) || withPassword.MatchString(v))
	case int, int64, uint64, float64:
		name = strings.ToLower(name)
		return strings.HasSuffix(name, "password") || strings.HasSuffix(name, "passwd")
	}
	return false
}

// inEnv is the name of an env entry whose value is written out and may be a
// credential.
func inEnv(v doc) string {
	if name, value := str(v["name"]), v["value"]; name != "" && value != nil && isCredential(name, value, false) {
		return name
	}
	return ""
}

func readsLikeCredential(name string) bool {
	name = strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(name))
	// These name a Secret, or a key in one.
	if strings.HasPrefix(name, "existingsecret") || slices.ContainsFunc([]string{"existingsecret", "secretname", "secretref", "passwordkey", "tokenkey"}, func(w string) bool { return strings.HasSuffix(name, w) }) {
		return false
	}
	return slices.ContainsFunc(credentialNames, func(w string) bool { return strings.Contains(name, w) })
}

// hide takes out of a chart's values each text that may be a password, and
// returns their paths, a list's index left out, as a mark names them.
func hide(v any, at string, many bool) (hidden []string, err error) {
	switch v := v.(type) {
	case map[string]any:
		if name := inEnv(v); name != "" {
			return nil, fmt.Errorf("the entry %s of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", name, at)
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			here := k
			if strings.ContainsAny(k, `.,[]" `) {
				here = unmarkable
			}
			if at != "" {
				here = at + "." + here
			}
			if !isCredential(k, v[k], many) {
				more, err := hide(v[k], here, many || holdsMany(k))
				if err != nil {
					return nil, err
				}
				hidden = append(hidden, more...)
				continue
			}
			if strings.Contains(here, unmarkable) {
				return nil, fmt.Errorf("its value %s may be a password, and a name with a dot in it can't be marked confidential: give it by a Secret", k)
			}
			delete(v, k)
			hidden = append(hidden, here)
		}
	case []any:
		for i, x := range v {
			if isCredential("", x, many) {
				return nil, fmt.Errorf("item %d of its value %s holds a password, and an item of a list can't be left out: give it by a Secret", i, at)
			}
			more, err := hide(x, at, many)
			if err != nil {
				return nil, err
			}
			hidden = append(hidden, more...)
		}
	}
	slices.Sort(hidden)
	return slices.Compact(hidden), nil
}

// unmarkable stands for a key that no mark can name.
const unmarkable = "\x00"

// kustomize renders a folder with the settings of the Application. Bundt runs
// kustomize itself where the folder alone gives the same; an overlay that
// reaches out of its folder is kept as what it gives.
func (im *importer) kustomize(p *part, s doc, dir, tree, clean string, git doc, from string, n *notes) ([]doc, error) {
	settings := asDoc(s["kustomize"])
	built, err := buildWith(tree, dir, settings)
	if err != nil {
		return nil, err
	}
	children, own := parted(built)
	if len(children) > 0 {
		if len(own) > 0 {
			n.warn("the folder gives %d objects beside its Applications, which are not carried: %s", len(own), strings.Join(namesOf(own), ", "))
		}
		return children, nil
	}
	p.pkg = &pkg{name: leaf(clean, p.app.name), version: im.opt.Version, from: from, objects: own}
	if len(settings) == 0 && !changes(own) {
		if one, err := standsAlone(dir); err == nil && reflect.DeepEqual(one, built) {
			p.pkg.engine, p.pkg.source = "kustomize", git
			return nil, nil
		}
	}
	return nil, im.kept(p, own, n)
}

// leaf names a Package after its folder, or after the Application where the
// folder is the repository.
func leaf(clean, name string) string {
	if clean == "." {
		return name
	}
	return normalized(path.Base(clean))
}

// standsAlone builds a copy of the folder, with nothing beside it.
func standsAlone(dir string) ([]doc, error) {
	alone, err := os.MkdirTemp("", "gtfo-alone-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(alone)
	if alone, err = filepath.EvalSymlinks(alone); err != nil {
		return nil, err
	}
	if err := os.CopyFS(filepath.Join(alone, "x"), os.DirFS(dir)); err != nil {
		return nil, err
	}
	return build(alone, filepath.Join(alone, "x"))
}

// remote is a resource kustomize would fetch.
var remote = regexp.MustCompile(`^(https?:|ssh:|git@|git::|github\.com/|[a-z0-9.-]+\.[a-z]+/.*(\?|//))`)

func build(tree, dir string) ([]doc, error) {
	if err := local(tree, dir, map[string]bool{}); err != nil {
		return nil, err
	}
	out, err := run("", "kubectl", "kustomize", dir)
	if err != nil {
		return nil, err
	}
	return readDocs(out)
}

// local refuses a kustomization that would fetch something or read out of its
// repository, in itself or in one it builds on.
func local(tree, dir string, seen map[string]bool) error {
	if seen[dir] {
		return nil
	}
	seen[dir] = true
	for _, name := range []string{"kustomization.yaml", "kustomization.yml", "Kustomization"} {
		text, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		var k doc
		if err := yaml.Unmarshal(text, &k); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if k["helmCharts"] != nil || k["helmChartInflationGenerator"] != nil {
			return fmt.Errorf("its kustomization renders a Helm chart, which gtfo doesn't: point the Application at the chart")
		}
		for _, field := range []string{"resources", "bases", "components", "crds", "generators", "transformers", "validators"} {
			for _, one := range asList(k[field]) {
				to := str(one)
				if remote.MatchString(to) {
					return fmt.Errorf("its kustomization fetches %s: gtfo reads only what is checked out here", to)
				}
				if strings.Contains(to, "\n") {
					continue // written out in place
				}
				rel, err := filepath.Rel(tree, filepath.Join(dir, to))
				if err != nil {
					return err
				}
				at, err := inside(tree, filepath.ToSlash(rel))
				if err != nil {
					return fmt.Errorf("its kustomization names %s: %w", to, err)
				}
				if isDir(at) {
					if err := local(tree, at, seen); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// buildWith builds a folder with what an Application sets over it, written as a
// kustomization of its own beside the repository's files.
func buildWith(tree, dir string, settings doc) ([]doc, error) {
	tree, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return nil, err
	}
	if len(settings) == 0 {
		return build(tree, dir)
	}
	over := doc{}
	for k, v := range settings {
		switch k {
		case "namePrefix", "nameSuffix", "namespace", "commonLabels", "commonAnnotations", "replicas":
			over[k] = v
		case "patches":
			over[k] = v
		case "images":
			var images []any
			for _, one := range asList(v) {
				images = append(images, image(str(one)))
			}
			over[k] = images
		case "version":
		default:
			return nil, fmt.Errorf("its kustomize.%s is not read", k)
		}
	}
	at, err := os.MkdirTemp(tree, ".gtfo-overlay-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(at)
	rel, err := filepath.Rel(at, dir)
	if err != nil {
		return nil, err
	}
	over["apiVersion"], over["kind"], over["resources"] = "kustomize.config.k8s.io/v1beta1", "Kustomization", []any{filepath.ToSlash(rel)}
	text, err := yaml.Marshal(over)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(at, "kustomization.yaml"), text, 0o644); err != nil {
		return nil, err
	}
	return build(tree, at)
}

// image is an image of an Application, [old=]new[:tag][@digest], as a
// kustomization has it.
func image(s string) doc {
	out := doc{}
	name, to, both := strings.Cut(s, "=")
	if !both {
		to = name
		name = ""
	}
	if at := strings.LastIndex(to, "@"); at >= 0 {
		out["digest"], to = to[at+1:], to[:at]
	}
	if at := strings.LastIndex(to, ":"); at > strings.LastIndex(to, "/") {
		out["newTag"], to = to[at+1:], to[:at]
	}
	out["name"] = cmp.Or(name, to)
	if both {
		out["newName"] = to
	}
	return out
}

// folder is a folder of manifests. Bundt reads it from Git where it would apply
// the same: every file below the folder, with nothing left out.
func (im *importer) folder(p *part, s doc, dir string, git doc, from string, n *notes) ([]doc, error) {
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
		in = in && (str(d["include"]) == "" || named(str(d["include"]), rel)) && (str(d["exclude"]) == "" || !named(str(d["exclude"]), rel))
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
	p.pkg = &pkg{name: leaf(str(git["path"]), p.app.name), version: im.opt.Version, from: from, objects: own}
	if all && plain && !changes(own) {
		p.pkg.engine, p.pkg.source = "manifests", git
		return nil, nil
	}
	return nil, im.kept(p, own, n)
}

// named reports whether a pattern of an Application's directory, {a,b} for
// either of two, names a file.
func named(pattern, rel string) bool {
	rel = filepath.ToSlash(rel)
	alternatives := []string{pattern}
	if inner, ok := strings.CutPrefix(pattern, "{"); ok && strings.HasSuffix(inner, "}") {
		alternatives = strings.Split(strings.TrimSuffix(inner, "}"), ",")
	}
	return slices.ContainsFunc(alternatives, func(one string) bool { return globbed(strings.TrimSpace(one), rel) })
}
