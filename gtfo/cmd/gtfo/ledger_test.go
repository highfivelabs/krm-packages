// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gtfo ledger reads the map, the units' states and the composed charts, and
// writes a ledger whose rows say where each instance went (BND-474).
func TestCmdLedger(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) string {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	state := write("states/dev/a/terraform.tfstate", `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"demo-logs","project":"demo-p","location":"US"}}]}]}`)
	m := write("map.yaml", "estate: e\nstacks:\n- name: dev\n  environment: dev\n  components:\n  - name: a\n    package: bucket\n    units: [dev/a]\n")
	const kcc = "../../internal/gtfo/testdata/kcc"
	if _, err := cmdCompose([]string{"--kcc", kcc, "--state", state, "--single", "bucket", "--out", filepath.Join(dir, "charts")}); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := cmdLedger([]string{"--kcc", kcc, "--map", m, "--states", filepath.Join(dir, "states"), "--charts", filepath.Join(dir, "charts"), "--out", out}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(out, "ledger.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"state": "dev/a"`, `"component": "a"`, `"chart": "bucket"`, `"scope": "demo-p"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("ledger.json holds no %s:\n%s", want, b)
		}
	}
}
