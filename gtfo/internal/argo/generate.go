// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	"gopkg.in/yaml.v3"
	sigs "sigs.k8s.io/yaml"
)

// inCluster is Argo CD's own cluster.
const (
	inCluster       = "in-cluster"
	inClusterServer = "https://kubernetes.default.svc"
)

// Cluster is one cluster Argo CD deploys to, as the cluster generator sees it.
// It holds no credential.
type Cluster struct {
	Name        string            `yaml:"name"`
	Server      string            `yaml:"server"`
	Labels      map[string]string `yaml:"labels"`
	Annotations map[string]string `yaml:"annotations"`
}

// ReadClusters reads the file of --clusters: a list of clusters. A field it
// doesn't know is an error, so nobody hands it Argo CD's cluster Secrets.
func ReadClusters(file string) ([]Cluster, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Cluster
	in := yaml.NewDecoder(f)
	in.KnownFields(true)
	if err := in.Decode(&out); err != nil {
		return nil, fmt.Errorf("%s: %w: it is a list of clusters, each with name, server, labels and annotations", file, err)
	}
	return out, nil
}

// generator makes the parameters of an ApplicationSet.
type generator struct {
	repos    *repos
	clusters []Cluster
	golang   bool
	options  []string
	later    bool
}

// generate are the Applications an ApplicationSet makes.
func (im *importer) generate(set doc) ([]app, error) {
	spec := asDoc(set["spec"])
	g := generator{repos: im.repos, clusters: im.opt.Clusters, golang: spec["goTemplate"] == true}
	for _, o := range asList(spec["goTemplateOptions"]) {
		g.options = append(g.options, str(o))
	}
	if spec["templatePatch"] != nil {
		return nil, fmt.Errorf("spec.templatePatch is not read")
	}
	var out []app
	seen := map[string]bool{}
	for i, one := range asList(spec["generators"]) {
		sets, err := g.params(asDoc(one), nil)
		if err != nil {
			return nil, fmt.Errorf("generator %d: %w", i+1, err)
		}
		for _, params := range sets {
			made, err := g.fill(spec["template"], params)
			if err != nil {
				return nil, err
			}
			t := asDoc(made)
			a := app{name: nameOf(t), namespace: namespaceOf(set), spec: asDoc(t["spec"]), annotations: asDoc(dig(t, "metadata", "annotations"))}
			if seen[a.name] {
				return nil, fmt.Errorf("it makes two Applications with the name %s", a.name)
			}
			seen[a.name] = true
			out = append(out, a)
		}
	}
	return out, nil
}

// params are the parameter sets of one generator. given are those of the
// generator before it in a matrix, which its fields may use.
func (g generator) params(one, given doc) ([]doc, error) {
	for _, k := range slices.Sorted(maps.Keys(one)) {
		if !slices.Contains([]string{"list", "clusters", "git", "matrix", "selector"}, k) {
			return nil, fmt.Errorf("a %s generator is not read", k)
		}
	}
	if given != nil {
		// The older syntax leaves what this generator itself gives for later.
		g := g
		g.later = true
		filled, err := g.fill(one, given)
		if err != nil {
			return nil, err
		}
		one = asDoc(filled)
	}
	var out []doc
	var err error
	switch {
	case one["list"] != nil:
		out, err = g.list(asDoc(one["list"]))
	case one["matrix"] != nil:
		return g.matrix(asDoc(one["matrix"]), one["selector"])
	case one["git"] != nil:
		out, err = g.git(asDoc(one["git"]))
	default:
		if _, ok := one["clusters"]; !ok {
			return nil, fmt.Errorf("it names no generator")
		}
		out, err = g.cluster(asDoc(one["clusters"]))
	}
	if err != nil {
		return nil, err
	}
	return selected(out, one["selector"])
}

func (g generator) template(one doc) error {
	if one["template"] != nil {
		return fmt.Errorf("a generator's own template is not read")
	}
	return nil
}

