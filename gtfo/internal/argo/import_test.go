// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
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
		"inputs": doc{"replicas": 3, "memory": "256Mi", "db": doc{"existingSecret": "db"}, "image": doc{"tag": "1.10"}, "on.top": int64(7)},
	})
	i := slices.IndexFunc(r.Record, func(d doc) bool { return nameOf(d) == "shop" })
	same(t, "marks", dig(r.Record[i], "metadata", "annotations", sensitiveMark), "spec.components.checkout.inputs.db.password,spec.components.checkout.inputs.url")
	if all := fmt.Sprint(r); strings.Contains(all, "hunter2") {
		t.Error("the password is in the import")
	}
	same(t, "namespaces", dig(the(t, r.Prereqs, "Environment", "in-cluster"), "clusters", "in-cluster", "namespaces"), []any{"shop"})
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
			"auth": doc{"password": 12345, "existingSecret": "db", "secretName": "tls", "passwordKey": "pw", "existingSecretKey": "k"}, "tokenTTL": 3600,
			"secrets": doc{"one": "abc", "name": "app"}, "key": "-----BEGIN RSA PRIVATE KEY-----\nx", "conf": "user = a\npassword = hunter2\n", "ref": "password: ${DB}\n",
			"imagePullSecrets": []any{"registry"}, "env": []any{doc{"name": "MODE", "value": "x"}}, "password": "",
		}
	}
	v := values()
	hidden, err := hide(v, "", false)
	must(t, err)
	same(t, "hidden", hidden, []string{"auth.password", "conf", "key", "secrets.one"})
	same(t, "left", v, doc{
		"auth": doc{"existingSecret": "db", "secretName": "tls", "passwordKey": "pw", "existingSecretKey": "k"}, "tokenTTL": 3600, "secrets": doc{"name": "app"}, "ref": "password: ${DB}\n",
		"imagePullSecrets": []any{"registry"}, "env": []any{doc{"name": "MODE", "value": "x"}}, "password": "",
	})
	for name, more := range map[string]doc{
		"env entry": {"env": []any{doc{"name": "DB_PASSWORD", "value": "hunter2"}}}, "item": {"tokens": []any{"abc"}}, "dotted": {"db.password": "abc"},
	} {
		if _, err := hide(more, "", false); err == nil || strings.Contains(err.Error(), "hunter2") {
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
	for name, why := range map[string]string{"written": "DB_PASSWORD", "base": "leads out", "range": "more than one"} {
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
