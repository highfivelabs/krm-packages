// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const here = "https://git.example.com/acme/deploy.git"

// checkout is a repository of these files at one commit.
func checkout(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		at := filepath.Join(dir, name)
		must(t, os.MkdirAll(filepath.Dir(at), 0o755))
		if to, link := strings.CutPrefix(text, "link:"); link {
			must(t, os.Symlink(to, at))
			continue
		}
		must(t, os.WriteFile(at, []byte(text), 0o644))
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-qm", "x"}} {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	return dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func application(name, namespace, source string) string {
	return "apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: " + name + ", namespace: argocd}\nspec:\n  project: default\n  destination: {server: https://kubernetes.default.svc, namespace: " + namespace + "}\n  source: " + source + "\n"
}

func at(path string) string { return "{repoURL: " + here + ", path: " + path + "}" }

const deployment = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web}\nspec: {replicas: 1}\n"

func importing(t *testing.T, files map[string]string, change func(*Options)) *Result {
	t.Helper()
	opt := Options{Repo: checkout(t, files), URL: here, Path: "apps", Team: "shop", Version: "0.1.0"}
	if change != nil {
		change(&opt)
	}
	r, err := Import(opt)
	must(t, err)
	return r
}

func the(t *testing.T, docs []doc, kind, name string) doc {
	t.Helper()
	for _, d := range docs {
		if d["kind"] == kind && nameOf(d) == name {
			return asDoc(d["spec"])
		}
	}
	t.Fatalf("no %s %s", kind, name)
	return nil
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

func entry(t *testing.T, r *Result, object string) Entry {
	t.Helper()
	i := slices.IndexFunc(r.Ledger, func(e Entry) bool { return e.Object == object })
	if i < 0 {
		t.Fatalf("no %s in %v", object, r.Ledger)
	}
	return r.Ledger[i]
}

// An app of apps is one StackTemplate, each of its Applications a Component. A
// chart stays a chart at its commit, with its values laid over each other as
// Argo CD does and its release name; what may be a password is in no document.
func TestAnAppOfAppsIsOneStackTemplate(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/shop.yaml":                   application("shop", "argocd", at("shop")),
		"shop/checkout.yaml":               application("checkout", "shop", "{repoURL: "+here+", path: charts/checkout, helm: {releaseName: co, valueFiles: [prod.yaml], values: \"replicas: 3\\nurl: postgres://a:hunter2@db/x\\n\", parameters: [{name: image.tag, value: \"1.10\"}, {name: 'on\\.top', value: \"7\"}]}}"),
		"shop/orders.yaml":                 application("orders", "shop", at("orders")),
		"charts/checkout/Chart.yaml":       "apiVersion: v2\nname: checkout\nversion: 2.3.1\n",
		"charts/checkout/values.yaml":      "replicas: 1\n",
		"charts/checkout/prod.yaml":        "replicas: 2\nmemory: 256Mi\ndb: {password: hunter2, existingSecret: db}\n",
		"charts/checkout/templates/d.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\ndata: {x: \"{{ .Values.replicas }}\"}\n",
		"orders/web.yaml":                  deployment,
	}, nil)
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left: %v", left)
	}
	same(t, "components", dig(the(t, r.Catalog, "StackTemplate", "shop"), "components"), doc{
		"checkout": doc{"package": doc{"name": "checkout", "version": "2.3.1"}}, "orders": doc{"package": doc{"name": "orders", "version": "0.1.0"}},
	})
	chart := the(t, r.Catalog, "Package", "checkout")
	same(t, "engine", chart["engine"], "helm")
	same(t, "path", dig(chart, "source", "path"), "charts/checkout")
	same(t, "commit", len(str(dig(chart, "source", "commit"))), 40)
	same(t, "a folder's engine", the(t, r.Catalog, "Package", "orders")["engine"], "manifests")
	shop := the(t, r.Record, "StackInstance", "shop")
	same(t, "adopt", shop["adopt"], true)
	same(t, "checkout", dig(shop, "components", "checkout"), doc{
		"namespace": "shop", "releaseName": "co",
		"inputs": doc{"replicas": int64(3), "memory": "256Mi", "db": doc{"existingSecret": "db"}, "image": doc{"tag": "1.10"}, "on.top": int64(7)},
	})
	i := slices.IndexFunc(r.Record, func(d doc) bool { return nameOf(d) == "shop" })
	same(t, "marks", dig(r.Record[i], "metadata", "annotations", sensitiveMark), "spec.components.checkout.inputs.db.password,spec.components.checkout.inputs.url")
	if all := fmt.Sprint(r); strings.Contains(all, "hunter2") {
		t.Error("the password is in the import")
	}
	same(t, "namespaces", dig(the(t, r.Prereqs, "Environment", "in-cluster"), "clusters", "in-cluster", "namespaces"), []any{"shop"})
	same(t, "Cluster", the(t, r.Prereqs, "Cluster", "in-cluster"), doc{"clusterWideOwner": "shop"})
	same(t, "from", entry(t, r, "Application/argocd/orders").From, "Application/argocd/shop")
}

const set = "apiVersion: argoproj.io/v1alpha1\nkind: ApplicationSet\nmetadata: {name: addons, namespace: argocd}\nspec:\n"

// An ApplicationSet is one StackTemplate where each cluster gets the same, with
// a StackInstance for each cluster, in both syntaxes of a template.
func TestAnApplicationSetIsAStackInstanceForEachCluster(t *testing.T) {
	clusters := []Cluster{{Name: "dev", Server: "https://dev", Labels: map[string]string{"tier": "low"}}, {Name: "live", Server: "https://live", Labels: map[string]string{"tier": "high"}}, {Name: "old", Server: "https://old"}}
	for syntax, text := range map[string]string{
		"fast": set + "  generators: [{matrix: {generators: [{git: {repoURL: " + here + ", directories: [{path: addons/*}, {path: addons/skip, exclude: true}]}}, {clusters: {selector: {matchExpressions: [{key: tier, operator: Exists}]}}}]}}]\n  template: {metadata: {name: '{{path.basename}}-{{name}}'}, spec: {destination: {server: '{{server}}', namespace: '{{path[1]}}'}, source: {repoURL: " + here + ", path: '{{path}}'}}}\n",
		"go":   set + "  goTemplate: true\n  goTemplateOptions: [missingkey=error]\n  generators: [{matrix: {generators: [{git: {repoURL: " + here + ", directories: [{path: addons/*}, {path: addons/skip, exclude: true}]}}, {clusters: {selector: {matchExpressions: [{key: tier, operator: Exists}]}}}]}}]\n  template: {metadata: {name: '{{.path.basename}}-{{.name}}'}, spec: {destination: {server: '{{.server}}', namespace: '{{index .path.segments 1}}'}, source: {repoURL: " + here + ", path: '{{.path.path | trim}}'}}}\n",
	} {
		t.Run(syntax, func(t *testing.T) {
			r := importing(t, map[string]string{"apps/set.yaml": text, "addons/logs/web.yaml": deployment, "addons/dns/web.yaml": deployment, "addons/skip/web.yaml": deployment}, func(o *Options) { o.Clusters = clusters })
			if left := r.Left(); len(left) > 0 {
				t.Fatalf("left: %v", left)
			}
			same(t, "components", dig(the(t, r.Catalog, "StackTemplate", "addons"), "components"), doc{
				"dns": doc{"package": doc{"name": "dns", "version": "0.1.0"}}, "logs": doc{"package": doc{"name": "logs", "version": "0.1.0"}},
			})
			var scopes []string
			for _, d := range r.Record {
				scopes = append(scopes, str(dig(d, "metadata", "scope"))+"/"+nameOf(d))
			}
			slices.Sort(scopes)
			same(t, "StackInstances", scopes, []string{"shop/dev/addons", "shop/live/addons"})
			same(t, "documents of the catalog", len(r.Catalog), 3)
			same(t, "namespace", dig(the(t, r.Record, "StackInstance", "addons"), "components", "dns", "namespace"), "dns")
		})
	}
}

