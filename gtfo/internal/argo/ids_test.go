// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func object(version, kind, name, more string) string {
	return "apiVersion: " + version + "\nkind: " + kind + "\nmetadata: {name: " + name + more + "}\n"
}

// Bundt refuses a plan where two objects of one kind have no id of their own, so
// a folder with such objects is kept, each with one. A folder without is read
// from Git as it is.
func TestObjectsOfOneKindGetAnID(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("two", "a", at("two")) + "---\n" + application("one", "b", at("one")) + "---\n" + application("built", "c", at("built")) + "---\n" + application("said", "d", at("said")) + "---\n" + application("hooks", "e", at("hooks")) + "---\n" + application("emptied", "f", at("emptied")),
		"two/a.yaml": object("v1", "Service", "web", "") + "---\n" + object("v1", "Service", "db", "") + "---\n" + object("apps/v1", "Deployment", "web", "") + "---\n" +
			object("v1", "ConfigMap", "own", ", annotations: {hfl.dev/id: mine}") + "---\n" + object("v1", "ConfigMap", "other", ""),
		"one/a.yaml":               object("v1", "Service", "web", "") + "---\n" + object("apps/v1", "Deployment", "web", ""),
		"built/kustomization.yaml": "resources: [a.yaml]\n",
		"built/a.yaml":             object("v1", "Service", "web", "") + "---\n" + object("v1", "Service", "db", ""),
		"hooks/a.yaml":             object("batch/v1", "Job", "a", ", annotations: {helm.sh/hook: pre-install}") + "---\n" + object("batch/v1", "Job", "b", ", annotations: {helm.sh/hook: post-install}"),
		"emptied/a.yaml":           object("v1", "Service", "a", `, annotations: {helm.sh/hook: ""}`) + "---\n" + object("v1", "Service", "b", ""),
		"said/a.yaml":              object("v1", "Service", "web", ", annotations: {hfl.dev/id: a}") + "---\n" + object("v1", "Service", "db", ", annotations: {hfl.dev/id: b}"),
	}, nil)
	if left := r.Left(); len(left) > 0 {
		t.Fatalf("left: %v", left)
	}
	for _, name := range []string{"one", "said", "hooks"} {
		if source := asDoc(the(t, r.Catalog, "Package", name)["source"]); source["git"] == nil {
			t.Errorf("%s isn't read from Git: %v", name, source)
		}
	}
	for _, name := range []string{"two", "built", "emptied"} {
		same(t, name, the(t, r.Catalog, "Package", name)["source"], doc{"stored": true})
	}
	all := fmt.Sprint(r.Packages["two@0.1.0"])
	for _, id := range []string{"service/web", "service/db", "mine", "configMap/other"} {
		if strings.Count(all, "hfl.dev/id: "+id+"\n") != 1 {
			t.Errorf("no object has the id %s: %s", id, all)
		}
	}
	if strings.Contains(all, "deployment/web") {
		t.Errorf("the only one of its kind got an id: %s", all)
	}
}

// A password that is in the repository already doesn't go into a second place,
// and what to do about it is said.
func TestAPasswordKeepsAFolderFromBeingKept(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("shop", "a", at("shop")),
		"shop/a.yaml": object("v1", "Service", "web", "") + "---\n" + object("v1", "Service", "db", "") + "---\n" + object("v1", "Pod", "db", "") + "spec: {containers: [{name: db, env: [{name: MYSQL_ROOT_PASSWORD, value: hunter2}]}]}\n",
	}, nil)
	left := fmt.Sprint(r.Left())
	for _, has := range []string{"MYSQL_ROOT_PASSWORD", "move it to a Secret", "once each has one"} {
		if !strings.Contains(left, has) {
			t.Errorf("it doesn't say %q: %s", has, left)
		}
	}
	if strings.Contains(left+fmt.Sprint(r.Packages), "hunter2") {
		t.Error("it quotes the password")
	}
}

