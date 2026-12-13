// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const bucketState = `{"version":4,"terraform_version":"1.9.0","resources":[
 {"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"demo-logs","project":"demo-p","location":"US"}}]}]}`

// Two stacks that hold the same kind and name, in two projects or two
// environments, are two destinations (BND-474 risk 1).
func TestLedgerDestinationKeyHasStack(t *testing.T) {
	l := &Ledger{}
	for _, st := range []string{"dev", "prod"} {
		l.Rows = append(l.Rows, &LedgerRow{Address: "a." + st, Stack: st, Component: "c", Disposition: DispConverted,
			To: []LedgerTarget{{Kind: "StorageBucket", Name: "logs"}}})
	}
	if v := l.Check(nil).Mapping; v.Status != Pass {
		t.Fatalf("mapping %s: %s", v.Status, v.Reason)
	}
	l.Rows[1].Stack = "dev"
	l.Rows[1].Component = "other"
	if v := l.Check(nil).Mapping; v.Status != Fail {
		t.Fatalf("two Components of one stack owning one object: %s", v.Status)
	}
}

// The estate ledger is built from the structure map: rows keyed by unit
// path, owned by the map's Component, placed in the unit's Package chart
// (BND-474 risks 2 and 3).
func TestEstateLedgerFromMap(t *testing.T) {
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeTG(t, dir, "dev/a/terraform.tfstate", bucketState)
	writeTG(t, dir, "prod/a/terraform.tfstate", bucketState)
	st, err := ParseState([]byte(bucketState))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Compose(ConvertState(st, k, Options{DeletionPolicy: "abandon"}).Objects, ComposeOptions{Name: "bucket"})
	if err != nil {
		t.Fatal(err)
	}
	m := &StructureMap{Stacks: []*MapStack{
		{Name: "dev", Components: []*MapComponent{{Name: "a", Package: "bucket", Units: []string{"dev/a"}}}},
		{Name: "prod", Components: []*MapComponent{{Name: "a", Package: "bucket", Units: []string{"prod/a"}}}},
	}}
	l, err := BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, Charts: map[string]*ChartSpec{"bucket": spec}})
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Rows) != 2 {
		t.Fatalf("%d rows", len(l.Rows))
	}
	r := l.Rows[0]
	if r.State != "dev/a" || r.Stack != "dev" || r.Component != "a" {
		t.Errorf("row owner: state %q stack %q component %q", r.State, r.Stack, r.Component)
	}
	if len(r.To) != 1 || r.To[0].Chart != "bucket" || r.To[0].ID != spec.Resources[0].ID {
		t.Errorf("row not placed: %+v", r.To)
	}
	v := l.Check(nil)
	if v.Mapping.Status != Pass || v.Accounting.Status != Pass {
		t.Errorf("accounting %s %s, mapping %s %s", v.Accounting.Status, v.Accounting.Reason, v.Mapping.Status, v.Mapping.Reason)
	}

	// A unit whose state is not there leaves accounting UNKNOWN, and a
	// chart that does not hold an object fails mapping.
	m.Stacks[1].Components[0].Units = []string{"prod/missing"}
	other := *spec
	other.Resources = nil
	l, err = BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, Charts: map[string]*ChartSpec{"bucket": &other}})
	if err != nil {
		t.Fatal(err)
	}
	v = l.Check(nil)
	if v.Accounting.Status != Unknown || !strings.Contains(v.Accounting.Reason, "prod/missing") {
		t.Errorf("accounting %s %s", v.Accounting.Status, v.Accounting.Reason)
	}
	if v.Mapping.Status != Fail || !strings.Contains(v.Mapping.Reason, "chart bucket") {
		t.Errorf("mapping %s %s", v.Mapping.Status, v.Mapping.Reason)
	}
}

// A Package may have several charts: each unit is placed in the one
// composed from it, and a unit no chart was composed for fails mapping. A
// state given for a unit the map does not have is refused.
func TestEstateLedgerResolvesChartsByUnit(t *testing.T) {
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeTG(t, dir, "dev/a/terraform.tfstate", bucketState)
	st, err := ParseState([]byte(bucketState))
	if err != nil {
		t.Fatal(err)
	}
	spec, err := Compose(ConvertState(st, k, Options{DeletionPolicy: "abandon"}).Objects, ComposeOptions{Name: "bucket-x1"})
	if err != nil {
		t.Fatal(err)
	}
	// The instance's name need not say which unit it is: two paths can
	// sanitize alike.
	spec.Fleet = &SpecFleet{Instances: []SpecInstance{{Name: "dev-a-2", Unit: "dev/a"}}}
	m := &StructureMap{Stacks: []*MapStack{{Name: "dev", Components: []*MapComponent{{Name: "a", Package: "bucket", Units: []string{"dev/a"}}}}}}
	l, err := BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, Charts: map[string]*ChartSpec{"bucket-x1": spec}})
	if err != nil {
		t.Fatal(err)
	}
	if to := l.Rows[0].To; len(to) != 1 || to[0].Chart != "bucket-x1" {
		t.Errorf("row not placed in the unit's chart: %+v", to)
	}
	stale := *spec
	if _, err := BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, Charts: map[string]*ChartSpec{"bucket-x1": spec, "bucket-x2": &stale}}); err == nil {
		t.Error("two charts composed for one unit were accepted")
	}
	spec.Fleet = nil
	l, err = BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, Charts: map[string]*ChartSpec{"bucket-x1": spec}})
	if err != nil {
		t.Fatal(err)
	}
	if v := l.Check(nil).Mapping; v.Status != Fail || !strings.Contains(v.Reason, "none of the charts") {
		t.Errorf("mapping %s %s", v.Status, v.Reason)
	}
	if _, err := BuildEstateLedger(m, k, EstateLedgerOptions{StateDir: dir, States: map[string]string{"dev/typo": "x"}}); err == nil {
		t.Error("a state for no unit was accepted")
	}
}

