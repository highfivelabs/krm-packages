// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
	"strings"
	"testing"
)

func object(version, kind, name, more string) string {
	return "apiVersion: " + version + "\nkind: " + kind + "\nmetadata: {name: " + name + more + "}\n"
}

// Bundt refuses a plan where two objects of one kind have no id of their own, so
// a folder with such objects is kept, each with one. A folder without is read
// from Git as it is.
func TestObjectsOfOneKindGetAnID(t *testing.T) {
	r := importing(t, map[string]string{
		"apps/a.yaml": application("two", "a", at("two")) + "---\n" + application("one", "b", at("one")) + "---\n" + application("built", "c", at("built")) + "---\n" + application("said", "d", at("said")) + "---\n" + application("hooks", "e", at("hooks")),
		"two/a.yaml": object("v1", "Service", "web", "") + "---\n" + object("v1", "Service", "db", "") + "---\n" + object("apps/v1", "Deployment", "web", "") + "---\n" +
			object("v1", "ConfigMap", "own", ", annotations: {hfl.dev/id: mine}") + "---\n" + object("v1", "ConfigMap", "other", ""),
		"one/a.yaml":               object("v1", "Service", "web", "") + "---\n" + object("apps/v1", "Deployment", "web", ""),
		"built/kustomization.yaml": "resources: [a.yaml]\n",
		"built/a.yaml":             object("v1", "Service", "web", "") + "---\n" + object("v1", "Service", "db", ""),
		"hooks/a.yaml":             object("batch/v1", "Job", "a", ", annotations: {helm.sh/hook: pre-install}") + "---\n" + object("batch/v1", "Job", "b", ", annotations: {helm.sh/hook: post-install}"),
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
	for _, name := range []string{"two", "built"} {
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
	for _, has := range []string{"MYSQL_ROOT_PASSWORD", "move it to a Secret", "hfl.dev/id on each"} {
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
	got := nameless([]doc{
		of("v1", "Service", "web", "", ""), of("serving.knative.dev/v1", "Service", "web", "", ""),
		of("v1", "ConfigMap", "a", "x", ""), of("v1", "ConfigMap", "a", "y", ""),
		of("v1", "Secret", "a", "", "secret/b"), of("v1", "Secret", "b", "", ""),
		of("sql.example.com/v1", "SQLInstance", "a", "", ""), of("sql.example.com/v1", "SQLInstance", "b", "", ""),
		of("apiextensions.k8s.io/v1", "CustomResourceDefinition", "a", "", ""), of("apiextensions.k8s.io/v1", "CustomResourceDefinition", "b", "", ""),
	})
	same(t, "ids", got, map[int]string{0: "v1/service/web", 1: "serving.knative.dev/service/web", 2: "x/v1/configMap/a", 3: "y/v1/configMap/a", 5: "v1/secret/b", 6: "sqlInstance/a", 7: "sqlInstance/b"})
}