func TestNoTwoIDsAreOne(t *testing.T) {
	of := func(version, kind, name, namespace, id string) doc {
		return doc{"apiVersion": version, "kind": kind, "metadata": doc{"name": name, "namespace": namespace, "annotations": doc{idAnnotation: id}}}
	}
	got, err := nameless([]doc{
		of("v1", "Service", "web", "", ""), of("serving.knative.dev/v1", "Service", "web", "", ""),
		of("v1", "ConfigMap", "a", "x", ""), of("v1", "ConfigMap", "a", "y", ""),
		of("v1", "Secret", "a", "", "secret/b"), of("v1", "Secret", "b", "", ""),
		of("sql.example.com/v1", "SQLInstance", "a", "", ""), of("sql.example.com/v1", "SQLInstance", "b", "", ""),
		of("apiextensions.k8s.io/v1", "CustomResourceDefinition", "a", "", ""), of("apiextensions.k8s.io/v1", "CustomResourceDefinition", "b", "", ""),
		of("apps/v1", "Deployment", "a", "", ""), of("v1", "Pod", "a", "", "deployment"),
	})
	must(t, err)
	same(t, "ids", got, map[int]string{0: "v1/service/web", 1: "serving.knative.dev/service/web", 2: "x/v1/configMap/a", 3: "y/v1/configMap/a", 5: "v1/secret/b", 6: "sqlInstance/a", 7: "sqlInstance/b", 10: "deployment/a"})
	lone, err := nameless([]doc{of("a.example.com/v1", "SQLInstance", "a", "", ""), of("b.example.com/v1", "SqlInstance", "b", "", "")})
	must(t, err)
	same(t, "two kinds that read alike", lone, map[int]string{0: "sqlInstance/a", 1: "sqlInstance/b"})
	for what, two := range map[string][]doc{
		"without metadata": {{"kind": "Conf"}, {"kind": "Conf"}},
		"with no name":     {of("batch/v1", "Job", "", "", ""), of("batch/v1", "Job", "", "", "")},
		"of one id":        {of("v1", "Service", "a", "", "x"), of("v1", "Pod", "a", "", "x")},
		"the same":         {of("v1", "Service", "a", "", ""), of("v1", "Service", "a", "", "")},
	} {
		if ids, err := nameless(two); err == nil {
			t.Errorf("two objects %s get the ids %v", what, ids)
		}
	}
}

// A folder whose objects can't be told apart leaves out its Application alone.
func TestObjectsThatCannotBeToldApartLeaveOutTheirs(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml":           application("bare", "a", "{repoURL: "+here+", path: bare, directory: {recurse: true}}") + "---\n" + application("fine", "b", at("fine")),
		"bare/a/kustomize.yaml": "kind: Conf\napiVersion: example.com/v1\n", "bare/b/kustomize.yaml": "kind: Conf\napiVersion: example.com/v1\n",
		"fine/a.yaml": object("v1", "Service", "web", ""),
	}, nil)
	if left := fmt.Sprint(r.Left()); len(r.Left()) != 1 || !strings.Contains(left, "kind Conf apart") {
		t.Errorf("left: %s", left)
	}
	the(t, r.Catalog, "Package", "fine")
}

// More folders are kept than before, so more of what is written in a command or
// an environment has to be seen.
func TestAPasswordInAListOfWordsIsSeen(t *testing.T) {
	for _, one := range []string{
		`command: [curl, -u, "me:hunter2", x]`, `command: [mysql, -phunter2]`, `command: [redis-cli], args: [-a, hunter2]`, `command: [redis-cli, -p, 6379, -a, hunter2]`, `command: [mysql, -e, "select 1; select 2", -phunter2]`, `args: [redis-cli, -a, hunter2]`,
		`env: [{name: AIRFLOW__CORE__FERNET_KEY, value: hunter2}]`, `env: [{name: APP_KEY, value: hunter2}]`, `env: [{name: AES_KEY, value: hunter2}]`, `env: [{name: RABBITMQ_ERLANG_COOKIE, value: hunter2}]`,
	} {
		var pod doc
		must(t, yaml.Unmarshal([]byte("spec: {containers: [{name: a, "+one+"}]}"), &pod))
		if where := written(pod); where == "" || strings.Contains(where, "hunter2") {
			t.Errorf("%s: %q", one, where)
		}
	}
	for _, one := range []string{`command: [mysql, -p, "$(PASSWORD)"]`, `args: [redis-server, --port, "6379"]`, `args: [serve, -u, "1000:1000", -a, x]`, `env: [{name: APP_KEY_NAME, value: main}]`,
		`tiers: [basic, premium]`, `schemes: [Basic, Bearer]`, `pages: [login, register, password, reset]`, `disabled: [requirepass, save]`, `initCommands: ["mysqladmin ping -h db", "mkdir -pv /data"]`,
		`env: [{name: APP_KEYCLOAK_REALM, value: shop}]`, `env: [{name: APP_KEYSPACE, value: orders}]`, `env: [{name: AES_KEY_BITS, value: "256"}]`, `app-keycloak: {hosts: [a.example.com]}`,
	} {
		var pod doc
		must(t, yaml.Unmarshal([]byte("spec: {containers: [{name: a, "+one+"}]}"), &pod))
		if where := written(pod); where != "" {
			t.Errorf("%s is no password: %q", one, where)
		}
	}
}
