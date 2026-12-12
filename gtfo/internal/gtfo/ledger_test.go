// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import "testing"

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
