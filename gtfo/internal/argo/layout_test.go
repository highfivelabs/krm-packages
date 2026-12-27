// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"slices"
	"strings"
	"testing"
)

const configMap = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"

// instances are the StackInstances of an import, by name.
func instances(r *Result) []string {
	var out []string
	for _, d := range r.Record {
		if str(d["kind"]) == "StackInstance" {
			out = append(out, nameOf(d))
		}
	}
	slices.Sort(out)
	return out
}

// A file that the kustomization of an app of apps changes is no Application of its
// own, wherever Argo CD runs; one that only shares the name is named.
func TestAFileThatAnAppOfAppsBuildsOnIsNoOther(t *testing.T) {
	noSpace := func(text string) string { return strings.Replace(text, ", namespace: argocd}", "}", 1) }
	for _, argo := range []string{"argocd", "argo-cd"} {
		for name, patch := range map[string]string{
			"a patch in its place": "\n- target: {kind: Application}\n  patch: |-\n    - op: replace\n      path: /spec/source/path\n      value: two", "a file": "[{path: p.yaml}]",
		} {
			files := map[string]string{
				"apps/root.yaml":                    strings.Replace(application("root", argo, at("kids/prod")), "namespace: argocd}", "namespace: "+argo+"}", 1),
				"kids/base/web.yaml":                noSpace(application("web", "web", at("one"))),
				"kids/base/kustomization.yaml":      "resources: [web.yaml]\n",
				"kids/prod/kustomization.yaml":      "resources: [../base]\npatches: " + patch + "\n",
				"one/a.yaml":                        strings.Replace(configMap, "name: c", "name: one", 1),
				"two/a.yaml":                        strings.Replace(configMap, "name: c", "name: two", 1),
				"kids/unrelated/kustomization.yaml": "resources: []\n",
			}
			if name == "a file" {
				files["kids/prod/p.yaml"] = "apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: web}\nspec: {source: {path: two}}\n"
			}
			r := importing(t, files, func(o *Options) { o.Path = "." })
			same(t, argo+", "+name+": the StackInstances", instances(r), []string{"root"})
			if left := r.Left(); len(left) > 0 {
				t.Errorf("%s, %s: left out: %v", argo, name, left)
			}
			if got := fmt.Sprint(r.Catalog); !strings.Contains(got, "two") || strings.Contains(got, "path:one") {
				t.Errorf("%s, %s: the source is not the changed one: %s", argo, name, got)
			}
		}
	}
	// An app of apps that manages itself is still read, and a file it names anew is
	// not one of its own.
	r := importing(t, map[string]string{
		"apps/root.yaml": application("root", "argocd", at("apps")), "apps/kustomization.yaml": "resources: [root.yaml, base]\n", "apps/base/kustomization.yaml": "resources: [a-web.yaml]\nnamePrefix: eu-\n",
		"apps/base/a-web.yaml": application("web", "web", at("one")), "one/a.yaml": configMap,
	}, nil)
	same(t, "one that manages itself", instances(r), []string{"root"})
	if left := r.Left(); len(left) > 0 {
		t.Errorf("one that manages itself: %v", left)
	}
	r = importing(t, map[string]string{
		"apps/root.yaml": application("root", "argocd", at("kids")), "kids/web.yaml": strings.Replace(application("web", "web", at("two")), ", namespace: argocd}", ", namespace: team-a}", 1),
		"apps/web.yaml": noSpace(application("web", "web", at("one"))), "one/a.yaml": configMap, "two/a.yaml": configMap,
	}, nil)
	same(t, "one that shares the name", instances(r), []string{"root"})
	if e := entry(t, r, "Application/argocd/web"); !strings.Contains(e.Why, "Application/argocd/root gives one of its name") {
		t.Errorf("one that shares the name: %q", e.Why)
	}
}

// Two apps of apps that give an ApplicationSet of one name are said to.
func TestASecondSetOfANameIsNamed(t *testing.T) {
	one := func(path string) string {
		return set + "  generators: [{list: {elements: [{app: one}]}}]\n  template: {metadata: {name: 'k-{{app}}'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: k}, source: " + at(path) + "}}\n"
	}
	r := importing(t, map[string]string{
		"apps/a.yaml": application("r1", "argocd", at("k1")) + "---\n" + application("r2", "argocd", at("k2")), "k1/s.yaml": one("one"), "k2/s.yaml": one("two"), "one/a.yaml": configMap, "two/a.yaml": configMap,
	}, nil)
	if left := r.Left(); len(left) != 1 || left[0].From != "Application/argocd/r2" || !strings.Contains(left[0].Why, "already") {
		t.Errorf("the second: %v", left)
	}
}

