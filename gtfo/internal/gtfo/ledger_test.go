// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"strings"
	"testing"
)

const ledgerState = `{"version":4,"terraform_version":"1.9.0","resources":[
 {"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[
   {"attributes":{"name":"b"}},
   {"deposed":"abc123","attributes":{"name":"b-old"}}]},
 {"module":"module.k","mode":"managed","type":"kubernetes_namespace","name":"ns","provider":"provider[\"registry.terraform.io/hashicorp/kubernetes\"]","instances":[
   {"index_key":"a","attributes":{}}]},
 {"mode":"data","type":"google_project","name":"p","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{}}]}
]}`

// Deposed instances and in-cluster resources stay in the ledger, each with
// its disposition; the converter's own result drops them from the objects
// (BND-469 slice 1).
func TestLedgerKeepsDeposedAndInCluster(t *testing.T) {
	st, err := ParseState([]byte(ledgerState))
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{
		Objects: []*Object{{Source: "google_storage_bucket.b", Kind: "StorageBucket", Obj: map[string]any{"metadata": map[string]any{"name": "b"}}}},
		Findings: []Finding{
			{"module.k.kubernetes_namespace.ns[\"a\"]", "kubernetes_namespace", "in-cluster", "a Kubernetes object"},
			{"data.google_project.p", "google_project", "terraform-only", "a data source reads"},
		},
	}
	l := BuildLedger(st, res, "main")
	if len(l.Rows) != 4 {
		t.Fatalf("%d rows, want 4 (every instance of the state): %+v", len(l.Rows), l.Count())
	}
	cases := []struct{ addr, deposed, disp string }{
		{"google_storage_bucket.b", "", DispConverted},
		{"google_storage_bucket.b", "abc123", DispDeposed},
		{`module.k.kubernetes_namespace.ns["a"]`, "", DispInCluster},
		{"data.google_project.p", "", DispTerraformOnl},
	}
	for _, c := range cases {
		r := l.Row(c.addr, c.deposed)
		if r == nil {
			t.Errorf("no row for %s %s", c.addr, c.deposed)
			continue
		}
		if r.Disposition != c.disp {
			t.Errorf("%s %s: disposition %s, want %s", c.addr, c.deposed, r.Disposition, c.disp)
		}
		if r.State != "main" {
			t.Errorf("%s: state %q, want main", c.addr, r.State)
		}
	}
}

// A composed chart's objects carry no Terraform address; the ledger row
// holds the chart and the resource ID instead.
func TestLedgerKeepsComposedProvenance(t *testing.T) {
	st, err := ParseState([]byte(ledgerState))
	if err != nil {
		t.Fatal(err)
	}
	obj := &Object{Source: "google_storage_bucket.b", Kind: "StorageBucket", Obj: map[string]any{
		"apiVersion": "storage.cnrm.cloud.google.com/v1beta1", "kind": "StorageBucket",
		"metadata": map[string]any{"name": "b", "annotations": map[string]any{AnnAddress: "google_storage_bucket.b"}}}}
	l := BuildLedger(st, &Result{Objects: []*Object{obj}}, "main")
	spec, err := Compose([]*Object{obj}, ComposeOptions{Name: "bucket"})
	if err != nil {
		t.Fatal(err)
	}
	l.Place("bucket", []*Object{obj}, spec)
	for _, r := range spec.Resources {
		if _, ok := dig(r.Object, "metadata", "annotations", AnnAddress).(string); ok {
			t.Errorf("object %s still carries the Terraform address", r.ID)
		}
	}
	r := l.Row("google_storage_bucket.b", "")
	if len(r.To) != 1 || r.To[0].Chart != "bucket" || r.To[0].ID == "" {
		t.Fatalf("row does not say where the chart put it: %+v", r.To)
	}
	if r.To[0].ID != spec.Resources[0].ID {
		t.Errorf("ID %q, want %q", r.To[0].ID, spec.Resources[0].ID)
	}
}

func objAt(src, kind, name string, folded ...string) *Object {
	return &Object{Source: src, Kind: kind, Folded: folded, Obj: map[string]any{"metadata": map[string]any{"name": name}}}
}

