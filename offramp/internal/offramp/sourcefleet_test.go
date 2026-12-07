// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// The module-source fixture (testdata/source, README.md): app/ is the
// module; fleet/{auth,cart,shop} are Terraform's own plans of it, one per
// instance's terraform.tfvars. By construction:
//   - name, region, machine_type, node_count, readers and
//     network_description vary; project_id, storage_class and
//     create_bucket are the same everywhere;
//   - every name is built from var.name by interpolation;
//   - auth's and cart's network_description happen to equal their names:
//     with only those two, a coincidence the states alone cannot tell
//     from a pattern.
//   - drift/legacy is cart with a subnetwork range the source hardcodes
//     differently.

func sourceFleet(t *testing.T, mod string, paths ...string) *FleetResult {
	t.Helper()
	needHelm(t)
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	insts, err := FleetFromStates(paths)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := LoadProviderSchema([]string{"testdata/source/google-provider-schema.json"})
	if err != nil {
		t.Fatal(err)
	}
	opt := FleetOptions{Out: t.TempDir(), Schema: ps}
	if mod != "" {
		if opt.Source, err = ReadModule(mod); err != nil {
			t.Fatal(err)
		}
	}
	r, err := ComposeFleet(insts, k, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fleetPaths(names ...string) []string {
	var out []string
	for _, n := range names {
		out = append(out, filepath.Join("testdata/source/fleet", n, "terraform.tfstate"))
	}
	return out
}

func specValue(spec *ChartSpec, name string) *SpecValue {
	for i := range spec.Values {
		if spec.Values[i].Name == name {
			return &spec.Values[i]
		}
	}
	return nil
}

func fleetField(spec *ChartSpec, resource, path string) *SpecField {
	for i, f := range spec.Fleet.Fields {
		if f.Resource == resource && f.Path == path {
			return &spec.Fleet.Fields[i]
		}
	}
	return nil
}

func questionKinds(spec *ChartSpec) []string {
	var out []string
	for _, q := range spec.Questions {
		out = append(out, q.Kind)
	}
	return out
}

func mustVerify(t *testing.T, r *FleetResult) {
	t.Helper()
	for _, c := range r.Charts {
		if !c.Verify.OK() {
			t.Errorf("%s not proven:\n%s", c.Spec.Chart.Name, FleetVerifyReport(c.Verify))
		}
	}
}

func validateSpecs(t *testing.T, r *FleetResult) {
	t.Helper()
	sch, err := jsonschema.NewCompiler().Compile("../../schema/chartspec.v1alpha1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range r.Charts {
		b, err := json.Marshal(c.Spec)
		if err != nil {
			t.Fatal(err)
		}
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			t.Fatal(err)
		}
		if err := sch.Validate(doc); err != nil {
			t.Errorf("%s: %v", c.Spec.Chart.Name, err)
		}
	}
}

// Declared and varies: a value named for the variable, with its declared
// type, default, description and allowed values. Declared but the same
// everywhere: an optional value and a question. Varies but declared
// nowhere: a finding. Every instance still renders with zero diff.
func TestComposeFleetWithSource(t *testing.T) {
	r := sourceFleet(t, appModule, fleetPaths(fleetInstances...)...)
	mustVerify(t, r)
	validateSpecs(t, r)
	app := fleetChart(t, r, "app").Spec
	assets := fleetChart(t, r, "assets").Spec

	mt := specValue(app, "machineType")
	if mt == nil || mt.Evidence != "varies" || mt.Default != "e2-standard-4" || !strings.HasPrefix(mt.Description, "The node pool's machine type.") ||
		!reflect.DeepEqual(mt.Enum, []any{"e2-standard-4", "e2-standard-8", "n2-standard-4"}) {
		t.Errorf("machineType: %+v", mt)
	}
	if nc := specValue(app, "nodeCount"); nc == nil || nc.Type != "number" || jsonText(nc.Default) != "1" || !strings.Contains(nc.Description, "`node_count`") {
		t.Errorf("nodeCount: %+v", nc)
	}
	if nd := specValue(app, "networkDescription"); nd == nil || nd.Default != "Managed by Terraform." || nd.Evidence != "varies" {
		t.Errorf("networkDescription: %+v", nd)
	}
	// name is the codename: every name is built from it.
	if cn := specValue(app, "codeName"); !strings.Contains(cn.Description, "Terraform variable `name`") {
		t.Errorf("codeName: %s", cn.Description)
	}
	if specValue(app, "nodeConfigMachineType") != nil || specValue(app, "name") != nil {
		t.Error("a declared variable became a value of its own as well")
	}
	f := fleetField(app, "containernodepool-apps", "spec.nodeConfig.machineType")
	if f == nil || f.Value != "machineType" || f.SourceExpr != "node_config.machine_type = var.machine_type" {
		t.Errorf("machine type field: %+v", f)
	}
	if f := fleetField(app, "computesubnetwork-nodes", "metadata.name"); f == nil || f.Bucket != BucketDerived || f.SourceExpr != `name = "${var.name}-nodes"` {
		t.Errorf("subnetwork name: %+v", f)
	}
	if !hasFinding(app, "spec.nodeLocations varies across the fleet, but no declared variable sets it: the source does not set it") {
		t.Errorf("findings: %+v", app.Findings)
	}
	if got := questionKinds(app); len(got) != 0 {
		t.Errorf("app questions: %v", got)
	}

	// The bucket module's own variables, in the chart of its call.
	sc := specValue(assets, "storageClass")
	if sc == nil || sc.Evidence != "constant" || sc.Default != "STANDARD" {
		t.Errorf("storageClass: %+v", sc)
	}
	if rd := specValue(assets, "readers"); rd == nil || rd.Evidence != "for_each" || !strings.Contains(rd.Description, "`readers`") {
		t.Errorf("readers: %+v", rd)
	}
	if !reflect.DeepEqual(questionKinds(assets), []string{"unused-flexibility"}) || assets.Questions[0].Fields[0].Path != "var.storage_class" {
		t.Errorf("assets questions: %+v", assets.Questions)
	}
	if assets.ModuleSource == nil || assets.ModuleSource.Module != "assets" || app.ModuleSource.Module != "" {
		t.Errorf("module source: %+v %+v", app.ModuleSource, assets.ModuleSource)
	}
	// One chart for the call: the source groups the instances, though
	// cart grants no readers (its resources differ).
	if len(r.Charts) != 2 || len(assets.Fleet.Instances) != 3 || assets.Fleet.Grouping != "source" {
		t.Errorf("%d charts; assets from %d instances by %s", len(r.Charts), len(assets.Fleet.Instances), assets.Fleet.Grouping)
	}
}

func hasFinding(spec *ChartSpec, prefix string) bool {
	for _, f := range spec.Findings {
		if strings.HasPrefix(f.Reason, prefix) || strings.Contains(f.Reason, prefix) {
			return true
		}
	}
	return false
}

// Two instances cannot tell a pattern from a coincidence. The states alone
// ask about both; the source settles both: a name built by interpolation
// is derived, and a description set from its own variable is a value,
// though in auth and cart it equals the codename.
func TestComposeFleetSourceSettlesDerived(t *testing.T) {
	alone := fleetChart(t, sourceFleet(t, "", fleetPaths("auth", "cart")...), "root").Spec
	if !reflect.DeepEqual(questionKinds(alone), []string{"constants", "derived", "provider-fills"}) {
		t.Errorf("states alone ask %v", questionKinds(alone))
	}
	if f := fleetField(alone, "computenetwork-vpc", "spec.description"); f == nil || f.Bucket != BucketDerived || f.Template != "${values.codeName}" {
		t.Fatalf("states alone: the description follows the codename by coincidence: %+v", f)
	}

	r := sourceFleet(t, appModule, fleetPaths("auth", "cart")...)
	mustVerify(t, r)
	app := fleetChart(t, r, "app").Spec
	if got := questionKinds(app); len(got) != 0 {
		t.Errorf("with the source, questions %v", got)
	}
	if f := fleetField(app, "computenetwork-vpc", "spec.description"); f == nil || f.Bucket != BucketVaries || f.Value != "networkDescription" {
		t.Errorf("description: %+v", f)
	}
	for _, p := range []struct{ res, path, tmpl string }{
		{"computesubnetwork-nodes", "metadata.name", "${values.subnetwork}"},
		{"iamserviceaccount-nodes", "spec.displayName", "Nodes of ${values.codeName}"},
		{"containercluster-main", "spec.location", "${values.region}-a"},
	} {
		f := fleetField(app, p.res, p.path)
		if f == nil || f.Bucket != BucketDerived || f.Template != p.tmpl || f.SourceExpr == "" {
			t.Errorf("%s %s: %+v", p.res, p.path, f)
		}
	}
}

// Drift: legacy holds a subnetwork range the source hardcodes otherwise.
// It stays a value, so legacy still renders with zero diff, and a finding
// names the instance, the field and both values.
func TestComposeFleetSourceDrift(t *testing.T) {
	paths := append(fleetPaths(fleetInstances...), "testdata/source/drift/legacy/terraform.tfstate")
	r := sourceFleet(t, appModule, paths...)
	mustVerify(t, r)
	app := fleetChart(t, r, "app").Spec
	if !hasFinding(app, `legacy (drift) google_compute_subnetwork.nodes: ip_cidr_range holds "10.30.0.0/24", but the source (ip_cidr_range = "10.20.0.0/24") gives "10.20.0.0/24"`) {
		t.Errorf("findings: %+v", app.Findings)
	}
	if f := fleetField(app, "computesubnetwork-nodes", "spec.ipCidrRange"); f == nil || f.Bucket != BucketVaries {
		t.Errorf("range: %+v", f)
	}
}

// A module call the reader does not fetch: its chart is composed from the
// states alone, and says so.
func TestComposeFleetSourceUnreadModule(t *testing.T) {
	r := sourceFleet(t, "testdata/source/wrapper/module", "testdata/source/wrapper/states/a/terraform.tfstate", "testdata/source/wrapper/states/b/terraform.tfstate")
	mustVerify(t, r)
	b := fleetChart(t, r, "bucket").Spec
	if b.ModuleSource != nil || !hasFinding(b, "module.bucket calls terraform-google-modules/cloud-storage/google//modules/simple_bucket, which is not read") {
		t.Errorf("bucket chart: %+v %+v", b.ModuleSource, b.Findings)
	}
}

// The source alone: a chart from the declared variables, verified by
// rendering every representative input case exactly.
func TestComposeFromSource(t *testing.T) {
	needHelm(t)
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	m := readApp(t)
	ps, err := LoadProviderSchema([]string{"testdata/source/google-provider-schema.json"})
	if err != nil {
		t.Fatal(err)
	}
	r, err := ComposeFromSource(m, k, FleetOptions{Out: t.TempDir(), Schema: ps})
	if err != nil {
		t.Fatal(err)
	}
	mustVerify(t, r)
	validateSpecs(t, r)
	app := fleetChart(t, r, "app").Spec
	cases := app.ModuleSource.Cases
	if len(cases) != 1+len(m.Variables) || len(app.Fleet.Instances) != len(cases) {
		t.Fatalf("%d cases, %d instances", len(cases), len(app.Fleet.Instances))
	}
	for _, name := range []string{"machineType", "nodeCount", "networkDescription"} {
		if v := specValue(app, name); v == nil || v.Evidence != "varies" {
			t.Errorf("%s: %+v", name, v)
		}
	}
	for _, in := range app.Fleet.Instances {
		if in.Name == "case-machine-type" && in.Values["machineType"] != "e2-standard-8" {
			t.Errorf("case-machine-type renders with %v", in.Values["machineType"])
		}
	}
	// The bucket is made in every case but create_bucket's.
	assets := fleetChart(t, r, "assets").Spec
	if len(assets.Fleet.Instances) != len(cases)-1 {
		t.Errorf("assets from %d cases", len(assets.Fleet.Instances))
	}
	if specValue(assets, "storageClass").Evidence != "varies" {
		t.Errorf("storageClass: %+v", specValue(assets, "storageClass"))
	}
}
