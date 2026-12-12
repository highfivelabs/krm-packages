// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
	if c.ID != "component:dev-gcp/vpc" || len(c.Resources) != 1 || c.Resources[0].Address != "google_compute_network.n" {
		t.Errorf("component: %+v", c)
	}
	for _, ext := range []string{".excalidraw", ".svg"} {
		if _, err := os.Stat(filepath.Join(dir, "map"+ext)); err != nil {
			t.Error(err)
		}
	}
}
