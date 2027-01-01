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

func TestTwinsAgreeOnAccess(t *testing.T) {
	kinds := []*heldKind{
		{provider: kccName, group: "compute.cnrm.cloud.google.com", kind: "ComputeDiskResourcePolicyAttachment"},
		{provider: "hfl.config-connector-extensions", group: "compute.gcp.hfl.dev", kind: "ComputeDiskResourcePolicyAttachment"},
	}
	lines := "google.kcc ComputeDiskResourcePolicyAttachment noaccess a schedule\n"
	err := judge(kinds, overridesOf(t, lines), map[string]bool{})
	if err == nil || !strings.Contains(err.Error(), "is not on the access list") {
		t.Fatalf("want a failure for twins of which one is on the access list, got %v", err)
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
// it sits in the name. A CA is a word of its own: `Ca` or `CA`, not the start
// of Cache. policyWord counts only for the providers whose policies say who may
// do what.
var (
	accessWord = regexp.MustCompile(`(?i:access|grant|fork|permission|role|user|acl|login|credential|principal|policybinding|member|` +
		`trust|auth|token|key|secret|share|federat|sso|saml|oidc|privilege|admin|identity|client|certificate|group|` +
		`issuer|invitation|delegat|owner|assign|binding|protection|scope|crl|mfa|support|ruleset|sign.?in|sign.?up|signing|` +
		`entitlement|approv|posture|gpg|restriction|lbac|public$|factors?$|(?-i:Factor[A-Z]))|(?:Ca|CA)(?:s?$|[A-Z0-9])`)
	policyWord      = regexp.MustCompile(`Polic(y|ies)`)
	policyProviders = regexp.MustCompile(`^hfl\.(okta|vault|cloudflare|github)-`)
)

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
		provider, gk := strings.Fields(line)[0], strings.TrimSuffix(strings.Fields(line)[1], ":")
		_, kind, _ := strings.Cut(gk, "/")
		worded := accessWord.MatchString(kind) || policyProviders.MatchString(provider) && policyWord.MatchString(kind)
		if strings.Contains(line, "; access: ") || !worded {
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
