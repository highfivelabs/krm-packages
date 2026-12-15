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
func wireEstate(t *testing.T, mirrorLocation string, cutover map[string][]string) (*Wiring, *StructureMap) {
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
	m.TFCutover = cutover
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
	w, _ := wireEstate(t, "US", nil)
	if e := edge(w, "dev"); e.Status != WireCaptured || e.From != "dev/logs" {
		t.Fatalf("dev edge %+v", e)
	}
	if e := edge(w, "prod"); e.Status != WirePinned || e.From != "dev/logs" {
		t.Errorf("prod edge %+v", e)
	}
	tmpl, inst := w.Import["dev"][0], w.Import["dev"][1]
	if got := dig(inst, "metadata", "annotations", "hfl.dev/tf-cutover"); got != nil {
		t.Fatalf("an unconfirmed map requested a cutover: %v", got)
	}
	value := edge(w, "dev").Value
	if got := dig(tmpl, "spec", "components", "mirror", "inputs", value); got != "${components.logs.outputs.location}" {
		t.Errorf("template input %v", got)
	}
	// The reference orders mirror after logs, so no dependsOn (BND-528).
	if got := dig(tmpl, "spec", "components", "mirror", "dependsOn"); got != nil {
		t.Errorf("dependsOn %v beside a reference", got)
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
	w, _ := wireEstate(t, "EU", nil)
	if e := edge(w, "dev"); e.Status != WireLiteral || e.Reason == "" {
		t.Fatalf("dev edge %+v", e)
	}
	if len(w.Plan["dev"]) != 0 {
		t.Error("a wiring plan for nothing")
	}
	// No reference gives the order, so dependsOn names the producer.
	got, _ := dig(w.Import["dev"][0], "spec", "components", "mirror", "dependsOn").([]any)
	if len(got) != 1 || got[0] != "logs" {
		t.Errorf("a literal input needs dependsOn [logs], got %v", got)
	}
}

func TestWireKeepsCutoverThroughWiring(t *testing.T) {
	w, _ := wireEstate(t, "US", map[string][]string{
		"dev/logs":    {"shop-logs-tf"},
		"dev/mirror":  {"shop-mirror-tf", "legacy-mirror-tf"},
		"prod/mirror": {"terraform/prod-mirror"},
	})
	const want = "logs=shop-logs-tf,mirror=legacy-mirror-tf+shop-mirror-tf"
	for _, doc := range []map[string]any{w.Import["dev"][1], w.Plan["dev"][0]} {
		if got := dig(doc, "metadata", "annotations", "hfl.dev/tf-cutover"); got != want {
			t.Errorf("cutover = %v, want %s", got, want)
		}
	}
	prod := w.Import["prod"][1]
	if got := dig(prod, "metadata", "annotations", "hfl.dev/tf-cutover"); got != "mirror=terraform/prod-mirror" {
		t.Errorf("prod cutover = %v", got)
	}
	if got := dig(prod, "metadata", "annotations", "gtfo.hfl.dev/pinned-external"); got == nil {
		t.Error("cutover replaced the pinned-external annotation")
	}
	if got := dig(w.Import["dev"][0], "metadata", "annotations", "hfl.dev/tf-cutover"); got != nil {
		t.Errorf("template carries instance cutover: %v", got)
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

func TestWireSharedTemplateKeepsPerInstanceValues(t *testing.T) {
	for _, allProven := range []bool{true, false} {
		out := &Wiring{Import: map[string][]map[string]any{}, Plan: map[string][]map[string]any{}}
		instances := []*instanceWiring{}
		for _, env := range []string{"qa", "prod"} {
			in := &instanceWiring{
				stack: &MapStack{Name: "web-db", Instance: env, Environment: env, Labels: map[string]string{"account": env}},
				components: map[string]any{
					"web": map[string]any{"package": map[string]any{"name": "web"}, "dependsOn": anyList([]string{"db"})},
				},
				values: map[string]map[string]any{"web": {"endpoint": env + "-db"}},
				inputs: map[string]map[string]any{"web": {}},
			}
			if allProven || env == "qa" {
				in.inputs["web"]["endpoint"] = "${components.db.outputs.endpoint}"
				in.edges = []WireResult{{Component: "web", Value: "endpoint", Status: WireCaptured}}
			}
			instances = append(instances, in)
		}
		out.addTemplate("web-db", instances, WiringOptions{Team: "platform", Version: "0.1.0"}, ImportedEnvironment)
		docs := out.Import["web-db"]
		if len(docs) != 3 || docs[0]["kind"] != "StackTemplate" || docs[1]["kind"] != "StackInstance" || docs[2]["kind"] != "StackInstance" {
			t.Fatalf("documents: %v", docs)
		}
		for i, env := range []string{"qa", "prod"} {
			if doc := docs[i+1]; dig(doc, "metadata", "name") != env ||
				dig(doc, "metadata", "scope") != "platform/"+env || doc["metadata"].(map[string]any)["labels"].(map[string]string)["account"] != env ||
				dig(doc, "spec", "components", "web", "inputs", "endpoint") != env+"-db" {
				t.Fatalf("instance %s: %v", env, doc)
			}
		}
		plan := out.Plan["web-db"]
		got := dig(docs[0], "spec", "components", "web", "inputs", "endpoint")
		if allProven && (len(plan) != 2 || got == nil || dig(plan[0], "spec", "components", "web", "inputs", "endpoint") != nil) {
			t.Fatalf("shared reference %v, plan %v", got, plan)
		}
		if !allProven && (len(plan) != 0 || got != nil || out.Edges[0].Status != WireLiteral) {
			t.Fatalf("unsafe shared reference %v, plan %v, edges %v", got, plan, out.Edges)
		}
	}
}
