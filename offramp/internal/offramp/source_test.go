// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func readStates(t *testing.T, paths map[string]string) map[string]*State {
	t.Helper()
	out := map[string]*State{}
	for name, p := range paths {
		st, err := ReadState(p)
		if err != nil {
			t.Fatal(err)
		}
		out[name] = st
	}
	return out
}

func fleetStates(t *testing.T, names ...string) map[string]*State {
	t.Helper()
	paths := map[string]string{}
	for _, n := range names {
		paths[n] = filepath.Join("testdata/source/fleet", n, "terraform.tfstate")
	}
	return readStates(t, paths)
}

// Each instance's inputs come back from its state: whole variables, the
// provider's default project (project_id), a conditional count
// (create_bucket) and a child module's for_each (readers).
func TestInferInputs(t *testing.T) {
	m := readApp(t)
	for name, st := range fleetStates(t, fleetInstances...) {
		inf := m.Infer(st)
		want := tfvars(t, filepath.Join("testdata/source/fleet", name, "terraform.tfvars"))
		for _, v := range m.Variables {
			if _, ok := want[v.Name]; !ok {
				want[v.Name] = v.DefaultJSON()
			}
		}
		if !sameValue(inf.Values, want) {
			t.Errorf("%s: inferred %s, want %s", name, jsonText(inf.Values), jsonText(want))
		}
		if len(inf.Conflicts)+len(inf.Unread)+len(inf.Unknown) > 0 {
			t.Errorf("%s: %v %v %v", name, inf.Conflicts, inf.Unread, inf.Unknown)
		}
		if got := inf.From["project_id"]; got != "google_compute_network.vpc (provider project)" {
			t.Errorf("%s: project_id read from %q", name, got)
		}
	}
}

// Declared and varies: a confirmed value with the declared type, default
// and description. Declared but the same everywhere: unused flexibility,
// kept optional and asked about.
func TestEvidenceFleet(t *testing.T) {
	m := readApp(t)
	ev := m.Evidence(fleetStates(t, fleetInstances...))
	status := map[string]string{}
	for _, v := range ev.Variables {
		status[v.Name] = v.Status
	}
	want := map[string]string{
		"name": VarVaries, "region": VarVaries, "machine_type": VarVaries, "node_count": VarVaries, "readers": VarVaries, "network_description": VarVaries,
		"project_id": VarConstant, "storage_class": VarConstant, "create_bucket": VarConstant,
	}
	if !reflect.DeepEqual(status, want) {
		t.Errorf("statuses %v, want %v", status, want)
	}
	mt := varEvidence(ev, "machine_type")
	if mt.Type != "string" || mt.Default != "e2-standard-4" || mt.Description != "The node pool's machine type." || len(mt.Allowed) != 3 {
		t.Errorf("machine_type carries %+v", mt)
	}
	if !varEvidence(ev, "create_bucket").Structural {
		t.Error("create_bucket decides module.assets' count")
	}
	if len(ev.Findings) > 0 {
		t.Errorf("findings: %+v", ev.Findings)
	}
	// project_id is placement: always a value, never asked about.
	if len(ev.Questions) != 1 {
		t.Fatalf("questions: %+v", ev.Questions)
	}
	q := ev.Questions[0]
	if q.ID != "source.unused-flexibility" || !reflect.DeepEqual(q.Variables, []string{"create_bucket", "storage_class"}) || q.Default != OptionKeepOptional {
		t.Errorf("question: %+v", q)
	}
}

// Varies but declared nowhere: the source hardcodes the subnetwork's
// range, and one state holds another. That instance is drift.
func TestEvidenceDrift(t *testing.T) {
	m := readApp(t)
	states := fleetStates(t, fleetInstances...)
	for k, v := range readStates(t, map[string]string{"legacy": "testdata/source/drift/legacy/terraform.tfstate"}) {
		states[k] = v
	}
	ev := m.Evidence(states)
	if len(ev.Findings) != 1 {
		t.Fatalf("findings: %+v", ev.Findings)
	}
	f := ev.Findings[0]
	if f.Kind != FindingDrift || f.Instance != "legacy" || f.Resource != "google_compute_subnetwork.nodes" || f.Path != "ip_cidr_range" ||
		!strings.Contains(f.Reason, `"10.30.0.0/24"`) || !strings.Contains(f.Reason, `"10.20.0.0/24"`) {
		t.Errorf("finding: %+v", f)
	}
	// legacy is cart's twin: its inputs still come back.
	if got := ev.Inferred["legacy"].Values["name"]; got != "cart" {
		t.Errorf("legacy's name: %v", got)
	}
}