// Edges name Components on both ends, never a unit path (BND-474 risk 6).
func TestLedgerExternalEdgesNameComponents(t *testing.T) {
	m := &StructureMap{Stacks: []*MapStack{
		{Name: "g", Components: []*MapComponent{{Name: "folders", Units: []string{"global/folders"}}}},
		{Name: "s", Components: []*MapComponent{{Name: "b", Units: []string{"u/b"},
			External: []MapExternal{{Input: "f", Stack: "g", Unit: "global/folders", Output: "id", Status: "pinned-external"}}}}},
	}}
	l := &Ledger{}
	l.Assign(m)
	if len(l.Edges) != 1 || l.Edges[0].To != "g/folders" {
		t.Errorf("edges %+v", l.Edges)
	}
}

// Units whose names sanitize alike still get one Component each, with names
// of their own, and a finding (BND-474 risk 4).
func TestStructureComponentNamesAreUnique(t *testing.T) {
	root := t.TempDir()
	writeTG(t, root, "dev/gcp/terragrunt.stack.hcl", "")
	for _, u := range []string{"net/a", "net-a", "net_a"} {
		writeTG(t, root, "dev/gcp/.terragrunt-stack/"+u+"/terragrunt.hcl", "terraform { source = \"tfr:///org/net/google?version=1\" }\ninputs = {}\n")
	}
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("e", units, root)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, c := range m.Stacks[0].Components {
		if seen[c.Name] {
			t.Errorf("component name %s twice", c.Name)
		}
		seen[c.Name] = true
	}
	if len(seen) != 3 {
		t.Errorf("%d names for 3 units", len(seen))
	}
	if len(m.Findings) != 0 {
		t.Errorf("a renamed Component is not a blocking finding: %v", m.Findings)
	}
}

// A merge keeps what the merged-in Component ran (BND-474 risk 5).
func TestStructureMergeKeepsModules(t *testing.T) {
	m := &StructureMap{Stacks: []*MapStack{{Name: "s", Components: []*MapComponent{
		{Name: "a", Package: "pa", Source: "tfr:///a", Units: []string{"u/a"}},
		{Name: "b", Package: "pb", Source: "tfr:///b", Units: []string{"u/b"}},
	}}}, Overrides: []MapOverride{{Merge: &MergeOverride{Into: "a", Components: []string{"b"}}}}}
	m.Apply()
	c := m.Stacks[0].Components[0]
	if len(c.Merged) != 1 || c.Merged[0].Package != "pb" || c.Merged[0].Source != "tfr:///b" || c.Merged[0].Units[0] != "u/b" {
		t.Errorf("merged modules %+v", c.Merged)
	}
}

// The counts the tf-infra estate gives (79 units, 47 Packages, 10 stacks,
// 12 edges leaving a StackInstance) hold on a generated estate of the same
// shape, so CI covers them without a sibling checkout (BND-474 risk 7).
func TestStructureCountsOnGeneratedEstate(t *testing.T) {
	root := shapedEstate(t, 79, 47, 10, 12)
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("shaped", units, root)
	if err != nil {
		t.Fatal(err)
	}
	c, p, x := m.Counts()
	if len(units) != 79 || c != 79 || p != 47 || len(m.Stacks) != 10 || x != 12 || len(m.Findings) != 0 {
		t.Errorf("units %d components %d packages %d stacks %d external %d findings %v", len(units), c, p, len(m.Stacks), x, m.Findings)
	}
}

// shapedEstate writes an estate of nUnits units over nStacks stacks (the
// first seven with a stack file, the rest plain roots), running nPkgs
// module sources, with nExternal wired edges between stacks.
func shapedEstate(t *testing.T, nUnits, nPkgs, nStacks, nExternal int) string {
	t.Helper()
	root := t.TempDir()
	stack := func(i int) string { return fmt.Sprintf("env%d/cloud", i) }
	for i := 0; i < 7 && i < nStacks; i++ {
		writeTG(t, root, stack(i)+"/terragrunt.stack.hcl", "")
	}
	unitPath := func(n int) string {
		s := n % nStacks
		dir := stack(s)
		if s < 7 {
			dir += "/.terragrunt-stack"
		}
		return filepath.Join(root, dir, fmt.Sprintf("u%d", n))
	}
	ext := 0
	for n := 0; n < nUnits; n++ {
		s := n % nStacks
		dir := unitPath(n)
		body := fmt.Sprintf("terraform { source = \"tfr:///org/m%d/google?version=1\" }\n", n%nPkgs)
		// Units after the first round read a unit of the stack before theirs.
		if s > 0 && n >= nStacks && ext < nExternal {
			ext++
			dep, err := filepath.Rel(dir, unitPath(s-1))
			if err != nil {
				t.Fatal(err)
			}
			body += fmt.Sprintf("dependency \"up\" { config_path = %q }\ninputs = { parent = dependency.up.outputs.id }\n", filepath.ToSlash(dep))
		}
		writeTG(t, root, relTo(root, filepath.Join(dir, "terragrunt.hcl")), body)
	}
	if ext != nExternal {
		t.Fatalf("made %d external edges, want %d", ext, nExternal)
	}
	return root
}