// A large number is a number where the chart writes it as YAML and a text where it
// prints it: both give what helm --set gives Argo CD.
func TestALargeNumberIsWhatArgoCDGets(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("a", "n", "{repoURL: "+here+", path: c, helm: {parameters: [{name: sc.runAsUser, value: '1000650000'}, {name: acct, value: '123456789012'}, {name: small, value: '42'}, {name: ids, value: '{1000000,2}'}, {name: items, value: '{a\\,b,c}'}, {name: unused, value: '7654321'}]}}") + "---\n" +
			application("both", "n", "{repoURL: "+here+", path: both, helm: {parameters: [{name: acct, value: '1000000'}]}}"),
		"c/Chart.yaml":          "apiVersion: v2\nname: c\nversion: 1.0.0\n",
		"c/templates/a.yaml":    "apiVersion: v1\nkind: Pod\nmetadata: {name: p, annotations: {acct: 'n{{ .Values.acct }}'}}\nspec:\n  securityContext: {{ toYaml .Values.sc | nindent 4 }}\n  ids: {{ toYaml .Values.ids | nindent 4 }}\n",
		"both/Chart.yaml":       "apiVersion: v2\nname: both\nversion: 1.0.0\n",
		"both/templates/a.yaml": "apiVersion: v1\nkind: Pod\nmetadata: {name: p, annotations: {acct: 'n{{ .Values.acct }}'}}\nspec: {acct: {{ toYaml .Values.acct }}}\n",
	}, nil)
	same(t, "the inputs", dig(the(t, r.Record, "StackInstance", "a"), "components", "a", "inputs"), doc{
		"sc": doc{"runAsUser": int64(1000650000)}, "acct": "123456789012", "small": int64(42), "ids": []any{int64(1000000), int64(2)}, "items": []any{"a,b", "c"}, "unused": int64(7654321),
	})
	if notes := strings.Join(entry(t, r, "Application/argocd/a").Notes, " "); !strings.Contains(notes, "acct is a text here") || strings.Contains(notes, "runAsUser") {
		t.Errorf("the note: %q", notes)
	}
	if e := entry(t, r, "Application/argocd/both"); !strings.Contains(e.Why, "parameter acct") {
		t.Errorf("one the chart takes both ways: %q", e.Why)
	}
}

// A packed chart whose schema is elsewhere is found where Helm finds it, and a
// submodule where a link leads to it. One below --path is said.
func TestNoLinkHidesWhatIsMissing(t *testing.T) {
	packed := func(schema string) string {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		text := `{"properties": {"a": {"$ref": "http://127.0.0.1:1/x"}}}`
		must(t, w.WriteHeader(&tar.Header{Name: schema, Mode: 0o644, Size: int64(len(text))}))
		_, err := w.Write([]byte(text))
		must(t, err)
		must(t, w.Close())
		must(t, z.Close())
		return b.String()
	}
	const chart = "apiVersion: v2\nname: c\nversion: 1.0.0\n"
	files := map[string]string{
		"apps/a.yaml":  application("dir", "n", at("a")) + "---\n" + application("mid", "n", at("b")) + "---\n" + application("slash", "n", at("c")),
		"a/Chart.yaml": chart, "a/charts": "link:../deps", "deps/sub-1.0.0.tgz": packed("sub/values.schema.json"),
		"b/Chart.yaml": chart, "b/charts/mid": "link:../../mid", "mid/Chart.yaml": chart, "mid/charts/sub-1.0.0.tgz": packed("sub/values.schema.json"),
		"c/Chart.yaml": chart, "c/charts/sub-1.0.0.tgz": packed(`sub\values.schema.json`),
	}
	r := importing(t, files, nil)
	for _, name := range []string{"dir", "mid", "slash"} {
		if e := entry(t, r, "Application/argocd/"+name); !strings.Contains(e.Why, "packed chart") {
			t.Errorf("%s: %q", name, e.Why)
		}
	}

	dir := checkout(t, map[string]string{
		"apps/a.yaml": application("link", "n", at("l")) + "---\n" + application("in", "n", at("d")) + "---\n" + application("beside", "n", at("e")), "l": "link:real", "real/a.yaml": configMap, "d/a.yaml": configMap, "d/more": "link:../real", "e/a.yaml": deployment,
	})
	head, err := git(dir, "rev-parse", "HEAD")
	must(t, err)
	for _, args := range [][]string{
		{"update-index", "--add", "--cacheinfo", "160000," + head + ",real/sub"}, {"update-index", "--add", "--cacheinfo", "160000," + head + ",apps/more"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "sub"},
	} {
		_, err := git(dir, args...)
		must(t, err)
	}
	r, err = Import(Options{Repo: dir, URL: here, Path: "apps", Team: "shop", Version: "0.1.0"})
	must(t, err)
	for name, want := range map[string]string{"link": "submodule real/sub", "in": "submodule real/sub", "beside": ""} {
		if e := entry(t, r, "Application/argocd/"+name); (want == "") != (e.Why == "") || !strings.Contains(e.Why, want) {
			t.Errorf("%s: %q", name, e.Why)
		}
	}
	if e := entry(t, r, "Submodule/apps/more"); len(e.Notes) != 1 {
		t.Errorf("the one below --path: %v", e)
	}
}

// An image that says nothing new is refused, as kustomize does.
func TestAnImageWithNothingNewIsRefused(t *testing.T) {
	for in, want := range map[string]bool{"nginx": true, "nginx:2": false, "nginx=r/n": false, "nginx@sha256:ab": false} {
		if err := setOn(doc{}, doc{"images": []any{in}}); (err != nil) != want {
			t.Errorf("%s: %v", in, err)
		}
	}
}