// What a module the reader does not fetch makes is evidence from the
// states alone, and the wrapper's own variables reach only it.
func TestEvidenceUnreadModule(t *testing.T) {
	m, err := ReadModule("testdata/source/wrapper/module")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Findings) != 1 || !strings.Contains(m.Findings[0].Reason, "terraform-google-modules/cloud-storage") {
		t.Errorf("reader findings: %+v", m.Findings)
	}
	ev := m.Evidence(readStates(t, map[string]string{
		"a": "testdata/source/wrapper/states/a/terraform.tfstate",
		"b": "testdata/source/wrapper/states/b/terraform.tfstate",
	}))
	kinds := map[string]int{}
	for _, f := range ev.Findings {
		kinds[f.Kind]++
	}
	if !reflect.DeepEqual(kinds, map[string]int{FindingUnreadModule: 2, FindingNotInferred: 2}) {
		t.Errorf("findings: %+v", ev.Findings)
	}
	for _, v := range ev.Variables {
		if v.Status != VarUnobserved {
			t.Errorf("%s: %s", v.Name, v.Status)
		}
	}
	if len(ev.Questions) != 1 || ev.Questions[0].ID != "source.unobserved" {
		t.Errorf("questions: %+v", ev.Questions)
	}
}

// Two instances cannot tell a derived name from a coincidence; the source
// can. The subnetwork's name is "${var.name}-nodes": derived from name.
func TestExplainSettlesDerived(t *testing.T) {
	m := readApp(t)
	ev := m.Evidence(fleetStates(t, "auth", "cart"))
	cases := []struct {
		addr    string
		leaf    string
		values  map[string]any
		path    string
		kind    string
		derived bool
	}{
		{"google_compute_subnetwork.nodes", "", map[string]any{"auth": "auth-nodes", "cart": "cart-nodes"}, "name", ExprInterpolated, true},
		{"google_service_account.nodes", "", map[string]any{"auth": "Nodes of auth", "cart": "Nodes of cart"}, "display_name", ExprInterpolated, true},
		{"google_container_cluster.main", "", map[string]any{"auth": "us-east1-a", "cart": "europe-west1-a"}, "location", ExprInterpolated, true},
		{"google_container_node_pool.apps", "", map[string]any{"auth": "n2-standard-4", "cart": "e2-standard-4"}, "node_config.machine_type", ExprVariable, false},
		{"google_compute_network.vpc", "routing_mode", map[string]any{"auth": "REGIONAL", "cart": "REGIONAL"}, "routing_mode", ExprLiteral, false},
		// The bucket module's name is its var.name, which the caller
		// builds as "${var.project_id}-${var.name}-assets".
		{`module.assets[0].google_storage_bucket.this`, "", map[string]any{"auth": "acme-prod-auth-assets", "cart": "acme-prod-cart-assets"}, "name", ExprInterpolated, true},
		{`module.assets[0].google_storage_bucket.this`, "storage_class", map[string]any{"auth": "STANDARD", "cart": "STANDARD"}, "storage_class", ExprVariable, false},
	}
	for _, c := range cases {
		f := ev.ExplainField(c.addr, c.leaf, c.values)
		if f == nil || f.Path != c.path || f.Kind != c.kind || f.Derived() != c.derived {
			t.Errorf("%s %v: %+v, want %s %s", c.addr, c.values, f, c.path, c.kind)
		}
	}
	if f := ev.Explain("google_compute_network.vpc", map[string]any{"auth": "x", "cart": "y"}); f != nil {
		t.Errorf("no argument holds x and y: %+v", f)
	}
	// A value every instance holds alike counts only for an argument
	// named like the field: false is many arguments' value.
	if f := ev.Explain("google_container_cluster.main", map[string]any{"auth": false, "cart": false}); f != nil {
		t.Errorf("false explained by %+v", f)
	}
}

