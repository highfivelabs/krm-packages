// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"regexp"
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

// accessWord is a word that often names a kind that lets somebody in, wherever
// it sits in the name.
var accessWord = regexp.MustCompile(`(?i)access|grant|permission|role|user|acl|login|credential|principal|policybinding|member|trust|auth|token|key|secret|share|federat|sso|saml|oidc|assignment`)

// accessName matches how a name ends, so a kind of a new release can let
// somebody in without matching it. Each such worded kind is judged by a person:
// an access override, or a line of not-access.txt.
func TestWordedKindsAreJudged(t *testing.T) {
	lines := func(name string) []string {
		data, err := os.ReadFile(filepath.Join("..", "..", "providers", "holding", name))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, line := range strings.Split(string(data), "\n") {
			if line != "" && !strings.HasPrefix(line, "#") {
				out = append(out, line)
			}
		}
		return out
	}
	plain := map[string]bool{}
	for _, line := range lines("not-access.txt") {
		fields := strings.Fields(line)
		for _, kind := range fields[1:] {
			plain[fields[0]+"/"+kind] = true
		}
	}
	used := map[string]bool{}
	for _, line := range lines("kinds.txt") {
		gk := strings.TrimSuffix(strings.Fields(line)[1], ":")
		_, kind, _ := strings.Cut(gk, "/")
		if strings.Contains(line, "; access: ") || !accessWord.MatchString(kind) {
			continue
		}
		used[gk] = true
		if !plain[gk] {
			t.Errorf("%s: does it let somebody in? Say `access` in overrides.txt, or list it in not-access.txt", gk)
		}
	}
	for gk := range plain {
		if !used[gk] {
			t.Errorf("%s: not-access.txt lists it, but no release has it off the access list", gk)
		}
	}
}