const mapState = `{"version":4,"resources":[
 {"mode":"managed","type":"github_repository","name":"r","provider":"provider[\"registry.terraform.io/integrations/github\"]","instances":[{"attributes":{}}]},
 {"mode":"managed","type":"aws_ssoadmin_permission_set","name":"p","provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"attributes":{}}]},
 {"mode":"managed","type":"aws_ssoadmin_managed_policy_attachment","name":"a","provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"attributes":{}}]},
 {"mode":"managed","type":"aws_ssoadmin_permission_set_inline_policy","name":"i","provider":"provider[\"registry.terraform.io/hashicorp/aws\"]","instances":[{"attributes":{}}]}
]}`

func twoUnitMap() *StructureMap {
	return &StructureMap{Stacks: []*MapStack{{Name: "s", Environment: "dev", Components: []*MapComponent{
		{Name: "gh", Units: []string{"dev/gh"}},
		{Name: "sso", Units: []string{"dev/sso"}},
	}}}}
}

// One-to-many (a repository becomes three kinds) and many-to-one (three
// resources fold into one PermissionSet) both stay in the ledger, and the
// mapping verdict passes them; accounting, mapping, state_no_op and
// live_no_op are four results, with the last two UNKNOWN (BND-469 slice 2).
func TestLedgerMappingGraphAndVerdicts(t *testing.T) {
	st, err := ParseState([]byte(mapState))
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{Objects: []*Object{
		objAt("github_repository.r", "Repository", "r"),
		objAt("github_repository.r", "RepositoryTopics", "r"),
		objAt("github_repository.r", "RepositoryVulnerabilityAlerts", "r"),
		objAt("aws_ssoadmin_permission_set.p", "PermissionSet", "p", "aws_ssoadmin_managed_policy_attachment.a", "aws_ssoadmin_permission_set_inline_policy.i"),
	}}
	// The state holds all four resources; split them between two units.
	l := BuildLedger(st, res, "dev/gh")
	for _, r := range l.Rows {
		if r.Type != "github_repository" {
			r.State = "dev/sso"
		}
	}
	l.Assign(twoUnitMap())
	v := l.Check(nil)
	if v.Accounting.Status != Pass {
		t.Errorf("accounting %+v", v.Accounting)
	}
	if v.Mapping.Status != Pass || v.Mapping.Detail["one_to_many"] != 1 || v.Mapping.Detail["many_to_one"] != 1 {
		t.Errorf("mapping %+v: want PASS with one one-to-many and one many-to-one", v.Mapping)
	}
	if got := l.Row("aws_ssoadmin_managed_policy_attachment.a", ""); got.Disposition != DispConverted || len(got.To) != 1 || got.To[0].Kind != "PermissionSet" {
		t.Errorf("the folded resource does not point at its PermissionSet: %+v", got)
	}
	if v.StateNoOp.Status != Unknown || v.LiveNoOp.Status != Unknown {
		t.Errorf("state_no_op %s, live_no_op %s: both UNKNOWN until proven", v.StateNoOp.Status, v.LiveNoOp.Status)
	}
	if v.Overall() != Unknown {
		t.Errorf("overall %s: UNKNOWN never rolls up into a pass", v.Overall())
	}
}

// Failures stay apart: an unaccounted instance fails accounting only; an
// object owned by two Components fails mapping only.
func TestLedgerVerdictsFailSeparately(t *testing.T) {
	st, _ := ParseState([]byte(mapState))
	res := &Result{Objects: []*Object{
		objAt("github_repository.r", "Repository", "r"),
		objAt("aws_ssoadmin_permission_set.p", "PermissionSet", "p"),
	}}
	l := BuildLedger(st, res, "dev/gh")
	for _, r := range l.Rows {
		if r.Type != "github_repository" {
			r.State = "dev/sso"
		}
	}
	l.Assign(twoUnitMap())
	v := l.Check(nil)
	if v.Accounting.Status != Fail || v.Mapping.Status != Pass {
		t.Errorf("accounting %s, mapping %s: want FAIL and PASS (two instances have no disposition)", v.Accounting.Status, v.Mapping.Status)
	}
	if v.Overall() != Fail {
		t.Errorf("overall %s", v.Overall())
	}

	// The same object claimed from two Components.
	l2 := &Ledger{Rows: []*LedgerRow{
		{Address: "a.x", State: "dev/gh", Disposition: DispConverted, To: []LedgerTarget{{Kind: "K", Name: "n"}}},
		{Address: "b.x", State: "dev/sso", Disposition: DispConverted, To: []LedgerTarget{{Kind: "K", Name: "n"}}},
	}}
	l2.Assign(twoUnitMap())
	v2 := l2.Check(nil)
	if v2.Accounting.Status != Pass || v2.Mapping.Status != Fail || !strings.Contains(v2.Mapping.Reason, "owned by") {
		t.Errorf("accounting %s, mapping %+v", v2.Accounting.Status, v2.Mapping)
	}
}

