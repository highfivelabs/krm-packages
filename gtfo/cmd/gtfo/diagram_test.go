// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

func TestStructureDiagramCommand(t *testing.T) {
	dir := t.TempDir()
	mapPath := filepath.Join(dir, "map.yaml")
	m := "estate: demo\nstacks:\n- name: dev-gcp\n  environment: dev\n  components:\n  - name: vpc\n    package: net-vpc\n    units: [dev/gcp/vpc]\n"
	if err := os.WriteFile(mapPath, []byte(m), 0o644); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(dir, "ledger.json")
	// As `gtfo state` writes it: the rows name the state file, not the unit.
	l := `{"rows":[{"address":"google_compute_network.n","type":"google_compute_network","state":"default.tfstate","stack":"x","component":"x","disposition":"converted"}],"overall":"UNKNOWN"}`
	if err := os.WriteFile(ledger, []byte(l), 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := cmdDiagram([]string{"--map", mapPath, "--ledger", "dev/gcp/vpc=" + ledger, "--json"}, &out); err != nil {
		t.Fatal(err)
	}
	var d gtfo.Diagram
	if err := json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	c := d.Stacks[0].Instances[0].Components[0]
	if c.ID != "component:dev-gcp@dev/vpc" || len(c.Resources) != 1 || c.Resources[0].Address != "google_compute_network.n" {
		t.Errorf("component: %+v", c)
	}
	for _, ext := range []string{".excalidraw", ".svg"} {
		if _, err := os.Stat(filepath.Join(dir, "map"+ext)); err != nil {
			t.Error(err)
		}
	}
}

// The estate, a source map, get_env and each unit's state, all at once.
func TestStructureDiagramLayers(t *testing.T) {
	dir := t.TempDir()
	write := func(path, body string) string {
		t.Helper()
		p := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mapPath := write("map.yaml", "estate: demo\nstacks:\n- name: s\n  environment: dev\n  components:\n  - {name: a, package: p, units: [a]}\n  - {name: b, package: p, units: [b]}\n  - {name: c, package: p, units: [c]}\n")
	for _, u := range []string{"a", "b", "c"} {
		write("estate/"+u+"/terragrunt.hcl", "terraform {\n  source = \"git::https://example.com/${get_env(\"ORG\", \"none\")}/m.git//net\"\n}\n")
	}
	write("checkout/net/main.tf", `resource "x" "declared" {}`)
	state := func(name string) string {
		return `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"x","name":"` + name + `","instances":[{"attributes":{"id":"live-` + name + `"}}]}]}`
	}
	write("states/a/terraform.tfstate", state("a"))
	bState := write("b.tfstate", state("b"))
	args := []string{"--map", mapPath, "--estate", filepath.Join(dir, "estate"), "--getenv", "ORG=acme",
		"--source-map", "https://example.com/acme/m.git=" + filepath.Join(dir, "checkout"),
		"--states", filepath.Join(dir, "states"), "--state", "b=" + bState}
	var out bytes.Buffer
	if err := cmdDiagram(append(args, "--json"), &out); err != nil {
		t.Fatal(err)
	}
	var d gtfo.Diagram
	if err := json.Unmarshal(out.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range d.Stacks[0].Instances[0].Components {
		for _, r := range c.Resources {
			got = append(got, r.Address+" "+r.From+" "+r.LiveID)
		}
	}
	if want := []string{"x.a state live-a", "x.b state live-b", "x.declared module "}; !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	out.Reset()
	if err := cmdDiagram(args, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "state read for 2 of 3 units") {
		t.Errorf("summary: %s", out.String())
	}
	for name, bad := range map[string][]string{
		"a state of no unit":            {"--map", mapPath, "--state", "z=" + bState},
		"a --states that is not there":  {"--map", mapPath, "--states", filepath.Join(dir, "nowhere")},
		"--source-map with no --estate": {"--map", mapPath, "--source-map", "u=d"},
	} {
		if err := cmdDiagram(bad, &out); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