// The files a git generator finds give their fields, and two Applications of
// one source in one Environment are two StackInstances.
func TestFilesOfAGeneratorGiveItsParameters(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/set.yaml":      set + "  generators: [{git: {repoURL: " + here + ", files: [{path: 'envs/**/config.json'}]}}]\n  template: {metadata: {name: 'web-{{env.name}}'}, spec: {destination: {name: in-cluster, namespace: 'web-{{env.name}}'}, source: {repoURL: " + here + ", path: chart, helm: {valuesObject: {size: '{{size}}', from: '{{path.basename}}'}}}}}\n",
		"envs/a/config.json": `{"env": {"name": "dev"}, "size": 2}`, "envs/b/c/config.json": `{"env": {"name": "live"}, "size": 5}`,
		"chart/Chart.yaml": "apiVersion: v2\nname: web\nversion: 1.0.0\n", "chart/templates/d.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n",
	}, nil)
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left: %v", left)
	}
	same(t, "documents of the catalog", len(r.Catalog), 2)
	same(t, "dev", dig(the(t, r.Record, "StackInstance", "addons-web-dev"), "components", "addons", "inputs"), doc{"size": "2", "from": "a"})
	same(t, "live", dig(the(t, r.Record, "StackInstance", "addons-web-live"), "components", "addons", "inputs"), doc{"size": "5", "from": "c"})
}

// Where a folder can't be read from Git as it is, Bundt keeps what it gives:
// without a Secret's values, a connection's password and Argo CD's hooks, and
// with a text that holds ${ written so that it comes back.
func TestWhatBundtKeepsHoldsNoSecret(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("reports", "r", at("reports")),
		"reports/a.yaml": "apiVersion: v1\nkind: Secret\nmetadata: {name: db}\ntype: Opaque\nstringData: {password: hunter2}\n---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: conf}\ndata: {url: 'postgres://a:hunter2@db', shell: '${HOME}'}\n" +
			"---\napiVersion: batch/v1\nkind: Job\nmetadata: {name: migrate, annotations: {argocd.argoproj.io/hook: PreSync}}\n",
	}, nil)
	files := r.Packages["reports@0.1.0"]
	same(t, "source", the(t, r.Catalog, "Package", "reports")["source"], doc{"stored": true})
	same(t, "files", len(files), 2)
	all := fmt.Sprint(files)
	for _, not := range []string{"hunter2", "aHVudGVyMg", "migrate", "shell: ${HOME}", "stringData"} {
		if strings.Contains(all, not) {
			t.Errorf("the files hold %s: %s", not, all)
		}
	}
	for _, has := range []string{"type: Opaque", "hfl.dev/sensitive-fields: data.url", `${"${HOME}"}`} {
		if !strings.Contains(all, has) {
			t.Errorf("the files lack %s: %s", has, all)
		}
	}
	if n := entry(t, r, "Application/argocd/reports").Notes; len(n) != 3 {
		t.Errorf("it says %v", n)
	}
}

// Bundt runs kustomize on a folder that stands alone; an overlay on a folder
// beside it, or one the Application changes, is kept as what it gives.
func TestAnOverlayIsKeptAsWhatItGives(t *testing.T) {
	const overlay = "resources: [../../base]\nnamePrefix: live-\n"
	r := importing(t, map[string]string{
		"apps/a.yaml":             application("base", "a", at("base")) + "---\n" + application("live", "b", at("overlays/live")) + "---\n" + application("pinned", "c", "{repoURL: "+here+", path: base, kustomize: {images: ['nginx=registry.example.com/nginx:1.2@sha256:ab'], nameSuffix: -x}}"),
		"base/kustomization.yaml": "resources: [web.yaml]\n", "overlays/live/kustomization.yaml": overlay,
		"base/web.yaml": "apiVersion: v1\nkind: Pod\nmetadata: {name: web}\nspec: {containers: [{name: a, image: nginx}]}\n",
	}, nil)
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left: %v", left)
	}
	same(t, "alone", the(t, r.Catalog, "Package", "base")["engine"], "kustomize")
	if text := fmt.Sprint(r.Packages["live@0.1.0"]); !strings.Contains(text, "name: live-web") {
		t.Errorf("the overlay gives %s", text)
	}
	if text := fmt.Sprint(r.Packages["base-2@0.1.0"]); !strings.Contains(text, "name: web-x") || !strings.Contains(text, "image: registry.example.com/nginx:1.2@sha256:ab") {
		t.Errorf("the Application's own settings give %s", text)
	}
}

// What gtfo can't convert it names, with why, and converts the rest.
func TestWhatIsNotConvertedIsNamed(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.yaml")
	must(t, os.WriteFile(outside, []byte(deployment), 0o644))
	in := func(name, source string) string { return application(name, name, source) + "---\n" }
	r := importing(t, map[string]string{
		"apps/a.yaml": in("ok", at("ok")) + in("plugin", "{repoURL: "+here+", path: ok, plugin: {}}") + in("elsewhere", "{repoURL: 'https://git.example.com/other', path: x}") +
			in("registry", "{repoURL: 'https://charts.example.com', chart: redis, targetRevision: 1.2.3}") + in("pinned", "{repoURL: registry.example.com/charts, chart: redis, targetRevision: 1.2.3}") +
			in("gone", at("nowhere")) + in("out", at("../..")) + in("linked", at("linked")) + in("revision", "{repoURL: "+here+", path: ok, targetRevision: v9}") +
			in("fetches", at("fetches")) + in("depends", at("depends")) + in("listed", "{repoURL: "+here+", path: chart, helm: {valuesObject: {urls: ['amqp://a:b@c']}}}") +
			strings.Replace(in("unknown", at("ok")), "https://kubernetes.default.svc", "https://10.0.0.1", 1) +
			"apiVersion: argoproj.io/v1alpha1\nkind: AppProject\nmetadata: {name: limits}\n",
		"apps/b.yaml":                in("ok", at("ok")),
		"apps/set.yaml":              strings.Replace(set, "addons", "pulls", 1) + "  generators: [{pullRequest: {}}]\n",
		"apps/set2.yaml":             strings.Replace(set, "addons", "typo", 1) + "  generators: [{list: {elements: [{a: b}]}}]\n  template: {metadata: {name: 'x-{{c}}'}, spec: {source: " + at("ok") + "}}\n",
		"ok/web.yaml":                deployment,
		"linked/web.yaml":            "link:" + outside,
		"fetches/kustomization.yaml": "resources: ['https://example.com/x.yaml']\n",
		"depends/Chart.yaml":         "apiVersion: v2\nname: d\nversion: 1.0.0\ndependencies: [{name: redis, version: 1.0.0, repository: 'https://x'}]\n",
		"chart/Chart.yaml":           "apiVersion: v2\nname: c\nversion: 1.0.0\n",
	}, func(o *Options) {
		o.Charts = map[string]string{"registry.example.com/charts/redis@1.2.3": "registry.example.com/charts/redis@sha256:" + strings.Repeat("a", 64)}
	})
	for object, why := range map[string]string{
		"Application/argocd/plugin": "plugin", "Application/argocd/elsewhere": "--checkout", "Application/argocd/registry": "--chart", "Application/argocd/gone": "no nowhere",
		"Application/argocd/out": "leads out", "Application/argocd/linked": "no object", "Application/argocd/revision": "v9", "Application/argocd/fetches": "fetches https://example.com/x.yaml",
		"Application/argocd/depends": "charts/", "Application/argocd/listed": "item 0", "Application/argocd/unknown": "--environment", "AppProject/limits": "Policies",
		"ApplicationSet/argocd/pulls": "pullRequest", "ApplicationSet/argocd/typo": "uses c",
	} {
		if e := entry(t, r, object); !strings.Contains(e.Why, why) || len(e.Component) > 0 {
			t.Errorf("%s: %q, with %v; want %q", object, e.Why, e.Component, why)
		}
	}
	same(t, "left", len(r.Left()), 15) // the 14 above, and the second ok
	same(t, "a chart of a registry", dig(the(t, r.Catalog, "Package", "redis"), "source", "digest"), "sha256:"+strings.Repeat("a", 64))
	same(t, "StackInstances", len(r.Record), 2)
}

