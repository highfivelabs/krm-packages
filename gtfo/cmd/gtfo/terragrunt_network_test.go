// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The checked-in Terragrunt network estate composes and proves every
// chart against its states. It has resources whose resourceID is all
// digits, which once panicked the composer, and Package names over
// Helm's 53-character release name limit, which once failed every proof
// (BND-521).
func TestUnitsProvesTheTerragruntNetworkEstate(t *testing.T) {
	fixture, err := filepath.Abs("../../fixtures-terragrunt")
	if err != nil {
		t.Fatal(err)
	}
	scratch, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mapPath, out := filepath.Join(scratch, "map.yaml"), filepath.Join(scratch, "units")
	if err := runStructure([]string{"--estate", filepath.Join(fixture, "network"), "--base-dir", fixture, "--out", mapPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	var report strings.Builder
	bad, err := runUnits([]string{"--estate", fixture, "--map", mapPath, "--states", "../../internal/gtfo/testdata/terragrunt",
		"--kcc", "../../internal/gtfo/testdata/kcc", "--out", out}, &report)
	if err != nil || bad != 0 {
		t.Fatalf("%d unproven, %v:\n%s", bad, err, &report)
	}
	proofs, err := filepath.Glob(filepath.Join(out, "*", "verify.md"))
	if err != nil || len(proofs) != 3 {
		t.Fatalf("charts %v, %v", proofs, err)
	}
	for _, p := range proofs {
		b, err := os.ReadFile(p)
		if err != nil || !strings.Contains(string(b), "zero diff") {
			t.Errorf("%s: %v\n%s", p, err, b)
		}
	}
	// The digit IDs are the instance's adoption binding.
	b, err := os.ReadFile(filepath.Join(out, "terraform-google-network-modules-network-firewall-policy", "instances", "network-network-firewall-policy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`computenetworkfirewallpolicyrule-rules-1000: "1000"`, `computenetworkfirewallpolicyrule-rules-2000: "2000"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %s in:\n%s", want, b)
		}
	}
}