// With no states, the baseline and one case per variable, each valid and
// each changing only its variable; machine_type's from its allowed list.
func TestRepresentativeInputs(t *testing.T) {
	m := readApp(t)
	cases, findings := m.RepresentativeInputs()
	if len(findings) > 0 {
		t.Errorf("findings: %v", findings)
	}
	if len(cases) != 1+len(m.Variables) || cases[0].Name != "baseline" {
		t.Fatalf("cases: %+v", cases)
	}
	base := cases[0].Inputs
	for _, c := range cases {
		if _, err := m.Evaluate(c.Inputs); err != nil {
			t.Errorf("%s: %v", c.Name, err)
		}
		if c.Name == "baseline" {
			continue
		}
		for k, v := range c.Inputs {
			if (k == c.Name) == sameValue(v, base[k]) {
				t.Errorf("case %s: %s is %v, baseline %v", c.Name, k, v, base[k])
			}
		}
	}
	if got := cases[2].Inputs["machine_type"]; cases[2].Name != "machine_type" || got != "e2-standard-8" {
		t.Errorf("machine_type case: %+v", cases[2])
	}
}

// A chart per call reads the call's own module: the bucket module's
// variables against what each instance's module.assets holds.
func TestEvidenceForCall(t *testing.T) {
	m := readApp(t)
	states := map[string]*State{}
	for name, st := range fleetStates(t, fleetInstances...) {
		for key, cs := range CallStates(st, "assets") {
			states[name+key] = cs
		}
	}
	if !reflect.DeepEqual(sortedKeys(states), []string{"auth[0]", "cart[0]", "shop[0]"}) {
		t.Fatalf("call states: %v", sortedKeys(states))
	}
	ev := m.Children["assets"].Evidence(states)
	status := map[string]string{}
	for _, v := range ev.Variables {
		status[v.Name] = v.Status
	}
	want := map[string]string{"name": VarVaries, "location": VarVaries, "readers": VarVaries, "storage_class": VarConstant}
	if !reflect.DeepEqual(status, want) || len(ev.Findings) > 0 {
		t.Errorf("statuses %v, findings %+v", status, ev.Findings)
	}
}

// A template gives back the variables in it when the match is unambiguous:
// "${var.prefix}-${var.env}-db" against "acme-prod-db" needs one of them
// known first, since "a-b-c-db" splits two ways.
func TestInferTemplate(t *testing.T) {
	dir := t.TempDir()
	src := `
variable "prefix" { type = string }
variable "env" { type = string }
variable "tier" { type = string }
resource "google_sql_database_instance" "db" {
  name = "${var.prefix}-${var.env}-db"
  settings { tier = var.tier }
}
resource "google_storage_bucket" "b" {
  name     = "${upper(var.env)}-${var.prefix}"
  location = "US"
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.tf"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := ReadModule(dir)
	if err != nil {
		t.Fatal(err)
	}
	state := func(db, bucket string) *State {
		return &State{Version: 4, Resources: []StateResource{
			{Mode: "managed", Type: "google_sql_database_instance", Name: "db", Provider: `provider["registry.terraform.io/hashicorp/google"]`,
				Instances: []StateInstance{{Attributes: map[string]any{"name": db, "settings": []any{map[string]any{"tier": "db-f1-micro"}}}}}},
			{Mode: "managed", Type: "google_storage_bucket", Name: "b", Provider: `provider["registry.terraform.io/hashicorp/google"]`,
				Instances: []StateInstance{{Attributes: map[string]any{"name": bucket, "location": "US"}}}},
		}}
	}
	// One way to split: both come back.
	got := m.Infer(state("acme-prod-db", "PROD-acme")).Values
	if !sameValue(got, map[string]any{"prefix": "acme", "env": "prod", "tier": "db-f1-micro"}) {
		t.Errorf("acme-prod-db: %v", got)
	}
	// Two ways ("a-b" + "c", or "a" + "b-c"), and upper() hides env in
	// the bucket: neither comes back, rather than a guess.
	got = m.Infer(state("a-b-c-db", "C-a-b")).Values
	if _, ok := got["prefix"]; ok {
		t.Errorf("a-b-c-db guessed %v", got)
	}
}