// The clusters file holds no credential: a field it doesn't know is refused.
func TestTheClustersFileHasNoOtherField(t *testing.T) {
	file := filepath.Join(t.TempDir(), "c.yaml")
	must(t, os.WriteFile(file, []byte("- {name: a, server: b, config: '{\"bearerToken\": \"x\"}'}\n"), 0o600))
	if _, err := ReadClusters(file); err == nil {
		t.Error("a cluster Secret's fields are read")
	}
}

// A checkout is read as its commit holds it: what an attribute would leave out
// of an archive too, and never through a chain of links that leads out of it.
func TestOnlyTheCommitIsRead(t *testing.T) {
	r := &repos{by: map[string]*Repo{}, work: t.TempDir()}
	must(t, r.add("https://me:t0ken@git.example.com/acme/deploy.git", checkout(t, map[string]string{
		".gitattributes": "a.yaml export-ignore\n", "a.yaml": "x: $Format:%H$\n", "deep/er/f": "x",
		"up": "link:deep/er", "deep/er/top": "link:../..", "out": "link:deep/er/top/../x", "in": "link:a.yaml",
	})))
	repo, _, tree, err := r.at("https://git.example.com/acme/deploy", "HEAD")
	must(t, err)
	same(t, "address", repo.URL, "https://git.example.com/acme/deploy.git")
	text, err := os.ReadFile(filepath.Join(tree, "in"))
	must(t, err)
	same(t, "file", string(text), "x: $Format:%H$\n")
	if _, err := os.Lstat(filepath.Join(tree, "out")); err == nil {
		t.Error("a link that leads out is kept")
	}
}

// What may be a credential is taken out of a chart's values and marked, and
// what only names one stays. One that no mark can name is refused.
func TestWhatMayBeACredentialIsTakenOut(t *testing.T) {
	values := func() doc {
		return doc{
			"auth": doc{"password": 12345, "existingSecret": "db", "secretName": "tls", "passwordKey": "db-password", "existingSecretKey": "k"}, "tokenTTL": 3600,
			"secrets": doc{"one": "abc", "name": "app"}, "key": "-----BEGIN RSA PRIVATE KEY-----\nx", "conf": "user = a\npassword = hunter2\n", "ref": "password: ${DB}\n",
			"imagePullSecrets": []any{"registry"}, "env": []any{doc{"name": "MODE", "value": "x"}}, "password": "",
		}
	}
	v := values()
	hidden, err := hide(v)
	must(t, err)
	same(t, "hidden", hidden, []string{"auth.password", "conf", "key", "secrets.one"})
	same(t, "left", v, doc{
		"auth": doc{"existingSecret": "db", "secretName": "tls", "passwordKey": "db-password", "existingSecretKey": "k"}, "tokenTTL": 3600, "secrets": doc{"name": "app"}, "ref": "password: ${DB}\n",
		"imagePullSecrets": []any{"registry"}, "env": []any{doc{"name": "MODE", "value": "x"}}, "password": "",
	})
	for name, more := range map[string]doc{
		"env entry": {"env": []any{doc{"name": "DB_PASSWORD", "value": "hunter2"}}}, "item": {"tokens": []any{"abc"}}, "dotted": {"db.password": "abc"},
	} {
		if _, err := hide(more); err == nil || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Bundt's Environment has each namespace the objects name, and an object with a
// password in its environment is not kept. A base outside the repository, an
// inexact chart version and a hook in a chart are said.
func TestWhatTheObjectsNeedIsSaid(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("far", "a", at("far")) + "---\n" + application("written", "b", at("written")) + "---\n" + application("base", "c", at("base")) + "---\n" +
			application("range", "d", "{repoURL: registry.example.com/x, chart: redis, targetRevision: 1.*}") + "---\n" + application("hooked", "e", at("hooked")),
		"far/web.yaml":            strings.Replace(deployment, "name: web", "name: web, namespace: other", 1),
		"written/web.yaml":        "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, env: [{name: DB_PASSWORD, value: hunter2}, {name: X, value: '${Y}'}]}]}\n",
		"base/kustomization.yaml": "resources: [../../elsewhere]\n",
		"hooked/Chart.yaml":       "apiVersion: v2\nname: hooked\nversion: 1.0.0\n",
		"hooked/templates/j.yaml": "apiVersion: batch/v1\nkind: Job\nmetadata: {name: j, annotations: {argocd.argoproj.io/hook: Sync}}\n",
	}, nil)
	same(t, "namespaces", dig(the(t, r.Prereqs, "Environment", "in-cluster"), "clusters", "in-cluster", "namespaces"), []any{"a", "e", "other"})
	for name, why := range map[string]string{"written": "password written out", "base": "leads out", "range": "more than one"} {
		if e := entry(t, r, "Application/argocd/"+name); !strings.Contains(e.Why, why) || strings.Contains(e.Why, "hunter2") {
			t.Errorf("%s: %q", name, e.Why)
		}
	}
	if n := entry(t, r, "Application/argocd/hooked").Notes; len(n) != 1 || !strings.Contains(n[0], "hook of Argo CD") {
		t.Errorf("the hook: %v", n)
	}
}

// A parameter is read as helm --set reads one.
func TestAParameterIsReadAsHelmReadsIt(t *testing.T) {
	v := doc{"a": doc{"b": []any{"x"}}}
	for name, value := range map[string]string{"a.b[1].c": "1", `x\.y`: "007", "on": "true", "list": "{a,2}"} {
		must(t, setAt(v, name, value, false))
	}
	must(t, setAt(v, "text", "1", true))
	same(t, "values", v, doc{"a": doc{"b": []any{"x", doc{"c": int64(1)}}}, "x.y": "007", "on": true, "list": []any{"a", int64(2)}, "text": "1"})
}

// An Application that its app of apps gives is not read a second time where its
// file is in the folder too, and two charts of one name and version that differ
// are two Packages.
func TestNothingIsReadTwiceOrTakenForAnother(t *testing.T) {
	chart := func(value string) string {
		return "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\ndata: {x: " + value + "}\n"
	}
	const meta = "apiVersion: v2\nname: web\nversion: 1.0.0\n"
	r := importing(t, map[string]string{
		"root.yaml": application("shop", "argocd", at("children")), "children/a.yaml": application("a", "a", at("one")) + "---\n" + application("b", "b", at("two")) + "---\n" + application("c", "c", at("same")),
		"one/Chart.yaml": meta, "one/templates/c.yaml": chart("one"), "two/Chart.yaml": meta, "two/templates/c.yaml": chart("two"), "same/Chart.yaml": meta, "same/templates/c.yaml": chart("one"),
	}, func(o *Options) { o.Path = "." })
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left: %v", left)
	}
	same(t, "StackInstances", len(r.Record), 1)
	same(t, "components", dig(the(t, r.Catalog, "StackTemplate", "shop"), "components"), doc{
		"a": doc{"package": doc{"name": "web", "version": "1.0.0"}}, "b": doc{"package": doc{"name": "web-2", "version": "1.0.0"}}, "c": doc{"package": doc{"name": "web", "version": "1.0.0"}},
	})
}