// A state in no Component fails the partition.
func TestLedgerPartitionNeedsAComponent(t *testing.T) {
	l := &Ledger{Rows: []*LedgerRow{{Address: "a.x", State: "dev/other", Disposition: DispTerraformOnl}}}
	l.Assign(twoUnitMap())
	if v := l.Check(nil); v.Mapping.Status != Fail || !strings.Contains(v.Mapping.Reason, "no Component") {
		t.Errorf("mapping %+v", v.Mapping)
	}
}

// Edges from the map: references inside the StackInstance are wired, the
// ones that leave it stay pinned-external.
func TestLedgerEdges(t *testing.T) {
	m := &StructureMap{Stacks: []*MapStack{{Name: "s", Components: []*MapComponent{
		{Name: "a", Units: []string{"u/a"}},
		{Name: "b", Units: []string{"u/b"}, DependsOn: []string{"a"}, Wires: []MapWire{{Input: "p", Component: "a", Output: "id"}},
			External: []MapExternal{{Input: "f", Stack: "other", Unit: "g/f", Output: "id", Status: "pinned-external"}}},
	}}}}
	l := &Ledger{}
	l.Assign(m)
	got := map[string]int{}
	for _, e := range l.Edges {
		got[e.Status]++
	}
	if got["referenced"] != 1 || got["pinned-external"] != 1 || got["ordered"] != 0 {
		t.Errorf("edges %+v", l.Edges)
	}
}

// On the AWS fixture the converter folds three Identity Center resources
// into one PermissionSet and makes two kinds of an account: the ledger keeps
// both shapes, and the mapping verdict passes them.
func TestLedgerOnAWSFixture(t *testing.T) {
	st := awsOrgSSOState()
	res := ConvertState(st, &KCC{}, Options{})
	l := BuildLedger(st, res, "global/aws/org")
	byType := map[string][]*LedgerRow{}
	for _, r := range l.Rows {
		byType[r.Type] = append(byType[r.Type], r)
	}
	acct := byType["aws_organizations_account"][0]
	if len(acct.To) != 2 {
		t.Errorf("account: %d destinations, want 2 (Account, AccountPlacement): %+v", len(acct.To), acct.To)
	}
	for _, ty := range []string{"aws_ssoadmin_managed_policy_attachment", "aws_ssoadmin_permission_set_inline_policy"} {
		var folded int
		for _, r := range byType[ty] {
			if len(r.To) == 1 && r.To[0].Kind == "PermissionSet" {
				folded++
			}
		}
		if folded != 1 {
			t.Errorf("%s: %d rows point at the PermissionSet, want 1", ty, folded)
		}
	}
	gap := 0
	for _, r := range l.Rows {
		if r.Disposition == DispGap {
			gap++
		}
	}
	if gap != 1 {
		t.Errorf("%d gaps, want the one attachment outside the state", gap)
	}
	m := &StructureMap{Stacks: []*MapStack{{Name: "global-aws", Components: []*MapComponent{{Name: "org", Units: []string{"global/aws/org"}}}}}}
	l.Assign(m)
	v := l.Check(nil)
	if v.Mapping.Status != Pass || v.Mapping.Detail["one_to_many"] < 1 || v.Mapping.Detail["many_to_one"] < 1 {
		t.Errorf("mapping %+v", v.Mapping)
	}
	if v.Accounting.Status != Pass {
		t.Errorf("accounting %+v", v.Accounting)
	}
}
