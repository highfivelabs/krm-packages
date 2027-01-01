// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func overridesOf(t *testing.T, lines string) []*override {
	t.Helper()
	file := filepath.Join(t.TempDir(), "overrides.txt")
	if err := os.WriteFile(file, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := readOverrides(file)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTwinsAgree(t *testing.T) {
	kinds := func() []*heldKind {
		return []*heldKind{
			{provider: kccName, group: "compute.cnrm.cloud.google.com", kind: "ComputePerInstanceConfig"},
			{provider: "hfl.config-connector-extensions", group: "compute.gcp.hfl.dev", kind: "ComputeRegionPerInstanceConfig"},
		}
	}
	const zonal = "google.kcc ComputePerInstanceConfig holds it keeps disks\n"
	err := judge(kinds(), overridesOf(t, zonal), map[string]bool{kccName: true, "ComputePerInstanceConfig": true})
	for _, name := range []string{"/ComputePerInstanceConfig", "/ComputeRegionPerInstanceConfig"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Fatalf("want a failure that names %s, got %v", name, err)
		}
	}
	said := zonal + "hfl.config-connector-extensions ComputeRegionPerInstanceConfig none it keeps nothing\n"
	if err := judge(kinds(), overridesOf(t, said), map[string]bool{"ComputePerInstanceConfig": true}); err != nil {
		t.Fatalf("a line that says why lets twins differ: %v", err)
	}
}

func TestOverrideGroups(t *testing.T) {
	kinds := func() []*heldKind {
		return []*heldKind{
			{provider: "p", group: "one.example", kind: "Profile"},
			{provider: "p", group: "two.example", kind: "Profile"},
		}
	}
	err := judge(kinds(), overridesOf(t, "p Profile access why\n"), nil)
	if err == nil || !strings.Contains(err.Error(), "several groups") {
		t.Fatalf("want a line that names no group to fail, got %v", err)
	}
	for line, want := range map[string][2]bool{"p one.*/Profile access why\n": {true, false}, "p */Profile access why\n": {true, true}} {
		k := kinds()
		if err := judge(k, overridesOf(t, line), nil); err != nil {
			t.Fatal(err)
		}
		if got := [2]bool{k[0].access != "", k[1].access != ""}; got != want {
			t.Errorf("%q: access %v, want %v", line, got, want)
		}
	}
}
