// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package regions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const root = "../.."

// The rule gives the codes BND-52 names, and leaves alone what it cannot
// shorten.
func TestRule(t *testing.T) {
	for r, want := range map[string]string{
		"us-east4": "use4", "northamerica-northeast1": "nane1", "asia-south1": "ass1",
		"europe-west10": "euw10", "us-east-1": "use1", "ap-southeast-1": "apse1",
		"eastus2": "", "us-gov-east-1": "", "eusc-de-east-1": "",
	} {
		if got := Rule(r); got != want {
			t.Errorf("Rule(%q) = %q, want %q", r, got, want)
		}
	}
}

// The source loads: every region has a code and no two regions of one
// provider share one. The template holds the table (CI fails until
// bin/catalogtool regions has been run).
func TestTableCurrent(t *testing.T) {
	tab, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"gcp", "aws", "azure"} {
		if len(tab[p]) == 0 {
			t.Errorf("no %s regions", p)
		}
	}
	if _, err := Write(root, true); err != nil {
		t.Fatal(err)
	}
}

// Two regions of one provider with the same code fail the load.
func TestCollision(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(Source)), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "gcp:\n  byRule: [us-east1]\n  codes: {us-east-one: use1}\naws:\n  byRule: [us-east-1]\n"
	if err := os.WriteFile(filepath.Join(dir, Source), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "gcp: us-east-one and us-east1 share the code use1") {
		t.Fatalf("want a gcp collision (and none across providers), got %v", err)
	}
	if strings.Contains(err.Error(), "aws") {
		t.Fatalf("the same code under two providers is not a collision: %v", err)
	}
}