// A repository can't have gtfo run a command, reach a network or read a file
// that is not in it.
func TestAHostileRepositoryRunsNothing(t *testing.T) {
	reached := make(chan string, 20)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { reached <- r.URL.Path }))
	defer server.Close()
	// Go reaches 127.0.0.1 without a proxy, so what gets as far as a request is seen.
	url := server.URL + "/x.yaml"
	const plain = "kind: ConfigMap\napiVersion: v1\nmetadata: {name: c}\n"
	files, apps := map[string]string{"plain/c.yaml": plain, "chart/Chart.yaml": "apiVersion: v2\nname: c\nversion: 1.0.0\n", "chart/templates/c.yaml": plain, "chart/values.schema.json": `{"$ref": "` + url + `"}`}, ""
	why := map[string]string{"flag": "release name", "output": "release name", "patched": "fetches", "schema": ""}
	apps += application("flag", "a", "{repoURL: "+here+", path: chart, helm: {releaseName: '--post-renderer=sh'}}") + "---\n" + application("output", "a", "{repoURL: "+here+", path: chart, helm: {releaseName: --output-dir=/tmp/x}}") +
		"---\n" + application("schema", "a", at("chart")) + "---\n" + application("patched", "a", "{repoURL: "+here+", path: k0, kustomize: {patches: [{path: '"+url+"'}]}}")
	files["k0/kustomization.yaml"], files["k0/c.yaml"] = "resources: [c.yaml]\n", plain
	for i, text := range []string{
		"patches: [{path: '" + url + "'}]", "configMapGenerator: [{name: a, files: ['a=" + url + "']}]", "configMapGenerator: [{name: a, envs: ['" + url + "']}]", "openapi: {path: '" + url + "'}",
		"Resources: ['" + url + "']", "resources: ['" + strings.Replace(url, "http", "HTTP", 1) + "']", "resources: ['file:///tmp/x?ref=main']", "patches: [{Path: '" + url + "'}]", "transformers: [t.yaml]", "resources: ['git@example.com:a/b']",
	} {
		name := fmt.Sprintf("k%d", i+1)
		files[name+"/kustomization.yaml"] = text + "\n"
		apps += "---\n" + application(name, "a", at(name))
		why[name] = "its kustomization"
	}
	files["apps/a.yaml"] = apps
	r := importing(t, files, nil)
	for name, want := range why {
		if e := entry(t, r, "Application/argocd/"+name); (want == "") != (e.Why == "") || !strings.Contains(e.Why, want) {
			t.Errorf("%s: %q, want %q", name, e.Why, want)
		}
	}
	select {
	case p := <-reached:
		t.Errorf("something fetched %s", p)
	default:
	}
}

// No password reaches a document, a file, the ledger or an error, however its
// text is laid out.
func TestNoPasswordIsInAnyOutput(t *testing.T) {
	const leaked = "hunter2"
	chart := func(name, values string) string {
		return application(name, "a", "{repoURL: "+here+", path: chart, helm: {valuesObject: "+values+"}}") + "---\n"
	}
	object := func(text string) string {
		return text + "\n---\n" + "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: keep}\ndata: {a: '${B}'}\n"
	}
	files := map[string]string{
		"chart/Chart.yaml": "apiVersion: v2\nname: c\nversion: 1.0.0\n", "chart/templates/c.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n",
		"numbered/a.yaml":         object("apiVersion: v1\nkind: Secret\nmetadata: {name: s}\nstringData: {1: x, password: hunter2}"),
		"applied/a.yaml":          object("apiVersion: v1\nkind: Secret\nmetadata: {name: s, annotations: {kubectl.kubernetes.io/last-applied-configuration: '{\"stringData\":{\"x\":\"hunter2\"}}'}}"),
		"listed/a.yaml":           object("apiVersion: v1\nkind: List\nitems: [{apiVersion: v1, kind: List, items: [{apiVersion: v1, kind: Secret, metadata: {name: s}, stringData: {a: hunter2}}]}]"),
		"args/a.yaml":             object("apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, args: ['--password=hunter2']}]}"),
		"pair/a.yaml":             object("apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: a, args: ['--password', hunter2]}]}"),
		"custom/a.yaml":           object("apiVersion: db.example.com/v1\nkind: User\nmetadata: {name: u}\nspec: {password: hunter2}"),
		"base/kustomization.yaml": "resources: ['https://me:hunter2@example.com/x']\n", "literal/kustomization.yaml": "secretGenerator: [{name: a, literals: [hunter2]}]\n",
		"apps/set.yaml": set + "  goTemplate: true\n  goTemplateOptions: [missingkey=error]\n  generators: [{list: {elements: [{a: b}]}}]\n  template: {metadata: {name: x}, spec: {source: {helm: {values: \"password: hunter2\\nenv: {{.missing}}\"}}}}\n",
	}
	apps := chart("numbers", "{tenants: {1: {password: hunter2}}}") + chart("below", "{adminPassword: {value: hunter2}}") + chart("oneline", `{config: '{"user":"a","password":"hunter2"}'}`) +
		chart("semicolon", "{dsn: 'Server=a;Password=hunter2'}") + chart("export", "{script: 'export DB_PASSWORD=hunter2'}") + chart("list", "{token: [hunter2]}") +
		application("nomap", "a", "{repoURL: "+here+", path: chart, helm: {values: hunter2}}") + "---\n" +
		application("address", "a", "{repoURL: 'HTTPS://me:hunter2@charts.example.com', chart: c, targetRevision: 1.0.0}") + "---\n" + application("query", "a", "{repoURL: 'https://git.example.com/x?private_token=hunter2', path: x}") + "---\n" +
		application("schemeless", "a", "{repoURL: 'me:hunter2@charts.example.com/x', chart: c, targetRevision: 1.0.0}") + "---\n"
	files["fails/Chart.yaml"], files["fails/templates/c.yaml"] = files["chart/Chart.yaml"], "{{ fail \"the key is hunter2\" }}"
	for _, name := range []string{"numbered", "applied", "listed", "args", "pair", "custom", "base", "literal", "fails"} {
		apps += application(name, "a", at(name)) + "---\n"
	}
	files["apps/a.yaml"] = apps
	r := importing(t, files, nil)
	out := filepath.Join(t.TempDir(), "out")
	must(t, r.Write(out))
	must(t, filepath.WalkDir(out, func(p string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		for line := range strings.Lines(string(b)) {
			if strings.Contains(line, leaked) {
				t.Errorf("%s: %s", strings.TrimPrefix(p, out), line)
			}
		}
		return err
	}))
	if notes := strings.Join(entry(t, r, "Application/argocd/below").Notes, " "); !strings.Contains(notes, "adminPassword") {
		t.Errorf("what is left out is not said: %q", notes)
	}
	for _, name := range []string{"numbered", "applied", "listed", "numbers", "below", "oneline", "semicolon", "export"} {
		if e := entry(t, r, "Application/argocd/"+name); e.Why != "" {
			t.Errorf("%s is left out: %s", name, e.Why)
		}
	}
}

