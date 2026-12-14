// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStructureDecisionsAndCheck(t *testing.T) {
	tr := devTree(t)
	tr.write(".gtfo", checkDecisionHeader(t)+"team: platform\n")
	tr.write("live/dev/.gtfo", "stack: {template: shop, instance: dev-shop, components: {vpc: network, app: application}}\n")
	tr.write("live/dev/app/.gtfo", "componentId: permanent-app\n")
	tr.write("modules/network/.gtfo", "package: {name: shop-network, chart: network, version: 1.2.3}\n")
	tr.write("modules/network/main.tf", "variable \"name\" { type = string }\n")
	tr.write("live/dev/vpc/terragrunt.hcl", "terraform { source = \"../../../modules/network\" }\n")
	args := []string{"--estate", tr.dir, "--out", tr.mapPath}
	var report strings.Builder
	if err := runStructure(args, &report); err != nil {
		t.Fatal(err)
	}
	m := tr.ok(".")
	app := comp(t, m, "live/dev/app")
	net := comp(t, m, "live/dev/vpc")
	if shape(m) != "shop(dev): application network" || app.ID != "permanent-app" ||
		net.Package != "shop-network" || net.PackageVersion != "1.2.3" || m.Team != "platform" ||
		len(app.Wires) != 1 || app.Wires[0].Component != "network" {
		t.Fatalf("map %+v, app %+v, network %+v", m, app, net)
	}
	if !strings.Contains(report.String(), "diff --git a/live/dev/.gtfo b/live/dev/.gtfo") ||
		strings.Contains(report.String(), "+  template: shop") {
		t.Fatalf("expected a patch for missing decisions only:\n%s", &report)
	}
	if err := cmdDiagram([]string{"--estate", tr.dir, "--map", tr.mapPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	check := func() error {
		return runCheck([]string{"--estate", tr.dir, "--map", tr.mapPath, "--diagram"}, io.Discard)
	}
	if err := check(); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(tr.mapPath)
	if err != nil {
		t.Fatal(err)
	}
	tr.append("# edited\n")
	if err := check(); !errors.Is(err, errBlocked) {
		t.Fatalf("edited map: %v", err)
	}
	edited, err := os.ReadFile(tr.mapPath)
	if err != nil || !bytes.Equal(edited, append(original, []byte("# edited\n")...)) {
		t.Fatal("check changed the map")
	}
	if err := runStructure(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	regenerated, err := os.ReadFile(tr.mapPath)
	if err != nil || !bytes.Equal(original, regenerated) {
		t.Fatal("structure did not recreate the generated map")
	}
	tr.write("import/map.svg", "edited")
	if err := check(); !errors.Is(err, errBlocked) {
		t.Fatalf("edited diagram: %v", err)
	}
}

func TestDecisionPatchAppliesAndSettlesGaps(t *testing.T) {
	tr := devTree(t)
	tr.write(".gtfo", "# Chosen by the platform team\nformatVersion: 1\ngtfoVersion: v1.2.3\nteam: platform\n")
	tr.write("live/dev/.gtfo", "stack: {template: shop}\n")
	args := []string{"--estate", tr.dir, "--out", tr.mapPath}
	var report strings.Builder
	if err := runStructure(args, &report); err != nil {
		t.Fatal(err)
	}
	_, patch, found := strings.Cut(report.String(), "Proposed .gtfo decisions:\n")
	if !found {
		t.Fatal("no inferred decision patch")
	}
	if err := os.RemoveAll(filepath.Join(tr.dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if b, err := exec.Command("git", "-C", tr.dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, b)
	}
	apply := exec.Command("git", "-C", tr.dir, "apply")
	apply.Stdin = strings.NewReader(patch)
	if b, err := apply.CombinedOutput(); err != nil {
		t.Fatalf("cannot apply patch: %v\n%s\n%s", err, b, patch)
	}
	report.Reset()
	if err := runStructure(args, &report); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(report.String(), "Proposed .gtfo decisions") {
		t.Fatalf("patch left inferred gaps:\n%s", &report)
	}
}

func TestCheckUnitArtifactTree(t *testing.T) {
	tr := newTree(t, map[string]string{
		"live/dev/a": "terraform { source = \"tfr:///org/bucket/google?version=1\" }\n",
	})
	tr.write(".gtfo", checkDecisionHeader(t))
	tr.write("live/dev/.gtfo", "stack: {template: archive, instance: archive-dev, team: storage}\n")
	tr.write("live/dev/a/.gtfo", "package: {name: archive-package, chart: archive-chart, version: 1.2.3}\n")
	tr.write("states/live/dev/a/terraform.tfstate", `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"demo-archive","project":"demo-p","location":"US"}}]}]}`)
	tr.ok(".")
	kcc := "../../internal/gtfo/testdata/kcc"
	out := filepath.Join(tr.dir, "charts")
	states := filepath.Join(tr.dir, "states")
	common := []string{"--kcc", kcc, "--map", tr.mapPath, "--states", states}
	bad, err := runUnits(append(common, "--out", out), io.Discard)
	if bad != 0 || err != nil {
		t.Fatalf("units: %d, %v", bad, err)
	}
	for file, wants := range map[string][]string{
		"archive-chart/Chart.yaml":   {"name: archive-chart", "version: 1.2.3"},
		"archive-chart/package.yaml": {"name: archive-package", "version: 1.2.3"},
		"bundt/archive.yaml":         {"name: archive-package", "scope: storage/dev"},
	} {
		b, err := os.ReadFile(filepath.Join(out, file))
		for _, want := range wants {
			if err != nil || !strings.Contains(string(b), want) {
				t.Fatalf("%s: expected %q: %v\n%s", file, want, err, b)
			}
		}
	}
	args := append(common, "--estate", tr.dir, "--units", out)
	if err := runCheck(args, io.Discard); err != nil {
		t.Fatal(err)
	}
	tr.write("charts/extra.yaml", "stale\n")
	var report strings.Builder
	if err := runCheck(args, &report); !errors.Is(err, errBlocked) || !strings.Contains(report.String(), "Extra:") {
		t.Fatalf("extra file: %v\n%s", err, &report)
	}
}

func TestSingleRootWithDecisionsOutsideGit(t *testing.T) {
	tr := &tree{t: t, dir: t.TempDir()}
	tr.mapPath = filepath.Join(tr.dir, "import", "map.yaml")
	tr.write(".gtfo", "formatVersion: 1\ngtfoVersion: v1.2.3\ncomponent: bucket\n")
	tr.write("main.tf", "resource \"google_storage_bucket\" \"b\" {}\n")
	m := tr.ok(".")
	if c := comp(t, m, "."); c.Name != "bucket" || m.Base != ".." {
		t.Fatalf("base %q, component %+v", m.Base, c)
	}
}

func TestCheckReplaysFailedChartDiagnostics(t *testing.T) {
	tr := newTree(t, map[string]string{
		"live/dev/bucket": "terraform { source = \"tfr:///org/bucket/google?version=1\" }\n",
	})
	tr.write(".gtfo", checkDecisionHeader(t))
	tr.write("states/live/dev/bucket/terraform.tfstate", `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"demo-archive","project":"INVALID_PROJECT","location":"US"}}]}]}`)
	tr.ok(".")
	out := filepath.Join(tr.dir, "charts")
	common := []string{"--map", tr.mapPath, "--states", filepath.Join(tr.dir, "states"), "--kcc", "../../internal/gtfo/testdata/kcc"}
	bad, err := runUnits(append(common, "--out", out), io.Discard)
	if err != nil || bad == 0 {
		t.Fatalf("want a failed chart proof with artifacts, got %d, %v", bad, err)
	}
	var report strings.Builder
	if err := runCheck(append(common, "--estate", tr.dir, "--units", out), &report); err != nil {
		t.Fatalf("failed chart diagnostics were not reproducible: %v\n%s", err, &report)
	}
}

func TestCheckRejectsPinnedGeneratorVersion(t *testing.T) {
	for _, file := range []string{".gtfo", "live/dev/app/.gtfo"} {
		t.Run(file, func(t *testing.T) {
			tr := devTree(t)
			if file != ".gtfo" {
				tr.write(".gtfo", checkDecisionHeader(t))
				tr.write(file, "gtfoVersion: v0.0.1\n")
			} else {
				tr.write(file, "formatVersion: 1\ngtfoVersion: v0.0.1\n")
			}
			tr.ok(".")
			err := runCheck([]string{"--estate", tr.dir, "--map", tr.mapPath, "--version", "v0.0.1"}, io.Discard)
			if err == nil || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "gtfoVersion") ||
				!strings.Contains(err.Error(), "v0.0.1") {
				t.Fatalf("want a version mismatch for %s, got %v", file, err)
			}
		})
	}
}

func TestDecisionPatchPinsRunningBuild(t *testing.T) {
	tr := devTree(t)
	var report strings.Builder
	if err := runStructure([]string{"--estate", tr.dir, "--out", tr.mapPath}, &report); err != nil {
		t.Fatal(err)
	}
	pin := strings.SplitN(checkDecisionHeader(t), "gtfoVersion: ", 2)[1]
	if !strings.Contains(report.String(), "+gtfoVersion: "+pin) || strings.Contains(report.String(), "+gtfoVersion: development") {
		t.Fatalf("patch lacks a reproducible version pin:\n%s", &report)
	}
}

func TestDecisionPatchReplacesLegacyDevelopmentPin(t *testing.T) {
	for _, tc := range []struct{ name, source, prefix string }{
		{"flow mapping", "{formatVersion: 1, gtfoVersion: development}\n", "+{formatVersion: 1, "},
		{"alias", "formatVersion: 1\nteam: &legacy development\ngtfoVersion: *legacy\n", "+"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := devTree(t)
			tr.write(".gtfo", tc.source)
			var report strings.Builder
			if err := runStructure([]string{"--estate", tr.dir, "--out", tr.mapPath}, &report); err != nil {
				t.Fatal(err)
			}
			pin := strings.TrimSpace(strings.TrimPrefix(checkDecisionHeader(t), "formatVersion: 1\n"))
			if !strings.Contains(strings.ReplaceAll(report.String(), "'", ""), tc.prefix+pin) {
				t.Fatalf("patch did not replace the legacy development pin:\n%s", &report)
			}
		})
	}
}

func TestCheckStackCodeOwners(t *testing.T) {
	const defaultOwners = "* @example/platform @example/reviewers\n"
	const stack = "stack: {template: shop, instance: dev-shop}\n"
	for _, tc := range []struct {
		name, owners, fallback, want string
	}{
		{name: "absent"},
		{name: "matching owner sets", owners: defaultOwners + "/live/dev/app/ @example/reviewers @example/platform # reversed"},
		{name: "location precedence", owners: defaultOwners, fallback: "/live/dev/app/ @example/apps\n"},
		{name: "crosses ownership", owners: defaultOwners + "/live/**/app/ @example/apps\n", want: "live/dev/app/terragrunt.hcl"},
		{name: "decision file differs", owners: defaultOwners + "/live/dev/.gtfo @example/apps\n", want: "live/dev/.gtfo"},
		{name: "missing decision coverage", owners: "/live/dev/**/terragrunt.hcl @example/platform\n", want: "live/dev/.gtfo"},
		{name: "empty override", owners: defaultOwners + "/live/dev/vpc/\n", want: "live/dev/vpc/terragrunt.hcl"},
		{name: "empty file", owners: "# no assignments yet\n", want: "live/dev/.gtfo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tr := devTree(t)
			tr.write(".gtfo", checkDecisionHeader(t))
			tr.write("live/dev/.gtfo", stack)
			if tc.owners != "" {
				tr.write(".github/CODEOWNERS", tc.owners)
			}
			if tc.fallback != "" {
				tr.write("CODEOWNERS", tc.fallback)
			}
			tr.ok(".")
			args := []string{"--estate", tr.dir, "--map", tr.mapPath}
			var report strings.Builder
			if err := runCheck(args, &report); err != nil {
				t.Fatalf("default check: %v\n%s", err, &report)
			}
			if tc.want == "" {
				if strings.Contains(report.String(), "CODEOWNERS") {
					t.Fatalf("unexpected diagnostic: %s", &report)
				}
				if err := runCheck(append(args, "--strict-codeowners"), io.Discard); err != nil {
					t.Fatalf("strict check: %v", err)
				}
				return
			}
			for _, want := range []string{"Warning:", "CODEOWNERS", "dev-shop", tc.want} {
				if !strings.Contains(report.String(), want) {
					t.Fatalf("missing %q from %s", want, &report)
				}
			}
			report.Reset()
			if err := runCheck(append(args, "--strict-codeowners"), &report); !errors.Is(err, errBlocked) ||
				!strings.Contains(report.String(), "Error:") || !strings.Contains(report.String(), tc.want) {
				t.Fatalf("strict check: %v\n%s", err, &report)
			}
		})
	}
}

func checkDecisionHeader(t *testing.T) string {
	t.Helper()
	// Get the build pin through the same patch that a user receives.
	tr := devTree(t)
	var report strings.Builder
	if err := runStructure([]string{"--estate", tr.dir, "--out", tr.mapPath}, &report); err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(report.String()) {
		if strings.HasPrefix(line, "+gtfoVersion: ") {
			return "formatVersion: 1\n" + strings.TrimPrefix(line, "+")
		}
	}
	t.Fatal("patch did not pin gtfoVersion")
	return ""
}
