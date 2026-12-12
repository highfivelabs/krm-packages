// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"strings"
	"testing"
)

func resourceIDs(t *testing.T, m *StructureMap, opt DiagramOptions) (map[string]int, *Diagram) {
	t.Helper()
	d, err := BuildDiagram(m, opt)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int{}
	for _, in := range allInstances(d) {
		for _, c := range in.Components {
			for _, r := range c.Resources {
				ids[r.ID]++
			}
		}
	}
	return ids, d
}

const oneNetwork = `{"mode":"managed","type":"google_compute_network","name":"n","provider":"p","instances":[{"attributes":{"id":"x"}}]}`

// A resource's ID names its unit, so it stays when its Component gains a
// unit, and two units' resources of one address do not share it.
func TestDiagramResourceIDsSurviveAMerge(t *testing.T) {
	states := map[string]*State{"dev/a": diagramState(t, oneNetwork), "dev/b": diagramState(t, oneNetwork)}
	m := &StructureMap{Stacks: []*MapStack{{Name: "dev", Environment: "dev", Components: []*MapComponent{
		{Name: "a", ID: "dev@dev/a", Units: []string{"dev/a"}},
		{Name: "b", ID: "dev@dev/b", Units: []string{"dev/b"}},
	}}}}
	before, _ := resourceIDs(t, m, DiagramOptions{States: states})
	m.Overrides = []MapOverride{{Merge: &MergeOverride{Into: "a", Components: []string{"b"}}}}
	m.Apply()
	after, _ := resourceIDs(t, m, DiagramOptions{States: states})
	for id, n := range before {
		if after[id] != n || n != 1 {
			t.Errorf("%s: %d before, %d after the merge (%v)", id, n, after[id], after)
		}
	}
	if len(before) != 2 {
		t.Errorf("IDs %v, want two", before)
	}
}

// Two rows of one address with no unit to tell them apart still get IDs of
// their own, and a row a unit's state does not hold is a finding.
func TestDiagramLedgerRowsKeepTheirOwnIDs(t *testing.T) {
	m := &StructureMap{Stacks: []*MapStack{{Name: "dev", Environment: "dev", Components: []*MapComponent{
		{Name: "a", Units: []string{"dev/a"}},
	}}}}
	row := func(state, address string) *LedgerRow {
		return &LedgerRow{State: state, Component: "a", Stack: "dev", Address: address, Disposition: DispConverted}
	}
	ids, _ := resourceIDs(t, m, DiagramOptions{Ledger: &Ledger{Rows: []*LedgerRow{row("x", "t.n"), row("y", "t.n")}}})
	for id, n := range ids {
		if n != 1 {
			t.Errorf("%s is %d resources", id, n)
		}
	}
	_, d := resourceIDs(t, m, DiagramOptions{
		States: map[string]*State{"dev/a": diagramState(t, oneNetwork)},
		Ledger: &Ledger{Rows: []*LedgerRow{row("dev/a", "google_storage_bucket.gone")}},
	})
	if !strings.Contains(strings.Join(d.Findings, "\n"), "google_storage_bucket.gone") {
		t.Errorf("findings %v", d.Findings)
	}
}

// A unit added later that sorts first does not take an imported Component's
// name.
func TestImportKeepsNamesWhenAnEarlierUnitArrives(t *testing.T) {
	root := t.TempDir()
	writeTG(t, root, "dev/net_a/terragrunt.hcl", "inputs = {}\n")
	step := func(prev *StructureMap) *StructureMap {
		t.Helper()
		opt := ImportOptions{Base: root, Dir: root, Prev: prev}
		units, err := ReadImport(opt, TerragruntOptions{})
		if err != nil {
			t.Fatal(err)
		}
		m, err := Import(units, opt)
		if err != nil {
			t.Fatal(err)
		}
		m.Base = "."
		return m
	}
	first := step(nil)
	_, was := first.Component("dev/net_a")
	writeTG(t, root, "dev/net.a/terragrunt.hcl", "inputs = {}\n")
	_, now := step(first).Component("dev/net_a")
	if now.Name != was.Name || now.ID != was.ID {
		t.Errorf("renamed: %s (%s) is now %s (%s)", was.Name, was.ID, now.Name, now.ID)
	}
}