// Values, images and files are those that Argo CD would use.
func TestValuesAreThoseThatArgoCDUses(t *testing.T) {
	const chart, config = "apiVersion: v2\nname: c\nversion: 1.0.0\n", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"
	const pod = "apiVersion: v1\nkind: Pod\nmetadata: {name: web}\nspec: {containers: [{name: a, image: nginx}]}\n"
	r := importing(t, map[string]string{
		"apps/a.yaml": application("old", "a", "{repoURL: "+here+", path: chart, helm: {valueFiles: [v.yaml]}}") + "---\n" + application("both", "a", "{repoURL: "+here+", path: chart, helm: {values: 'a: 1', valuesObject: {b: 2}}}") + "---\n" +
			application("over", "a", at("updated")) + "---\n" + application("edited", "a", "{repoURL: "+here+", path: k, kustomize: {namePrefix: eu-, images: ['nginx=reg/nginx:2']}}") + "---\n" +
			application("globs", "a", "{repoURL: "+here+", path: deep, directory: {recurse: true, include: '*.{yaml,yml}', exclude: '*secret*'}}") + "---\n" + application("plain", "a", "{repoURL: "+here+", path: k, directory: {recurse: true, exclude: 'kustomization.yaml'}}") + "---\n" +
			application("build", "a", "{repoURL: "+here+", path: chart, helm: {parameters: [{name: tag, value: $ARGOCD_APP_REVISION}]}}") + "---\n" + application("space", "a", "{repoURL: "+here+", path: chart, helm: {namespace: other}}") + "---\n" +
			"apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: lent, namespace: argocd}\nspec: {destination: {name: in-cluster, namespace: a}, sources: [{repoURL: " + here + ", ref: v}, {repoURL: " + here + ", path: chart, helm: {valueFiles: [$v/shared/x.yaml, gone.yaml], ignoreMissingValueFiles: true}}]}\n---\n" +
			application("gone", "a", "{repoURL: "+here+", path: chart, helm: {valueFiles: [gone.yaml]}}"),
		"shared/x.yaml": "lent: 1\n", "chart/Chart.yaml": chart, "chart/templates/c.yaml": config, "chart/v.yaml": "enabled: no\ntag: 2024-06-01\nsize: 1000000\n",
		"updated/Chart.yaml": chart, "updated/templates/c.yaml": config + "data: {x: y}\n", "updated/.argocd-source-over.yaml": "helm: {parameters: [{name: image.tag, value: v7}]}\n",
		"k/kustomization.yaml": "resources: [p.yaml]\nnamePrefix: dev-\nimages: [{name: nginx, newName: reg/nginx, newTag: '1'}]\n", "k/p.yaml": pod,
		"deep/a.yml": config, "deep/x/b.yaml": strings.Replace(config, "name: c", "name: b", 1), "deep/x/secret.yaml": strings.Replace(config, "name: c", "name: s", 1), "deep/skip.yaml": "# +argocd:skip-file-rendering\n" + strings.Replace(config, "name: c", "name: k", 1),
		"deep/never.yaml": strings.Replace(config, "name: c", "name: n, annotations: {argocd.argoproj.io/hook: Skip}", 1),
	}, nil)
	inputs := func(name string) any {
		return dig(the(t, r.Record, "StackInstance", name), "components", name, "inputs")
	}
	same(t, "YAML 1.1", inputs("old"), doc{"enabled": false, "tag": "2024-06-01", "size": int64(1000000)})
	same(t, "valuesObject alone", inputs("both"), doc{"b": int64(2)})
	same(t, "Image Updater's file", inputs("over"), doc{"image": doc{"tag": "v7"}})
	same(t, "a value file of another source", inputs("lent"), doc{"lent": int64(1)})
	text := func(name string) string { return fmt.Sprint(r.Packages[name+"@0.1.0"]) }
	if got := text("k"); !strings.Contains(got, "name: eu-web") || !strings.Contains(got, "image: reg/nginx:2") {
		t.Errorf("the edited kustomization gives %s", got)
	}
	if got := text("deep"); !strings.Contains(got, "name: c") || !strings.Contains(got, "name: b") || strings.Contains(got, "name: s") || strings.Contains(got, "name: k") || strings.Contains(got, "name: n") {
		t.Errorf("the folder gives %s", got)
	}
	if got := text("k-2"); !strings.Contains(got, "image: nginx\n") {
		t.Errorf("the plain folder gives %s", got)
	}
	for name, why := range map[string]string{"build": "$ARGOCD_", "space": "namespace other", "gone": "no chart/gone.yaml"} {
		if e := entry(t, r, "Application/argocd/"+name); !strings.Contains(e.Why, why) {
			t.Errorf("%s: %q", name, e.Why)
		}
	}
}

// Two that would become one are named, not merged or dropped, and none is taken
// over twice.
func TestNoTwoBecomeOne(t *testing.T) {
	to := func(server, text string) string {
		return strings.Replace(text, "https://kubernetes.default.svc", server, 1)
	}
	bare := func(text string) string { return strings.Replace(text, ", namespace: argocd}", "}", 1) }
	const arn = "arn:aws:eks:eu-west-1:111122223333:cluster/payments-production-eu-"
	r := importing(t, map[string]string{
		"apps/one.yaml": to("https://east", application("one", "argocd", at("c1"))), "apps/two.yaml": application("two", "argocd", at("c2")),
		"c1/web.yaml": application("web", "a", at("ok")), "c2/web.yaml": application("web", "b", at("ok")),
		"apps/self/self.yaml": application("self", "elsewhere", at("apps/self")), "apps/self/child.yaml": bare(application("child", "c", at("ok"))),
		"apps/x.yaml":   to("https://a1", application("x1", "x", at("ok"))) + "---\n" + to("https://a2", application("x2", "x", at("ok"))) + "---\n" + to("https://b1", application("y1", "x", at("ok"))) + "---\n" + to("https://b2", application("y2", "x", at("ok"))),
		"apps/set.yaml": set + "  generators: [{list: {elements: [{app: two}]}}]\n  template: {metadata: {name: '{{app}}'}, spec: {source: " + at("ok") + "}}\n",
		"ok/web.yaml":   deployment,
	}, func(o *Options) {
		o.Clusters = []Cluster{{Name: "east", Server: "https://east"}, {Name: arn + "1", Server: "https://a1"}, {Name: arn + "2", Server: "https://a2"}, {Name: "b_1", Server: "https://b1"}, {Name: "b-1", Server: "https://b2"}}
	})
	var where []string
	for _, d := range r.Record {
		where = append(where, str(dig(d, "metadata", "scope"))+"/"+nameOf(d))
	}
	slices.Sort(where)
	same(t, "StackInstances", where, []string{"shop/b-1/y1", "shop/east/one", "shop/in-cluster/self"})
	count := map[string]int{}
	for _, e := range r.Ledger {
		if e.Why != "" {
			count[e.Object+": "+e.Why[:11]]++
		}
	}
	same(t, "left out", count, map[string]int{
		"Application/argocd/web: another App": 1, "Application/argocd/two: another App": 1, "Application/argocd/x1: the name of": 1, "Application/argocd/x2: the name of": 1, "Application/argocd/y2: its destina": 1,
	})
}

