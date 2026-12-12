// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const bucketModule = `
variable "project_id" { type = string }
variable "bucket_name" {
  type        = string
  description = "The bucket's name."
}
variable "location" {
  type    = string
  default = "US"
}
variable "unused" {
  type    = string
  default = "x"
}
variable "api_token" {
  type      = string
  sensitive = true
  default   = "plaintext-default"
}
resource "google_storage_bucket" "this" {
  project  = var.project_id
  name     = var.bucket_name
  location = var.location
}
output "name" {
  description = "Bucket name."
  value       = google_storage_bucket.this.name
}
output "url" { value = google_storage_bucket.this.self_link }
output "location" { value = var.location }
output "token" {
  value     = var.api_token
  sensitive = true
}
output "gs" { value = "gs://${google_storage_bucket.this.name}" }
`

func bucketUnitState(project, name, location, recordedName string) string {
	link := "https://www.googleapis.com/storage/v1/b/" + name
	s := map[string]any{"version": 4, "terraform_version": "1.9.0",
		"outputs": map[string]any{
			"name":     map[string]any{"value": recordedName, "type": "string"},
			"url":      map[string]any{"value": link, "type": "string"},
			"location": map[string]any{"value": location, "type": "string"},
			"token":    map[string]any{"value": "plaintext-output", "sensitive": true},
		},
		"resources": []any{map[string]any{"mode": "managed", "type": "google_storage_bucket", "name": "this",
			"provider": `provider["registry.terraform.io/hashicorp/google"]`,
			"instances": []any{map[string]any{"attributes": map[string]any{
				"name": name, "project": project, "location": location, "self_link": link, "id": name}}}}}}
	b, _ := json.Marshal(s)
	return string(b)
}

// unitEstate is two units that run one module, with their states.
func unitEstate(t *testing.T, recordedName string) (string, []*TGUnit, *StructureMap) {
	t.Helper()
	root := t.TempDir()
	writeTG(t, root, "modules/bucket/main.tf", bucketModule)
	for _, u := range []struct{ env, project, name, location string }{{"dev", "demo-dev", "demo-dev-logs", "US"}, {"prod", "demo-prod", "demo-prod-logs", "EU"}} {
		writeTG(t, root, "estate/"+u.env+"/logs/terragrunt.hcl", fmt.Sprintf("terraform { source = \"../../../modules//bucket\" }\ninputs = { project_id = %q, bucket_name = %q, location = %q }\n", u.project, u.name, u.location))
		rec := u.name
		if recordedName != "" {
			rec = recordedName
		}
		writeTG(t, root, "states/"+u.env+"/logs/terraform.tfstate", bucketUnitState(u.project, u.name, u.location, rec))
	}
	units, err := ReadEstate(filepath.Join(root, "estate"), TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("e", units, filepath.Join(root, "estate"))
	if err != nil {
		t.Fatal(err)
	}
	return root, units, m
}

func composeUnitEstate(t *testing.T, recordedName string) (*UnitCharts, string) {
	t.Helper()
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	root, units, m := unitEstate(t, recordedName)
	out := filepath.Join(root, "charts")
	r, err := ComposeUnits(m, units, k, UnitChartOptions{Out: out, StateDir: filepath.Join(root, "states")})
	if err != nil {
		t.Fatal(err)
	}
	return r, out
}

// Two units of one module make one Package chart, proved against both
// states, with values named for the module's variables, the module's
// outputs checked against the recorded ones, and no secret anywhere
// (BND-469 slice 3).
func TestComposeUnitsOnePackageProvesEveryUnit(t *testing.T) {
	r, out := composeUnitEstate(t, "")
	if len(r.Charts) != 1 || len(r.Blocked) != 0 {
		t.Fatalf("%d charts, blocked %v", len(r.Charts), r.Blocked)
	}
	c := r.Charts[0]
	if len(c.Spec.Fleet.Instances) != 2 || !c.Verify.OK() {
		t.Fatalf("instances %d, verified %v: %s", len(c.Spec.Fleet.Instances), c.Verify.OK(), c.Spec.Chart.Name)
	}
	// Every declared variable is a value or says why not.
	for _, v := range c.Spec.ModuleSource.Variables {
		if (v.Value == "") == (v.NotExposed == "") {
			t.Errorf("variable %s: value %q, not exposed %q", v.Name, v.Value, v.NotExposed)
		}
		if v.Name == "api_token" && (v.Value != "" || v.Default != nil || v.Status != VarSensitive) {
			t.Errorf("a sensitive variable is read: %+v", v)
		}
	}
	got := map[string]SpecOutput{}
	for _, o := range c.Spec.Outputs {
		got[o.Name] = o
	}
	if got["name"].Check != OutputEqual || got["location"].Check != OutputEqual {
		t.Errorf("outputs name %+v location %+v", got["name"], got["location"])
	}
	if o := got["url"]; o.Check != OutputCaptured || !strings.Contains(o.Value, ".status.selfLink") {
		t.Errorf("output url %+v", o)
	}
	if _, ok := got["token"]; ok {
		t.Error("a sensitive output is declared")
	}
	if _, ok := got["gs"]; ok {
		t.Error("an output the chart cannot state is declared")
	}
	pkg, err := os.ReadFile(filepath.Join(out, c.Spec.Chart.Name, "package.yaml"))
	if err != nil || !strings.Contains(string(pkg), "location:") {
		t.Errorf("package.yaml outputs: %v\n%s", err, pkg)
	}
	err = filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if strings.Contains(string(b), "plaintext-") {
			t.Errorf("%s holds a secret", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An output that does not give what a state recorded is not declared.
func TestComposeUnitsDropsAWrongOutput(t *testing.T) {
	r, _ := composeUnitEstate(t, "another-name")
	c := r.Charts[0]
	for _, o := range c.Spec.Outputs {
		if o.Name == "name" {
			t.Errorf("declared %+v though the states recorded another value", o)
		}
	}
	found := false
	for _, f := range c.Spec.Findings {
		found = found || f.Resource == "output.name" && strings.Contains(f.Reason, "recorded a different value")
	}
	if !found {
		t.Errorf("no finding: %v", c.Spec.Findings)
	}
}

// A secret is a reference through a checked adapter; one with no adapter,
// or whose kind takes no Secret reference, blocks the chart.
func TestDeclareSecrets(t *testing.T) {
	obj := func(k string) *Object {
		return &Object{Source: "google_sql_user.u", Kind: k, Obj: map[string]any{"metadata": map[string]any{"name": "app"}}}
	}
	str := &Schema{Type: "string"}
	ref := &Schema{Type: "object", Properties: map[string]*Schema{"name": str, "key": str}}
	crd := &CRD{Kind: "SQLUser", Spec: &Schema{Type: "object", Properties: map[string]*Schema{
		"password": {Type: "object", Properties: map[string]*Schema{"valueFrom": {Type: "object", Properties: map[string]*Schema{"secretKeyRef": ref}}}},
		"host":     str}}}
	k := &KCC{CRDs: map[string]*CRD{"SQLUser": crd}}
	state := func(attr string) *State {
		st, err := ParseState([]byte(`{"version":4,"resources":[{"mode":"managed","type":"google_sql_user","name":"u","instances":[{"attributes":{"name":"app","` + attr + `":"hunter2"},"sensitive_attributes":[[{"type":"get_attr","value":"` + attr + `"}]]}]}]}`))
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	member := func(attr string) []*fleetMember {
		return []*fleetMember{{inst: &FleetInstance{State: state(attr)}, objs: []*Object{obj("SQLUser")}}}
	}
	spec := &ChartSpec{Resources: []SpecRes{{ID: "app", Kind: "SQLUser", Object: map[string]any{
		"apiVersion": "sql.cnrm.cloud.google.com/v1beta1", "kind": "SQLUser", "metadata": map[string]any{"name": "app"}, "spec": map[string]any{}}}}}
	if b := declareSecrets(spec, k, member("password")); len(b) != 0 {
		t.Fatal(b)
	}
	if len(spec.Values) != 1 || !spec.Values[0].Secret || spec.Values[0].Name != "appPassword" {
		t.Fatalf("values %+v", spec.Values)
	}
	tpl, err := defaultCtx.template(spec.Resources[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"{{- with .Values.appPassword }}", "secretKeyRef:", ".secretRef.name"} {
		if !strings.Contains(string(tpl), want) {
			t.Errorf("template holds no %q:\n%s", want, tpl)
		}
	}
	// Helm renders it: nothing without a reference, the reference with one.
	dir := t.TempDir()
	writeTG(t, dir, "Chart.yaml", "apiVersion: v2\nname: s\nversion: 0.1.0\n")
	writeTG(t, dir, "templates/app.yaml", string(tpl))
	for _, c := range []struct {
		value map[string]any
		want  any
	}{{map[string]any{}, nil}, {map[string]any{"secretRef": map[string]any{"name": "app-secret", "key": "password"}}, "app-secret"}} {
		docs, err := renderChart(dir, "r", "default", map[string]any{"appPassword": c.value, "names": map[string]any{}})
		if err != nil || len(docs) != 1 {
			t.Fatalf("render: %v %v\n%s", err, docs, tpl)
		}
		if got := dig(docs[0], "spec", "password", "valueFrom", "secretKeyRef", "name"); got != c.want {
			t.Errorf("rendered reference %v, want %v: %v", got, c.want, docs[0])
		}
	}
	if strings.Contains(string(tpl), "hunter2") {
		t.Error("the template holds the secret")
	}
	if b := declareSecrets(&ChartSpec{}, k, member("host")); len(b) != 1 || !strings.Contains(b[0], "no checked secret adapter") {
		t.Errorf("an unsupported secret field: %v", b)
	}
	crd.Spec.Properties["password"] = str
	if b := declareSecrets(&ChartSpec{}, k, member("password")); len(b) != 1 || !strings.Contains(b[0], "secretKeyRef") {
		t.Errorf("a field that takes no reference: %v", b)
	}
}

// The chart's own file holds each output's check; a blocked chart is in the
// report; a merge of two modules blocks rather than composing one as the
// other; a state for no unit is refused.
func TestComposeUnitsReportsWhatItCannotDo(t *testing.T) {
	r, out := composeUnitEstate(t, "")
	b, err := os.ReadFile(filepath.Join(out, r.Charts[0].Spec.Chart.Name, "chartspec.yaml"))
	if err != nil || !strings.Contains(string(b), "check: equal") {
		t.Errorf("chartspec.yaml holds no output check: %v", err)
	}
	if got := FleetReport(&FleetResult{Blocked: []string{"c: no adapter"}}); !strings.Contains(got, "c: no adapter") {
		t.Errorf("the report leaves out what is blocked:\n%s", got)
	}
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	root, units, m := unitEstate(t, "")
	m.Stacks[0].Components[0].Merged = []MapMerged{{Name: "x", Package: "other", Units: []string{"dev/logs"}}}
	u, err := ComposeUnits(m, units, k, UnitChartOptions{Out: filepath.Join(root, "charts"), StateDir: filepath.Join(root, "states")})
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Blocked) != 1 || !strings.Contains(u.Blocked[0], "other modules") {
		t.Errorf("blocked %v", u.Blocked)
	}
	if _, err := ComposeUnits(m, units, k, UnitChartOptions{Out: filepath.Join(root, "c2"), States: map[string]string{"dev/lgos": "x"}}); err == nil {
		t.Error("a state for no unit was accepted")
	}
}

// A chart an earlier run left, which this run did not write, is named.
func TestComposeUnitsNamesStaleCharts(t *testing.T) {
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	root, units, m := unitEstate(t, "")
	out := filepath.Join(root, "charts")
	writeTG(t, out, "gone/chartspec.yaml", "chart: {name: gone}\n")
	r, err := ComposeUnits(m, units, k, UnitChartOptions{Out: out, StateDir: filepath.Join(root, "states")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(r.Notes, "\n"), filepath.Join(out, "gone")) {
		t.Errorf("notes %v", r.Notes)
	}
	if got := r.Charts[0].Spec.Fleet.Instances[0].Unit; got != "dev/logs" {
		t.Errorf("instance unit %q", got)
	}
}