func (g generator) list(one doc) ([]doc, error) {
	var out []doc
	for _, e := range asList(one["elements"]) {
		d, ok := e.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("an element of a list generator is no object")
		}
		out = append(out, maps.Clone(d))
	}
	if text := str(one["elementsYaml"]); text != "" {
		v, err := decode([]byte(text))
		if err != nil {
			return nil, fmt.Errorf("elementsYaml: %w", err)
		}
		for _, e := range asList(v) {
			d, ok := e.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("an element of elementsYaml is no object")
			}
			out = append(out, d)
		}
	}
	return out, g.template(one)
}

func (g generator) cluster(one doc) ([]doc, error) {
	if len(g.clusters) == 0 {
		return nil, fmt.Errorf("a cluster generator needs the clusters Argo CD knows: give them with --clusters FILE")
	}
	var out []doc
	for _, c := range g.clusters {
		labels, annotations := doc{}, doc{}
		for k, v := range c.Labels {
			labels[k] = v
		}
		for k, v := range c.Annotations {
			annotations[k] = v
		}
		ok, err := matches(asDoc(one["selector"]), func(k string) (string, bool) { v, ok := c.Labels[k]; return v, ok })
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		p := doc{"name": c.Name, "nameNormalized": normalized(c.Name), "server": c.Server, "metadata": doc{"labels": labels, "annotations": annotations}}
		if values := asDoc(one["values"]); values != nil {
			filled, err := g.fill(values, p)
			if err != nil {
				return nil, err
			}
			p["values"] = filled
		}
		out = append(out, p)
	}
	return out, g.template(one)
}

func (g generator) git(one doc) ([]doc, error) {
	_, _, tree, err := g.repos.at(str(one["repoURL"]), str(one["revision"]))
	if err != nil {
		return nil, err
	}
	dirs, files, err := listing(tree)
	if err != nil {
		return nil, err
	}
	var out []doc
	add := func(folder string, more doc) error {
		at := pathParams(folder)
		if name, ok := more[""]; ok {
			delete(more, "")
			at["filename"], at["filenameNormalized"] = name, normalized(str(name))
		}
		p := maps.Clone(more)
		if prefix := str(one["pathParamPrefix"]); prefix != "" {
			p[prefix] = doc{"path": at}
		} else {
			p["path"] = at
		}
		if values := asDoc(one["values"]); values != nil {
			filled, err := g.fill(values, p)
			if err != nil {
				return err
			}
			p["values"] = filled
		}
		out = append(out, p)
		return nil
	}
	for _, dir := range dirs {
		in := false
		for _, want := range asList(one["directories"]) {
			ok, err := path.Match(str(dig(want, "path")), dir)
			if err != nil {
				return nil, err
			}
			if ok && dig(want, "exclude") == true {
				in = false
				break
			}
			in = in || ok
		}
		if in {
			if err := add(dir, doc{}); err != nil {
				return nil, err
			}
		}
	}
	for _, file := range files {
		in := false
		for _, want := range asList(one["files"]) {
			ok := listed(str(dig(want, "path")), file)
			if ok && dig(want, "exclude") == true {
				in = false
				break
			}
			in = in || ok
		}
		if !in {
			continue
		}
		at, err := inside(tree, file)
		if err != nil {
			return nil, err
		}
		text, err := os.ReadFile(at)
		if err != nil {
			return nil, err
		}
		v, err := decode(text)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		list, isList := v.([]any)
		if !isList {
			list = []any{v}
		}
		for _, item := range list {
			p := maps.Clone(asDoc(item))
			if p == nil {
				p = doc{}
			}
			p[""] = path.Base(file)
			if err := add(path.Dir(file), p); err != nil {
				return nil, err
			}
		}
	}
	return out, g.template(one)
}

// listing is every folder of a tree but the hidden ones and those in them, and
// every file.
func listing(tree string) (dirs, files []string, err error) {
	err = filepath.WalkDir(tree, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == tree {
			return err
		}
		rel, err := filepath.Rel(tree, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if e.Type().IsRegular() {
			files = append(files, rel)
		} else if e.IsDir() && !strings.Contains("/"+rel, "/.") {
			dirs = append(dirs, rel)
		}
		return nil
	})
	return dirs, files, err
}

