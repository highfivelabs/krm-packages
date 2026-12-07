// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
)

const appModule = "testdata/source/app"

var fleetInstances = []string{"auth", "cart", "shop"}

func readApp(t *testing.T) *Module {
	t.Helper()
	m, err := ReadModule(appModule)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// tfvars reads a fixture instance's terraform.tfvars as inputs.
func tfvars(t *testing.T, path string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, d := hclsyntax.ParseConfig(b, path, hcl.InitialPos)
	if d.HasErrors() {
		t.Fatal(d)
	}
	out := map[string]any{}
	for name, a := range f.Body.(*hclsyntax.Body).Attributes {
		v, d := a.Expr.Value(nil)
		if d.HasErrors() {
			t.Fatal(d)
		}
		out[name] = ctyToAny(v)
	}
	return out
}

// The reader recovers the module's interface and what each argument is
// built from.
func TestReadModule(t *testing.T) {
	m := readApp(t)
	var names []string
	for _, v := range m.Variables {
		names = append(names, v.Name)
	}
	want := []string{"create_bucket", "machine_type", "name", "node_count", "project_id", "readers", "region", "storage_class"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("variables: %v, want %v", names, want)
	}
	mt := m.Variable("machine_type")
	if mt.JSONType() != "string" || mt.DefaultJSON() != "e2-standard-4" || mt.Description != "The node pool's machine type." {
		t.Errorf("machine_type: %+v", mt)
	}
	if got := mt.Validations[0].Allowed; !reflect.DeepEqual(got, []any{"e2-standard-4", "e2-standard-8", "n2-standard-4"}) {
		t.Errorf("machine_type allowed: %v", got)
	}
	if !m.Variable("project_id").Required() || m.Variable("region").Required() {
		t.Error("project_id is required and region is not")
	}
	if r := m.Variable("readers"); r.JSONType() != "array" || r.TypeExpr != "list(string)" {
		t.Errorf("readers: %s %s", r.JSONType(), r.TypeExpr)
	}
	kinds := map[string]string{
		"google_compute_network.vpc.name":                                  ExprVariable + " name",
		"google_compute_network.vpc.routing_mode":                          ExprLiteral + " ",
		"google_compute_subnetwork.nodes.name":                             ExprInterpolated + " name",
		"google_compute_subnetwork.nodes.network":                          ExprReference + " ",
		"google_compute_subnetwork.nodes.secondary_ip_range.ip_cidr_range": ExprLiteral + " ",
		"google_container_cluster.main.location":                           ExprInterpolated + " region", // through local.zone
		"google_container_node_pool.apps.node_config.machine_type":         ExprVariable + " machine_type",
		"google_container_node_pool.apps.node_count":                       ExprVariable + " node_count",
	}
	for path, want := range kinds {
		parts := strings.SplitN(path, ".", 3)
		r := m.Resource(parts[0] + "." + parts[1])
		e := r.Attrs[parts[2]]
		if e == nil {
			t.Errorf("%s: not read", path)
			continue
		}
		if got := e.Kind + " " + strings.Join(e.Vars, ","); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
	if got := m.Call("assets"); got == nil || !got.Local || got.Count.Kind != ExprConditional || !reflect.DeepEqual(got.Count.Vars, []string{"create_bucket"}) {
		t.Errorf("module.assets: %+v", got)
	}
	if got := m.Conditionals(); !reflect.DeepEqual(got, map[string][]string{"module.assets": {"create_bucket"}}) {
		t.Errorf("conditionals: %v", got)
	}
	child := m.Children["assets"]
	if child == nil || child.Resource("google_storage_bucket_iam_member.readers").ForEach.Vars[0] != "readers" {
		t.Fatalf("child module: %+v", child)
	}
	if e := child.Resource("google_storage_bucket_iam_member.readers").Attrs["member"]; e.Kind != ExprLiteral || !e.Each {
		t.Errorf("member: each.value, got %+v", e)
	}
	if len(m.Outputs) != 3 || m.Outputs[0].Name != "bucket_url" || m.Outputs[0].Value.Kind != ExprReference {
		t.Errorf("outputs: %+v", m.Outputs[0])
	}
}

// Evaluating the source in process gives the objects Terraform's own plan
// gives (offramp synth, the fixture states), for every instance.
func TestEvaluateMatchesTerraform(t *testing.T) {
	m := readApp(t)
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	for _, inst := range fleetInstances {
		t.Run(inst, func(t *testing.T) {
			dir := filepath.Join("testdata/source/fleet", inst)
			ev, err := m.Evaluate(tfvars(t, filepath.Join(dir, "terraform.tfvars")))
			if err != nil {
				t.Fatal(err)
			}
			if len(ev.Findings) > 0 {
				t.Errorf("findings: %v", ev.Findings)
			}
			tf, err := ReadState(filepath.Join(dir, "terraform.tfstate"))
			if err != nil {
				t.Fatal(err)
			}
			got := ConvertState(ev.State, k, Options{DeletionPolicy: "abandon"})
			want := ConvertState(tf, k, Options{DeletionPolicy: "abandon"})
			if len(got.Objects) != len(want.Objects) {
				t.Fatalf("%d objects, Terraform's plan gives %d:\n%v\n%v", len(got.Objects), len(want.Objects), sources(got), sources(want))
			}
			var a, b []map[string]any
			for _, o := range got.Objects {
				a = append(a, o.Obj)
			}
			for _, o := range want.Objects {
				b = append(b, o.Obj)
			}
			// What only the provider's schema knows: its defaults for
			// arguments the module leaves out. Nothing else may differ.
			providerDefaults := map[string]bool{
				"spec.networkFirewallPolicyEnforcementOrder": true,
				"spec.enableShieldedNodes":                   true,
				"spec.ipAllocationPolicy.stackType":          true,
			}
			for _, d := range Compare(a, b) {
				if d.A == nil && providerDefaults[d.Path] {
					continue
				}
				t.Error(d)
			}
		})
	}
}

func sources(r *Result) []string {
	var out []string
	for _, o := range r.Objects {
		out = append(out, o.Source)
	}
	sort.Strings(out)
	return out
}

// A validation refuses inputs as Terraform would.
func TestEvaluateValidates(t *testing.T) {
	m := readApp(t)
	for in, want := range map[string]string{
		`{"project_id":"p","name":"shop","machine_type":"m1"}`: "machine_type is one of",
		`{"project_id":"p","name":"X"}`:                        "name is 3 to 12",
		`{"name":"shop"}`:                                      "variable project_id is required",
		`{"project_id":"p","name":"shop","node_count":"many"}`: "variable node_count: not a number",
	} {
		var inputs map[string]any
		if err := jsonUnmarshalString(in, &inputs); err != nil {
			t.Fatal(err)
		}
		_, err := m.Evaluate(inputs)
		if _, ok := err.(ErrInvalidInputs); !ok || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", in, err, want)
		}
	}
	_ = cty.NilVal
}

func jsonUnmarshalString(s string, v any) error { return json.Unmarshal([]byte(s), v) }