// A chart that gives Applications is not converted without a password it may
// hand on, and two charts that differ only by what a link gives stay two.
func TestAChartIsNotConvertedWithoutWhatItLacks(t *testing.T) {
	const meta, child = "apiVersion: v2\nname: web\nversion: 1.0.0\n", "apiVersion: argoproj.io/v1alpha1\nkind: Application\nmetadata: {name: child}\nspec: {source: {}}\n"
	r := importing(t, map[string]string{
		"apps/a.yaml":       application("parent", "a", "{repoURL: "+here+", path: parent, helm: {valuesObject: {dbPassword: x}}}") + "---\n" + application("a", "a", at("one")) + "---\n" + application("b", "b", at("two")),
		"parent/Chart.yaml": strings.Replace(meta, "web", "parent", 1), "parent/templates/a.yaml": child,
		"one/Chart.yaml": meta, "one/templates": "link:../t1", "two/Chart.yaml": meta, "two/templates": "link:../t2",
		"t1/c.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c1}\n", "t2/c.yaml": "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c2}\n",
	}, nil)
	if e := entry(t, r, "Application/argocd/parent"); !strings.Contains(e.Why, "dbPassword") {
		t.Errorf("the parent: %q", e.Why)
	}
	same(t, "a", entry(t, r, "Application/argocd/a").Package, []string{"web@1.0.0"})
	same(t, "b", entry(t, r, "Application/argocd/b").Package, []string{"web-2@1.0.0"})
}

// Generators give what Argo CD's do: the files that git ls-files gives, values
// of their own, and what a selector keeps.
func TestWhatGeneratorsGive(t *testing.T) {
	dir := checkout(t, map[string]string{"envs/a/c.json": `{"n": 1000000, "s": "x"}`, "envs/b/deep/c.json": `{"s": "y"}`, "envs/.h/c.json": `{"s": "z"}`, "envs/c.json": `{"s": "top"}`, "My_App/f": "x"})
	r := &repos{by: map[string]*Repo{}, work: t.TempDir()}
	must(t, r.add(here, dir))
	clusters := []Cluster{{Name: "Dev_1", Server: "s1", Labels: map[string]string{"t": "a"}}, {Name: "p", Server: "s2"}}
	for text, want := range map[string]struct {
		golang bool
		give   string
		out    []string
	}{
		"{git: {repoURL: " + here + ", files: [{path: 'envs/*/c.json'}]}}":                                                                                                                 {false, "{{path}}-{{s}}", []string{"envs/.h-z", "envs/a-x", "envs/b/deep-y"}},
		"{git: {repoURL: " + here + ", files: [{path: 'envs/**/c.json'}, {path: envs/b, exclude: true}]}}":                                                                                 {false, "{{path[1]}}", []string{".h", "a"}},
		"{git: {repoURL: " + here + ", files: [{path: envs/a}], pathParamPrefix: in, values: {v: '{{in.path.basename}}'}}}":                                                                {false, "{{values.v}}-{{n}}-{{in.path.filename}}", []string{"a-1e+06-c.json"}},
		"{git: {repoURL: " + here + ", directories: [{path: '*'}, {path: envs, exclude: true}]}}":                                                                                          {false, "{{path.basename}}-{{path.basenameNormalized}}", []string{"My_App-my-app"}},
		"{clusters: {selector: {matchLabels: {t: a}}, values: {who: '{{name}}'}}}":                                                                                                         {false, "{{nameNormalized}}-{{values.who}}", []string{"dev-1-Dev_1"}},
		"{list: {elements: [{e: a}, {e: b}]}, selector: {matchLabels: {e: b}}}":                                                                                                            {false, "{{e}}", []string{"b"}},
		"{matrix: {generators: [{list: {elements: [{e: a}]}}, {clusters: {values: {who: '{{name}}-{{e}}'}}}]}, selector: {matchExpressions: [{key: name, operator: NotIn, values: [p]}]}}": {false, "{{values.who}}", []string{"Dev_1-a"}},
		"{matrix: {generators: [{list: {elements: [{e: a, x: 1}]}}, {list: {elements: [{e: b}]}}]}}":                                                                                       {true, "{{.e}}{{.x}}", []string{"a1"}},
		"{list: {elements: [{e: a}]}}": {true, "{{env \"HOME\"}}", nil},
	} {
		v, err := decode([]byte(text))
		must(t, err)
		g := generator{repos: r, clusters: clusters, golang: want.golang}
		sets, err := g.params(asDoc(v), nil)
		must(t, err)
		var out []string
		for _, one := range sets {
			if s, err := g.fill(want.give, one); err == nil {
				out = append(out, str(s))
			}
		}
		slices.Sort(out)
		same(t, text, out, want.out)
	}
}

// What has no counterpart is noted, too many apps of apps in one another are
// refused, and two Applications of one source and namespace stay two.
func TestWhatIsNotCarriedIsNoted(t *testing.T) {
	files := map[string]string{
		"apps/a.yaml": strings.Replace(application("noted", "a", at("ok")), "metadata: {name: noted,", "metadata: {name: noted, annotations: {argocd.argoproj.io/sync-wave: '3'},", 1) +
			"  ignoreDifferences: [{kind: Deployment}]\n  syncPolicy: {syncOptions: [Replace=true, CreateNamespace=true], managedNamespaceMetadata: {labels: {a: b}}}\n",
		"apps/pair.yaml": application("pair", "argocd", at("pair")), "pair/a.yaml": application("p1", "n", at("ok")) + "---\n" + application("p2", "n", at("ok")),
		"apps/deep.yaml": application("d0", "argocd", at("d0")), "ok/web.yaml": strings.Replace(deployment, "name: web", "name: web, annotations: {argocd.argoproj.io/sync-wave: '1'}", 1), "d6/web.yaml": deployment,
	}
	for i := range 6 {
		files[fmt.Sprintf("d%d/a.yaml", i)] = application(fmt.Sprintf("d%d", i+1), "argocd", at(fmt.Sprintf("d%d", i+1)))
	}
	r := importing(t, files, nil)
	notes := strings.Join(entry(t, r, "Application/argocd/noted").Notes, "\n")
	for _, want := range []string{"ignoreDifferences", "sync wave 3", "Replace=true", "its namespace", "sync waves of Deployment/web"} {
		if !strings.Contains(notes, want) {
			t.Errorf("%q is not in %s", want, notes)
		}
	}
	if strings.Contains(notes, "CreateNamespace") {
		t.Errorf("Bundt does that: %s", notes)
	}
	same(t, "p1", entry(t, r, "Application/argocd/p1").Component, []string{"shop/in-cluster/pair-p1/pair"})
	same(t, "p2", entry(t, r, "Application/argocd/p2").Component, []string{"shop/in-cluster/pair-p2/pair"})
	if e := entry(t, r, "Application/argocd/d5"); !strings.Contains(e.Why, "more than 5") {
		t.Errorf("the depth: %+v", e)
	}
}

// A branch is the remote's where the checkout knows it, since Bundt fetches
// that one, and a commit it lacks files of is refused, not fetched.
func TestTheCommitIsTheOneBundtFetches(t *testing.T) {
	from := checkout(t, map[string]string{"a": "1"})
	run := func(dir string, args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s", args, out)
		}
	}
	run(from, "branch", "-M", "live")
	run(from, "config", "uploadpack.allowFilter", "true")
	dir := filepath.Join(t.TempDir(), "clone")
	run(from, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+from, dir)
	want, err := git(from, "rev-parse", "HEAD")
	must(t, err)
	run(dir, "commit", "-q", "--allow-empty", "-m", "not pushed")
	r := &repos{by: map[string]*Repo{}, work: t.TempDir()}
	must(t, r.add(here, dir))
	_, commit, _, err := r.at(here, "live")
	same(t, "commit", commit, want)
	if err == nil || !strings.Contains(err.Error(), "without --filter") {
		t.Errorf("the missing files: %v", err)
	}
}