func pathParams(p string) doc {
	var segments []any
	for s := range strings.SplitSeq(p, "/") {
		segments = append(segments, s)
	}
	return doc{"path": p, "basename": path.Base(p), "basenameNormalized": normalized(path.Base(p)), "segments": segments}
}

var notName = regexp.MustCompile(`[^-a-z0-9.]`)

// normalized is a text as Argo CD writes one for a name.
func normalized(s string) string {
	s = notName.ReplaceAllString(strings.ToLower(s), "-")
	if len(s) > 253 {
		s = s[:253]
	}
	return strings.Trim(s, "-_.")
}

// listed reports whether git ls-files gives a file for a pattern, as Argo CD
// finds them unless its newer globbing is turned on: a star crosses folders, and
// a folder stands for all below it.
func listed(pattern, file string) bool {
	pattern = strings.TrimSuffix(pattern, "/")
	if strings.HasPrefix(file, pattern+"/") {
		return true
	}
	var re strings.Builder
	for i := 0; i < len(pattern); i++ {
		end := strings.IndexByte(pattern[i:], ']')
		switch c := pattern[i]; {
		case c == '*':
			re.WriteString(".*")
		case c == '?':
			re.WriteString(".")
		case c == '[' && end > 1:
			re.WriteString("[" + strings.Replace(pattern[i+1:i+end], "!", "^", 1) + "]")
			i += end
		default:
			re.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	ok, err := regexp.MatchString("^(?s:"+re.String()+")$", file)
	return err == nil && ok
}

func (g generator) matrix(one doc, selector any) ([]doc, error) {
	two := asList(one["generators"])
	if len(two) != 2 {
		return nil, fmt.Errorf("a matrix generator has two generators, not %d", len(two))
	}
	first, err := g.params(asDoc(two[0]), nil)
	if err != nil {
		return nil, err
	}
	var out []doc
	for _, a := range first {
		second, err := g.params(asDoc(two[1]), a)
		if err != nil {
			return nil, err
		}
		for _, b := range second {
			p, ok := merged(a, b, g.golang)
			if !ok {
				return nil, fmt.Errorf("the two generators of a matrix give one parameter different values")
			}
			out = append(out, p)
		}
	}
	out, err = selected(out, selector)
	if err != nil {
		return nil, err
	}
	return out, g.template(one)
}

// merged joins the parameters of a matrix's generators. Where both give one, the
// first's holds in the newer template syntax, and ok is false in the older, in
// which Argo CD refuses it.
func merged(a, b doc, first bool) (doc, bool) {
	out := maps.Clone(a)
	for k, v := range b {
		was, both := out[k]
		if !both {
			out[k] = v
			continue
		}
		x, y := asDoc(was), asDoc(v)
		if x == nil || y == nil {
			if !first && fmt.Sprint(was) != fmt.Sprint(v) {
				return nil, false
			}
			continue
		}
		m, ok := merged(x, y, first)
		if !ok {
			return nil, false
		}
		out[k] = m
	}
	return out, true
}

// selected are the parameter sets a generator's selector keeps.
func selected(in []doc, selector any) ([]doc, error) {
	if selector == nil {
		return in, nil
	}
	var out []doc
	for _, p := range in {
		flat := flattened(p)
		ok, err := matches(asDoc(selector), func(k string) (string, bool) { v, ok := flat[k]; return v, ok })
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, p)
		}
	}
	return out, nil
}

