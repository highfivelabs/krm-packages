// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func tfInfraTree(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		p := filepath.Join(d, "tf-infra", "terragrunt")
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	t.Skip("no tf-infra checkout beside this repository")
	return ""
}

// On tf-infra's real tree the default structure is one Component per unit,
// every unit in exactly one, a Package per module source (not per unit),
// and the edges that leave a StackInstance pinned-external.
func TestStructureOnTfInfra(t *testing.T) {
	dir := tfInfraTree(t)
	units, err := ReadEstate(dir, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("tf-infra", units, dir)
	if err != nil {
		t.Fatal(err)
	}
	comps, pkgs, ext := m.Counts()
	if comps != len(units) {
		t.Errorf("%d Components from %d units", comps, len(units))
	}
	seen := map[string]int{}
	for _, s := range m.Stacks {
		names := map[string]bool{}
		for _, c := range s.Components {
			if names[c.Name] {
				t.Errorf("stack %s: component name %s twice", s.Name, c.Name)
			}
			names[c.Name] = true
			for _, u := range c.Units {
				seen[u]++
			}
		}
	}
	for _, u := range units {
		if seen[u.Rel] != 1 {
			t.Errorf("unit %s sits in %d Components, want 1", u.Rel, seen[u.Rel])
		}
	}
	if pkgs >= comps || pkgs < 30 {
		t.Errorf("%d Packages for %d Components: want one per module source, well under one per unit", pkgs, comps)
	}
	if ext == 0 {
		t.Error("no edge leaves a StackInstance; tf-infra has some (folder IDs)")
	}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, e := range c.External {
				if e.Status != "pinned-external" || e.Stack == s.Name {
					t.Errorf("%s/%s: external edge %+v is not a pinned-external edge to another stack", s.Name, c.Name, e)
				}
			}
			for _, w := range c.Wires {
				found := false
				for _, o := range s.Components {
					if o.Name == w.Component {
						found = true
					}
				}
				if !found {
					t.Errorf("%s/%s: wire to %s, which is not in the stack", s.Name, c.Name, w.Component)
				}
			}
		}
	}
	all := 0
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			all += len(c.External)
		}
	}
	t.Logf("%d Components, %d Packages, %d stacks, %d wired outputs and %d edges in all leave their StackInstance", comps, pkgs, len(m.Stacks), ext, all)
}