// An address in a message has no user, password or query, and neither has any
// other text there a password.
func TestAMessageQuotesNoPassword(t *testing.T) {
	for in, want := range map[string]string{
		"https://me:pw@h/x": "https://h/x", "HTTPS://t0ken@h/x": "HTTPS://h/x", "me:pw@h/x": "h/x", "https://h/x?private_token=pw": "https://h/x",
		"https://me:p@hunter2@h/x": "https://h/x", "https://me:hunt/er2@h/x": "https://h/x", "https://h.example.com:80/x@v1": "https://h.example.com:80/x@v1",
		"git@h:a/b": "git@h:a/b", "ssh://git@h/a": "ssh://git@h/a", "ssh://git:pw@h/a": "ssh://h/a", "h/x": "h/x",
	} {
		same(t, in, bare(in), want)
	}
	same(t, "a sentence", scrubbed("it is at https://me:pw@h/x and me:pw@h/y, with password: hunter2"), "it is at https://h/x and h/y, with (left out)")
	const remedy = "give it with --environment https://unknown=ENVIRONMENT@CLUSTER"
	const chart = "give it with --chart https://charts.example.com/redis@1.2.3=REPOSITORY@sha256:DIGEST, or r.example.com:5000/a@sha256:ab"
	same(t, "the remedies", []string{scrubbed(remedy), scrubbed(chart)}, []string{remedy, chart})
	docs, err := readDocs([]byte("%YAML 1.1\n---\na: 1\n---\nb: 2\n"))
	must(t, err)
	same(t, "a directive", docs, []doc{{"a": int64(1)}, {"b": int64(2)}})
}

// A credential is known by the many names and forms people give one, and what
// only names one, counts them or switches something is left as it is.
func TestTheFormsOfACredential(t *testing.T) {
	const pem = "LS0tLS1CRUdJTiBQUklWQVRFIEtFWS0tLS0tCmh1bnRlcjIK"
	for _, text := range []string{
		"smtp: {pass: hunter2}", "dbPwd: hunter2", "passphrase: hunter2", "passwordKey: hunter2", "signingKey: hunter2", "encryptionKey: hunter2", "accessKey: hunter2", "licenseKey: hunter2",
		"basicAuth: 'admin:hunter2'", "slackWebhookUrl: https://example.com/hunter2", "url: https://hooks.slack.com/services/T0/B0/hunter2", "Authorization: 'Bearer hunter2'", "h: 'Bearer hunter2'",
		"secret: {key: hunter2}", "apiToken: 12345678901", "passwords: {app: 87654321}", "dsn: 'app:hunter2@tcp(db:3306)/x'", "repo: 'https://hunter2@github.com/a/b'", "c: 'AccountName=a;AccountKey=hunter2=='",
		"c: '{\"pass\":\"hunter2\"}'", "c: '{\"auths\":{\"r\":{\"auth\":\"hunter2\"}}}'", "c: requirepass hunter2", "c: machine h login a password hunter2", "c: '<password>hunter2</password>'", "c: 'password: $hunter2'",
		"c: " + pem, "c: \"smtp:\\n  pass: hunter2\\n\"", "c: ghp_hunter2", "u: 'postgres://me:p@hunter2@h/x'", "c: '--db-password=hunter2'",
	} {
		v, err := decode([]byte(text))
		must(t, err)
		if hidden, err := hide(v); err != nil || len(hidden) != 1 {
			t.Errorf("%s: hidden %v, %v", text, hidden, err)
		}
	}
	for _, text := range []string{"env: [{key: DB_PASSWORD, value: hunter2}]", "passwords: [87654321]", "tokens: [hunter2]", "args: [--pass, hunter2]"} {
		v, err := decode([]byte(text))
		must(t, err)
		if _, err := hide(v); err == nil {
			t.Errorf("%s: taken as it is", text)
		}
	}
	for _, text := range []string{
		"extraSecrets: [app-tls]", "env: [{name: MAX_TOKENS, value: '4096'}, {name: OAUTH_TOKEN_ENDPOINT, value: 'https://h/token'}, {name: DISABLE_PASSWORD_LOGIN, value: 'true'}]", "args: [--default-secret=ns/name]",
		"annotations: {nginx.ingress.kubernetes.io/auth-secret: basic-auth, nginx.ingress.kubernetes.io/auth-tls-secret: ns/ca, checksum/secret: 3f2a}", "c: 'use-token: true'", "tokenizer: cl100k_base", "bypass: x", "compass: north",
		"env: [{name: P, value: 'psql --password=$DB_PASSWORD'}, {name: Q, value: 'token=$(TOKEN)'}]", "passwordKey: postgres-password", "db: {password: {name: db, key: password}}", "maxTokens: 4096", "externalSecrets: {enabled: true, refreshInterval: 1h}",
		"affinity: {topologyKey: zone}", "credentials: {username: app}", "secret: {secretName: tls, items: [{key: a, path: b}], defaultMode: 420}", "image: reg.example.com/app@sha256:ab", "token: {ttl: 3600}",
	} {
		v, err := decode([]byte(text))
		must(t, err)
		if hidden, err := hide(v); err != nil || len(hidden) > 0 {
			t.Errorf("%s: hidden %v, %v", text, hidden, err)
		}
	}
	for text, want := range map[string]bool{
		"{apiVersion: external-secrets.io/v1, kind: ExternalSecret, spec: {data: [{secretKey: password, remoteRef: {key: db}}], target: {template: {data: {password: '{{ .p }}'}}}}}": false,
		"{apiVersion: external-secrets.io/v1, kind: ExternalSecret, spec: {target: {template: {data: {password: hunter2}}}}}":                                                         true,
		"{apiVersion: external-secrets.io/v1, kind: SecretStore, spec: {provider: {fake: {data: [{key: /db/password, value: hunter2}]}}}}":                                            true,
		"{apiVersion: external-secrets.io/v1, kind: ExternalSecret, metadata: {annotations: {note: 'password: hunter2'}}}":                                                            true,
		"{apiVersion: apiextensions.k8s.io/v1, kind: CustomResourceDefinition, spec: {properties: {password: {description: 'a token: it names one'}}}}":                               false,
		"{apiVersion: bitnami.com/v1alpha1, kind: SealedSecret, spec: {encryptedData: {password: AgBy}}}":                                                                             false,
		"{apiVersion: traefik.io/v1alpha1, kind: Middleware, spec: {basicAuth: {secret: authsecret}}}":                                                                                false,
	} {
		v, err := decode([]byte(text))
		must(t, err)
		if got := written(asDoc(v)); (got != "") != want {
			t.Errorf("%s: %q", text, got)
		}
	}
}

// A name can't lead to a file beside the repository, and what a file of the
// folder's own changes is what Argo CD would take from it.
func TestOverridesAreTheRepositorys(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "x.yaml")
	must(t, os.WriteFile(outside, []byte("helm: {valuesObject: {note: outside}}\n"), 0o600))
	const chart, config = "apiVersion: v2\nname: c\nversion: 1.0.0\n", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"
	name := "x/" + strings.Repeat("../", 40) + strings.TrimSuffix(outside[1:], ".yaml")
	r := importing(t, map[string]string{
		"apps/a.yaml": application("'"+name+"'", "a", "{repoURL: "+here+", path: c, helm: {releaseName: rel}}") + "---\n" + strings.Replace(application("web", "a", at("c")), "namespace: argocd}", "namespace: team-a}", 1) + "---\n" +
			application("plug", "a", at("p")) + "---\n" + application("both", "a", at("k")),
		"c/Chart.yaml": chart, "c/templates/c.yaml": config, "c/.argocd-source-x/keep": "", "c/.argocd-source-team-a_web.yaml": "helm: {valuesObject: {tag: v7}}\n",
		"p/Chart.yaml": chart, "p/.argocd-source.yaml": "plugin: {name: x}\n",
		"k/Chart.yaml": chart, "k/templates/c.yaml": config, "k/kustomization.yaml": "resources: [c.yaml]\n", "k/c.yaml": strings.Replace(config, "name: c", "name: k", 1),
	}, nil)
	if e := entry(t, r, "Application/argocd/"+name); !strings.Contains(e.Why, "none that Kubernetes takes") {
		t.Errorf("the hostile name: %q", e.Why)
	}
	if e := entry(t, r, "Application/argocd/plug"); !strings.Contains(e.Why, "plugin") {
		t.Errorf("the plugin: %q", e.Why)
	}
	same(t, "the namespaced file", dig(the(t, r.Record, "StackInstance", "web"), "components", "web", "inputs"), doc{"tag": "v7"})
	for _, d := range r.Catalog {
		if str(d["kind"]) == "Package" && strings.HasPrefix(nameOf(d), "k") {
			same(t, "a kustomization beside a chart", dig(d, "spec", "engine"), "kustomize")
			return
		}
	}
	t.Error("the folder with both has no Package")
}

