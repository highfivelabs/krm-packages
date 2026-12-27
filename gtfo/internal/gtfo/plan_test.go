// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func shopBundle(opt BundtOptions) (*Result, *Bundle) {
	opt.Name, opt.Team, opt.Env, opt.Target, opt.Version, opt.Namespace, opt.KCCVersion = "shop", "team-a", "prod", "hosted", "0.1.0", "shop", "1.160.0"
	bucket := &Object{Source: "google_storage_bucket.receipts", Kind: "StorageBucket", Obj: map[string]any{
		"apiVersion": "storage.cnrm.cloud.google.com/v1beta1", "kind": "StorageBucket",
		"metadata": map[string]any{"name": "acme-shop-receipts"},
		"spec":     map[string]any{"location": "US", "notes": []any{"${inputs.x} \"kept\""}},
	}}
	res := &Result{Objects: []*Object{bucket}}
	return res, Group(res.Objects, opt)
}

// Bundt keeps the Packages' files itself, so an import needs no registry: the
// Package says so, and the printed command sends the files Write wrote.
func TestTheImportSendsItsFiles(t *testing.T) {
	res, b := shopBundle(BundtOptions{})
	jsonEq(t, "source", dig(b.Catalog[0], "spec", "source"), `{"stored": true}`)
	jsonEq(t, "providers", dig(b.Catalog[0], "spec", "providers"), `["google.kcc"]`)
	jsonEq(t, "pins", dig(b.Prereqs[2], "spec", "providers"), `{"google.kcc": "1.160.0"}`)
	dir := filepath.Join(t.TempDir(), "it's here")
	if err := Write(dir, res, b, ""); err != nil {
		t.Fatal(err)
	}
	command := PlanCommand(dir, b, "0.1.0")
	quoted := strings.ReplaceAll(dir, "'", `'\''`)
	want := "bnt plan -f '" + quoted + "/bundt/catalog.yaml' '" + quoted + "/bundt/record.yaml' --files 'shop-root@0.1.0=" + quoted + "/packages/shop-root/manifests'"
	if command != want {
		t.Errorf("command\n got %s\nwant %s", command, want)
	}
	if got, want := PrereqsCommand(dir), "bnt plan -f '"+quoted+"/bundt/prereqs.yaml'"; got != want {
		t.Errorf("first command\n got %s\nwant %s", got, want)
	}
	file, err := os.ReadFile(filepath.Join(dir, "packages", "shop-root", "manifests", "000-storagebucket-acme-shop-receipts.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// Bundt evaluates ${...} in a Package's files, so the text is an expression
	// that gives it; the plain export keeps it as it is.
	if !strings.Contains(string(file), `${"${inputs.x} \"kept\""}`) {
		t.Errorf("the text is evaluated:\n%s", file)
	}
	all, err := os.ReadFile(filepath.Join(dir, "krm", "all.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(all), `${inputs.x} "kept"`) || strings.Contains(string(all), `${"`) {
		t.Errorf("the export changed:\n%s", all)
	}
}

// A folder named like a flag is still a folder.
func TestAFolderNamedLikeAFlag(t *testing.T) {
	_, b := shopBundle(BundtOptions{Existing: true})
	want := "bnt plan -f ./-out/bundt/catalog.yaml ./-out/bundt/record.yaml --files shop-root@0.1.0=./-out/packages/shop-root/manifests"
	if got := PlanCommand("-out/", b, "0.1.0"); got != want {
		t.Errorf("command\n got %s\nwant %s", got, want)
	}
}

// CEL reads no expression over 100,000 characters, so a long script is given in
// parts.
func TestALongTextIsGivenInParts(t *testing.T) {
	script := strings.Repeat("echo ${HOME} \u2028\n", 9000)
	written, _ := literal(script).(string)
	var back strings.Builder
	for _, part := range strings.Split(strings.TrimSuffix(strings.TrimPrefix(written, "${"), "}"), `"}${"`) {
		if len(part) > 99000 {
			t.Fatalf("a part of %d bytes", len(part))
		}
		text, err := strconv.Unquote(`"` + strings.Trim(part, `"`) + `"`)
		if err != nil {
			t.Fatal(err)
		}
		back.WriteString(text)
	}
	if back.String() != script {
		t.Error("the parts give another text")
	}
}

// Where Bundt has the Environment, the import writes the StackInstance alone.
func TestAnExistingEnvironmentIsLeftAlone(t *testing.T) {
	_, b := shopBundle(BundtOptions{Existing: true})
	if len(b.Prereqs) != 0 || len(b.Record) != 1 {
		t.Fatalf("prereqs %v, record %v", b.Prereqs, b.Record)
	}
	jsonEq(t, "instance", b.Record[0], `{"apiVersion": "bundt.hfl.dev/v1beta1", "kind": "StackInstance", "metadata": {"name": "shop", "scope": "team-a/prod"},
		"spec": {"stackTemplate": {"name": "shop", "version": "0.1.0"}, "adopt": true, "cloudResources": "keep", "components": {"root": {"namespace": "shop"}}}}`)
}