// The same estate gives the same bytes, and the map reads back.
func TestStructureIsDeterministicAndReadsBack(t *testing.T) {
	dir := tfInfraTree(t)
	units, err := ReadEstate(dir, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m1, _ := Structure("tf-infra", units, dir)
	m2, _ := Structure("tf-infra", units, dir)
	b1, err := m1.Encode()
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := m2.Encode()
	if string(b1) != string(b2) {
		t.Fatal("two runs gave different maps")
	}
	p := filepath.Join(t.TempDir(), "map.yaml")
	if err := os.WriteFile(p, b1, 0o644); err != nil {
		t.Fatal(err)
	}
	back, err := ReadMap(p)
	if err != nil {
		t.Fatal(err)
	}
	b3, _ := back.Encode()
	if string(b1) != string(b3) {
		t.Fatal("the map does not read back to itself")
	}
}

func miniEstate(t *testing.T) (string, []*TGUnit) {
	root := t.TempDir()
	writeTG(t, root, "dev/gcp/terragrunt.stack.hcl", "")
	writeTG(t, root, "dev/gcp/.terragrunt-stack/projects/p/terragrunt.hcl", "terraform { source = \"git::https://example.com/org/mods.git//project?ref=v1\" }\ninputs = { name = \"p\" }\n")
	writeTG(t, root, "dev/gcp/.terragrunt-stack/networks/n/terragrunt.hcl", `
terraform { source = "tfr:///org/net/google?version=1.2.3" }
dependency "project" { config_path = "../../projects/p" }
dependency "folder" { config_path = "../../../../../global/gcp/folders" }
inputs = { project_id = dependency.project.outputs.project_id, parent = dependency.folder.outputs.id }
`)
	writeTG(t, root, "dev/gcp/.terragrunt-stack/networks/m/terragrunt.hcl", `
terraform { source = "tfr:///org/net/google?version=9.9.9" }
dependencies { paths = ["../n"] }
inputs = { name = "m" }
`)
	writeTG(t, root, "global/gcp/folders/terragrunt.hcl", "terraform { source = \"tfr:///org/folders/google?version=1\" }\ninputs = { name = \"f\" }\n")
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return root, units
}

func TestStructureDefaults(t *testing.T) {
	root, units := miniEstate(t)
	m, err := Structure("mini", units, root)
	if err != nil {
		t.Fatal(err)
	}
	var dev *MapStack
	for _, s := range m.Stacks {
		if s.Name == "dev-gcp" {
			dev = s
		}
	}
	if dev == nil || dev.Environment != ImportedEnvironment || dev.Stack != "dev/gcp/terragrunt.stack.hcl" {
		t.Fatalf("stack dev-gcp: %+v", dev)
	}
	by := map[string]*MapComponent{}
	for _, c := range dev.Components {
		by[c.Name] = c
	}
	n, mm := by["networks-n"], by["networks-m"]
	if n == nil || mm == nil || by["projects-p"] == nil {
		t.Fatalf("components %v", by)
	}
	if n.Package != mm.Package || n.Package != "org-net-google" {
		t.Errorf("packages %q and %q: one Package per module source, not per version", n.Package, mm.Package)
	}
	if len(n.Wires) != 1 || n.Wires[0] != (MapWire{Input: "project_id", Component: "projects-p", Output: "project_id", Mechanism: "dependency"}) {
		t.Errorf("wires %+v", n.Wires)
	}
	if len(n.External) != 1 || n.External[0].Input != "parent" || n.External[0].Status != "pinned-external" || n.External[0].Unit != "global/gcp/folders" {
		t.Errorf("external %+v", n.External)
	}
	if len(mm.DependsOn) != 1 || mm.DependsOn[0] != "networks-n" {
		t.Errorf("order edge %+v", mm.DependsOn)
	}
	enc, _ := m.Encode()
	if !strings.Contains(string(enc), "pinned-external") {
		t.Error("the encoded map does not show pinned-external")
	}
}

// An override is data: a package override renames, a merge folds the
// Components into the first and keeps every state. One that names nothing is
// a finding, never ignored.
func TestStructureOverrides(t *testing.T) {
	root, units := miniEstate(t)
	m, _ := Structure("mini", units, root)
	p := &PackageOverride{Component: "projects-p"}
	p.Use.Name = "project-v2"
	m.Overrides = []MapOverride{
		{Package: p},
		{Merge: &MergeOverride{Into: "networks-n", Components: []string{"networks-m"}}},
		{Merge: &MergeOverride{Into: "networks-n", Components: []string{"nope"}}},
	}
	m.Apply()
	_, n := m.Component("dev/gcp/.terragrunt-stack/networks/m")
	if n == nil || n.Name != "networks-n" || len(n.Units) != 2 {
		t.Fatalf("merge: %+v", n)
	}
	if _, pc := m.Component("dev/gcp/.terragrunt-stack/projects/p"); pc.Package != "project-v2" {
		t.Errorf("package override: %q", pc.Package)
	}
	// The merged Component reads projects-p's output, so a reference gives
	// the order and dependsOn stays empty (BND-528).
	if len(n.DependsOn) != 0 {
		t.Errorf("merged DependsOn %v: a wired edge gives the order", n.DependsOn)
	}
	if !slices.ContainsFunc(n.Wires, func(w MapWire) bool { return w.Component == "projects-p" }) {
		t.Errorf("merged Wires %+v: want a wire from projects-p", n.Wires)
	}
	if len(m.Findings) != 1 || !strings.Contains(m.Findings[0].Reason, "nope") {
		t.Errorf("findings %+v", m.Findings)
	}
}

// A merge override that would make a dependency cycle (X depends on B, A
// depends on X, merge B into A) is refused with a finding and leaves the
// map as it was.
func TestStructureMergeRefusesCycle(t *testing.T) {
	m := &StructureMap{Stacks: []*MapStack{{Name: "s", Components: []*MapComponent{
		{Name: "a", Units: []string{"a"}, DependsOn: []string{"x"}},
		{Name: "b", Units: []string{"b"}},
		{Name: "x", Units: []string{"x"}, DependsOn: []string{"b"}},
	}}}, Overrides: []MapOverride{{Merge: &MergeOverride{Into: "a", Components: []string{"b"}}}}}
	m.Apply()
	if len(m.Stacks[0].Components) != 3 {
		t.Fatalf("the refused merge changed the map: %d components", len(m.Stacks[0].Components))
	}
	if len(m.Findings) != 1 || !strings.Contains(m.Findings[0].Reason, "cycle") || !strings.Contains(m.Findings[0].Reason, "a") {
		t.Fatalf("findings %+v, want one naming the cycle", m.Findings)
	}
	if _, c := m.Component("b"); c == nil || c.Name != "b" {
		t.Errorf("b is gone: %+v", c)
	}
}

// A package override with a version keeps the version.
func TestStructurePackageOverrideKeepsVersion(t *testing.T) {
	root, units := miniEstate(t)
	m, _ := Structure("mini", units, root)
	p := &PackageOverride{Component: "projects-p"}
	p.Use.Name = "project-v2"
	p.Use.Version = "1.4.0"
	m.Overrides = []MapOverride{{Package: p}}
	m.Apply()
	_, c := m.Component("dev/gcp/.terragrunt-stack/projects/p")
	if c.Package != "project-v2" || c.PackageVersion != "1.4.0" {
		t.Errorf("package %q version %q, want project-v2 1.4.0", c.Package, c.PackageVersion)
	}
	b, _ := m.Encode()
	var back StructureMap
	if err := yaml.UnmarshalStrict(b, &back); err != nil {
		t.Fatal(err)
	}
	if _, c := back.Component("dev/gcp/.terragrunt-stack/projects/p"); c.PackageVersion != "1.4.0" {
		t.Errorf("the version did not survive the round trip: %q", c.PackageVersion)
	}
}

// BND-528: an order-only edge a direct wire also gives is dropped; an edge
// implied only through another Component stays.
func TestPruneWiredKeepsTransitiveEdges(t *testing.T) {
	c := &MapComponent{
		Name:      "app",
		DependsOn: []string{"networking", "rg"},
		Orders:    []MapOrder{{Component: "networking"}, {Component: "rg"}},
		Wires:     []MapWire{{Input: "subnet", Component: "networking", Output: "id"}},
	}
	c.pruneWired()
	if !slices.Equal(c.DependsOn, []string{"rg"}) || len(c.Orders) != 1 || c.Orders[0].Component != "rg" {
		t.Errorf("DependsOn %v Orders %v: want only the transitive edge to rg", c.DependsOn, c.Orders)
	}
	c.Wires = nil
	c.DependsOn = []string{"rg"}
	c.pruneWired()
	if !slices.Equal(c.DependsOn, []string{"rg"}) {
		t.Errorf("an order-only edge with no wire was dropped: %v", c.DependsOn)
	}
}