// matches evaluates a Kubernetes label selector.
func matches(selector doc, label func(string) (string, bool)) (bool, error) {
	for k, want := range asDoc(selector["matchLabels"]) {
		if v, ok := label(k); !ok || v != fmt.Sprint(want) {
			return false, nil
		}
	}
	for _, e := range asList(selector["matchExpressions"]) {
		v, has := label(str(dig(e, "key")))
		in := slices.ContainsFunc(asList(dig(e, "values")), func(w any) bool { return fmt.Sprint(w) == v })
		ok := false
		switch op := str(dig(e, "operator")); op {
		case "In":
			ok = has && in
		case "NotIn":
			ok = !has || !in
		case "Exists":
			ok = has
		case "DoesNotExist":
			ok = !has
		default:
			return false, fmt.Errorf("a selector has no operator %q", op)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// flattened are parameters as the older template syntax names them: a.b, and
// path[0] for a part of a path, whose own name is path.
func flattened(p doc) map[string]string {
	out := map[string]string{}
	var walk func(at string, v any)
	walk = func(at string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				key := k
				if at != "" {
					key = at + "." + k
				}
				walk(key, x)
			}
		case []any:
			for i, x := range v {
				walk(at+"."+strconv.Itoa(i), x)
			}
		case string:
			out[at] = v
		case nil:
		default:
			out[at] = fmt.Sprintf("%v", floats(v))
		}
	}
	walk("", p)
	for k, v := range maps.Clone(out) {
		if at, isPath := strings.CutSuffix(k, "path.path"); isPath && (at == "" || strings.HasSuffix(at, ".")) {
			out[at+"path"] = v
			delete(out, k)
		}
		if at, i, isPart := strings.Cut(k, "path.segments."); isPart {
			out[at+"path["+i+"]"] = v
			delete(out, k)
		}
	}
	return out
}

// plainName is the name of a parameter, and no text that somebody put there.
var plainName = regexp.MustCompile(`^[\w.\[\]-]+$`)

// floats has each number as Argo CD's templates see it.
func floats(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := doc{}
		for k, x := range v {
			out[k] = floats(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = floats(x)
		}
		return out
	case int64:
		return float64(v)
	}
	return v
}

var placeholder = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)

// noFuncs are what Argo CD takes out of the template functions: they read the
// machine.
var noFuncs = []string{"env", "expandenv", "getHostByName"}

// fill is a value with the templates in its texts, its keys too, filled in.
func (g generator) fill(v any, params doc) (any, error) {
	flat := flattened(params)
	text := func(s string) (string, error) {
		if !strings.Contains(s, "{{") {
			return s, nil
		}
		if !g.golang {
			// Argo CD leaves one it doesn't know as it is; here that would name
			// something that runs nowhere.
			var unknown string
			out := placeholder.ReplaceAllStringFunc(s, func(m string) string {
				name := placeholder.FindStringSubmatch(m)[1]
				value, ok := flat[name]
				if !ok && g.later {
					return m
				}
				if !ok {
					unknown = name
				}
				return value
			})
			if unknown != "" {
				if !plainName.MatchString(unknown) {
					unknown = "a parameter"
				}
				return "", fmt.Errorf("the template uses %s, which no generator gives", unknown)
			}
			return out, nil
		}
		funcs := sprig.TxtFuncMap()
		for _, name := range noFuncs {
			delete(funcs, name)
		}
		funcs["normalize"] = normalized
		funcs["slugify"] = func(args ...any) (string, error) { return "", fmt.Errorf("slugify is not read") }
		funcs["toYaml"] = func(v any) (string, error) {
			b, err := sigs.Marshal(v)
			return strings.TrimSuffix(string(b), "\n"), err
		}
		t, err := template.New("").Funcs(funcs).Option(append([]string{"missingkey=default"}, g.options...)...).Parse(s)
		if err != nil {
			return "", fmt.Errorf("a template can't be read")
		}
		var b strings.Builder
		if err := t.Execute(&b, floats(params)); err != nil || strings.Contains(b.String(), "<no value>") {
			return "", fmt.Errorf("a template can't be filled in: it may use a parameter that no generator gives")
		}
		return b.String(), nil
	}
	var walk func(v any) (any, error)
	walk = func(v any) (any, error) {
		switch v := v.(type) {
		case string:
			return text(v)
		case map[string]any:
			out := doc{}
			for k, x := range v {
				key, err := text(k)
				if err != nil {
					return nil, err
				}
				out[key], err = walk(x)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", scrubbed(k), err)
				}
			}
			return out, nil
		case []any:
			out := make([]any, len(v))
			for i, x := range v {
				var err error
				out[i], err = walk(x)
				if err != nil {
					return nil, err
				}
			}
			return out, nil
		}
		return v, nil
	}
	return walk(v)
}