// An image of an Application replaces the folder's whole entry, but for a star.
func TestAnImageReplacesTheFolders(t *testing.T) {
	had := func() []any { return []any{doc{"name": "nginx", "newName": "reg/nginx", "newTag": "1"}} }
	for in, want := range map[string]doc{
		"nginx:2": {"name": "nginx", "newTag": "2"}, "nginx=other/nginx": {"name": "nginx", "newName": "other/nginx"}, "nginx=*:3": {"name": "nginx", "newName": "reg/nginx", "newTag": "3"},
	} {
		same(t, in, placed(had(), image(in)), []any{want})
	}
	same(t, "a star for nothing", placed(nil, image("nginx=*:3")), []any{doc{"name": "nginx", "newTag": "3"}})
	if err := staysHere([]any{"icon@2x.txt", "a=b/icon@2x.png"}); err != nil {
		t.Errorf("a file's name is taken for a login: %v", err)
	}
	if err := setOn(doc{}, doc{"images": []any{"nginx:$ARGOCD_APP_REVISION"}}); err == nil {
		t.Error("a variable is kept as text")
	}
}

// A file that names no namespace is one with the document an app of apps gives
// only if it says the same, and then it is imported once.
func TestADocumentWithNoNamespaceIsReadOnce(t *testing.T) {
	bare := func(text, in string) string { return strings.Replace(text, ", namespace: argocd}", in+"}", 1) }
	r := importing(t, map[string]string{
		"apps/a.yaml": bare(application("web", "a", at("one")), ", namespace: team-b"), "apps/b.yaml": bare(application("web", "b", at("two")), ""),
		"apps/root.yaml":   bare(application("root", "argo-cd", at("apps/kids")), ", namespace: argo-cd"),
		"apps/kids/s.yaml": strings.Replace(set, ", namespace: argocd", "", 1) + "  generators: [{list: {elements: [{app: one}]}}]\n  template: {metadata: {name: 'k-{{app}}'}, spec: {destination: {server: 'https://kubernetes.default.svc', namespace: k}, source: " + at("one") + "}}\n",
		"apps/kids/c.yaml": bare(application("child", "c", at("two")), ""),
		"one/web.yaml":     deployment, "two/web.yaml": strings.Replace(deployment, "name: web", "name: two", 1),
	}, nil)
	count := map[string]int{}
	for _, d := range r.Record {
		if str(d["kind"]) == "StackInstance" {
			count[nameOf(d)]++
		}
	}
	same(t, "StackInstances", len(count), 4) // both web, root and the set
	for _, e := range r.Ledger {
		if e.Why != "" {
			t.Errorf("%s is left out: %s", e.Object, e.Why)
		}
	}
}

// What gtfo can't have is refused: files of a submodule, a schema that a packed
// chart takes from elsewhere, and a variable of Argo CD's build.
func TestWhatIsNotHereIsRefused(t *testing.T) {
	packed := func(schema string) string {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		w := tar.NewWriter(z)
		for name, text := range map[string]string{"sub/Chart.yaml": "apiVersion: v2\nname: sub\nversion: 1.0.0\n", "sub/values.schema.json": schema} {
			must(t, w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(text))}))
			_, err := w.Write([]byte(text))
			must(t, err)
		}
		must(t, w.Close())
		must(t, z.Close())
		return b.String()
	}
	const chart = "apiVersion: v2\nname: c\nversion: 1.0.0\n"
	files := map[string]string{
		"apps/a.yaml": application("out", "a", at("out")) + "---\n" + application("in", "a", at("in")) + "---\n" + application("bracket", "a", at("'env[eu]/out'")) + "---\n" + application("dollar", "a", "{repoURL: "+here+", path: in, helm: {parameters: [{name: a, value: a$x}]}}") + "---\n" +
			application("signs", "a", "{repoURL: "+here+", path: in, helm: {parameters: [{name: a, value: a$$b}, {name: p, value: 'C:\\dir'}, {name: big, value: '123456789012'}, {name: m, value: '42'}]}}") + "---\n" + application("cycle", "a", "{repoURL: "+here+", path: cyc, helm: {valuesObject: {password: hunter2}}}"),
		"out/Chart.yaml": chart, "out/charts/sub-1.0.0.tgz": packed(`{"properties": {"a": {"$ref": "http://127.0.0.1:1/x"}}}`), "in/Chart.yaml": chart, "in/charts/sub-1.0.0.tgz": packed(`{"$defs": {"a": {}}, "properties": {"a": {"$ref": "#/$defs/a"}}}`),
		"cyc/Chart.yaml": chart, "cyc/l": "link:../y", "y/l": "link:../cyc", "y/a": "x",
	}
	files["env[eu]/out/Chart.yaml"], files["env[eu]/out/charts/sub-1.0.0.tgz"] = chart, files["out/charts/sub-1.0.0.tgz"]
	files["in/templates/c.yaml"] = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n"
	files["cyc/templates/c.yaml"] = files["in/templates/c.yaml"]
	r := importing(t, files, nil)
	for name, want := range map[string]string{"out": "packed chart", "bracket": "packed chart", "in": "", "dollar": "variable", "signs": "", "cycle": ""} {
		if e := entry(t, r, "Application/argocd/"+name); (want == "") != (e.Why == "") || !strings.Contains(e.Why, want) {
			t.Errorf("%s: %q", name, e.Why)
		}
	}
	same(t, "the signs", dig(the(t, r.Record, "StackInstance", "signs"), "components", "signs", "inputs"), doc{"a": "a$b", "p": "C:dir", "big": int64(123456789012), "m": int64(42)})

	dir := checkout(t, map[string]string{"apps/a.yaml": application("mod", "a", at("d")) + "---\n" + application("beside", "a", at("e")), "d/a.yaml": deployment, "e/a.yaml": deployment})
	head, err := git(dir, "rev-parse", "HEAD")
	must(t, err)
	for _, args := range [][]string{{"update-index", "--add", "--cacheinfo", "160000," + head + ",d/sub"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "-m", "sub"}} {
		_, err := git(dir, args...)
		must(t, err)
	}
	r, err = Import(Options{Repo: dir, URL: here, Path: "apps", Team: "shop", Version: "0.1.0"})
	must(t, err)
	if e := entry(t, r, "Application/argocd/mod"); !strings.Contains(e.Why, "submodule d/sub") {
		t.Errorf("the submodule: %q", e.Why)
	}
	if e := entry(t, r, "Application/argocd/beside"); e.Why != "" {
		t.Errorf("one beside it: %q", e.Why)
	}
}
