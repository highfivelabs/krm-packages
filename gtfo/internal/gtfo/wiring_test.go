// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// wireEstate is a logs bucket and a mirror that reads its location in dev,
// and a prod mirror that reads dev's across the StackInstance.
func wireEstate(t *testing.T, mirrorLocation string) (*Wiring, *StructureMap) {
	t.Helper()
	root := t.TempDir()
	writeTG(t, root, "modules/bucket/main.tf", bucketModule)
	unit := func(rel, body, project, name, location string) {
		writeTG(t, root, "estate/"+rel+"/terragrunt.hcl", "terraform { source = \"../../../modules//bucket\" }\n"+body)
		writeTG(t, root, "states/"+rel+"/terraform.tfstate", bucketUnitState(project, name, location, name))
	}
	unit("dev/logs", `inputs = { project_id = "demo-dev", bucket_name = "demo-dev-logs", location = "US" }`, "demo-dev", "demo-dev-logs", "US")
	for _, m := range []struct{ env, dir, loc string }{{"dev", "../logs", mirrorLocation}, {"prod", "../../dev/logs", "US"}} {
		body := fmt.Sprintf("dependency \"logs\" { config_path = %q }\ninputs = { project_id = \"demo-%s\", bucket_name = \"demo-%s-mirror\", location = dependency.logs.outputs.location }\n", m.dir, m.env, m.env)
		unit(m.env+"/mirror", body, "demo-"+m.env, "demo-"+m.env+"-mirror", m.loc)
	}
	estate := filepath.Join(root, "estate")
	units, err := ReadEstate(estate, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("e", units, estate)
	if err != nil {
		t.Fatal(err)
	}
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ComposeUnits(m, units, k, UnitChartOptions{Out: filepath.Join(root, "charts"), StateDir: filepath.Join(root, "states")})
	if err != nil {
		t.Fatal(err)
	}
	w := Wire(m, units, r, WiringOptions{})
	if len(w.Blocked) != 0 {
		t.Fatal(w.Blocked)
	}
	if err := w.Write(filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	return w, m
}

func edge(w *Wiring, stack string) WireResult {
	for _, e := range w.Edges {
		if e.Stack == stack && e.Component == "mirror" && e.Input == "location" {
			return e
		}
	}
	return WireResult{}
}

// A dependency becomes a reference in the StackTemplate and a literal on
// the StackInstance; the wiring plan drops the literal. An edge that leaves
// the StackInstance stays literal, pinned-external (BND-469 slice 4).
func TestWireLiteralsThenReferences(t *testing.T) {
	w, _ := wireEstate(t, "US")
	if e := edge(w, "dev"); e.Status != WireCaptured || e.From != "dev/logs" {
		t.Fatalf("dev edge %+v", e)
	}
	if e := edge(w, "prod"); e.Status != WirePinned || e.From != "dev/logs" {
		t.Errorf("prod edge %+v", e)
	}
	tmpl, inst := w.Import["dev"][0], w.Import["dev"][1]
	value := edge(w, "dev").Value
	if got := dig(tmpl, "spec", "components", "mirror", "inputs", value); got != "${components.logs.outputs.location}" {
		t.Errorf("template input %v", got)
	}
	if dig(tmpl, "spec", "components", "mirror", "dependsOn") == nil {
		t.Error("no dependsOn")
	}
	if got := dig(inst, "spec", "components", "mirror", "inputs", value); got != "US" {
		t.Errorf("the import writes the literal, got %v", got)
	}
	if got := dig(w.Plan["dev"][0], "spec", "components", "mirror", "inputs", value); got != nil {
		t.Errorf("the wiring plan still overlays %v", got)
	}
	// The wiring plan keeps every other literal.
	if got := dig(w.Plan["dev"][0], "spec", "components", "mirror", "inputs"); got == nil {
		t.Error("the wiring plan lost the other values")
	}
	prod := w.Import["prod"]
	if got := dig(prod[0], "spec", "components", "mirror", "inputs"); got != nil {
		t.Errorf("a reference leaves its StackInstance: %v", got)
	}
	if dig(prod[1], "metadata", "annotations", "gtfo.hfl.dev/pinned-external") == nil {
		t.Error("prod is not marked pinned-external")
	}
	if len(w.Plan["prod"]) != 0 {
		t.Error("prod has a wiring plan")
	}
}

// An input whose state differs from the producer's output is not wired: the
// wiring plan would change it.
func TestWireKeepsADifferingValueLiteral(t *testing.T) {
	w, _ := wireEstate(t, "EU")
	if e := edge(w, "dev"); e.Status != WireLiteral || e.Reason == "" {
		t.Fatalf("dev edge %+v", e)
	}
	if len(w.Plan["dev"]) != 0 {
		t.Error("a wiring plan for nothing")
	}
}

func TestComponentRef(t *testing.T) {
	if componentRef("vpc") != "components.vpc" || componentRef("net-vpc") != `components["net-vpc"]` {
		t.Error(componentRef("vpc"), componentRef("net-vpc"))
	}
}

// A later run removes the documents it no longer writes and leaves other
// files; a chart that is not proven blocks its stack's documents.
func TestWireRemovesStaleAndBlocksUnproven(t *testing.T) {
	dir := t.TempDir()
	old := &Wiring{Plan: map[string][]map[string]any{"dev": {{"kind": "StackInstance"}}}}
	if err := old.Write(dir); err != nil {
		t.Fatal(err)
	}
	writeTG(t, dir, "bundt/mine.yaml", "a: 1\n")
	if err := (&Wiring{}).Write(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bundt", "wiring", "dev.yaml")); !os.IsNotExist(err) {
		t.Errorf("a stale wiring plan is still there: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bundt", "mine.yaml")); err != nil {
		t.Errorf("a file gtfo did not write was removed: %v", err)
	}
	spec := &ChartSpec{Chart: SpecChart{Name: "p"}}
	charts := &UnitCharts{Units: map[string]*UnitInstance{"dev/a": {Chart: &FleetComposed{Spec: spec, Verify: &FleetVerification{Err: "boom"}}}}}
	m := &StructureMap{Stacks: []*MapStack{{Name: "dev", Components: []*MapComponent{{Name: "a", Units: []string{"dev/a"}}}}}}
	w := Wire(m, nil, charts, WiringOptions{})
	if len(w.Import) != 0 || len(w.Blocked) != 1 || !strings.Contains(w.Blocked[0], "not proven") {
		t.Errorf("documents %d, blocked %v", len(w.Import), w.Blocked)
	}
}
