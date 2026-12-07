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

	"github.com/santhosh-tekuri/jsonschema/v6"
	"sigs.k8s.io/yaml"
)

// The fleet fixture (testdata/fleet, README.md): five states of one root
// module, app-stack. alpha and charlie were written by Terraform, bravo and
// delta by OpenTofu; alpha and bravo are raw states, charlie and delta
// show -json. All four run the module at v1.4.0; echo runs v1.3.0, from
// before the ingress rules.
//
// What varies between the four, by construction (gen.py):
//   - project, region, codename and environment (the placement block);
//   - the subnet's CIDR and the network's IPv6 range (values; the provider
//     fills both when unset);
//   - the bucket's versioning (a value);
//   - ingress rules (for_each over https, ssh), egress routes (count 1 to
//     3) and a CI service account (count 0 or 1);
//   - names, descriptions and the bucket's name, built from the codename,
//     the region, its short name (use4), the project and the environment.
//
// The provider computes ids, self links, fingerprints, timestamps.

func fleetFixture(t *testing.T, opt FleetOptions) *FleetResult {
	t.Helper()
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	insts, err := ReadFleetManifest("testdata/fleet/fleet.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if opt.Out == "" {
		opt.Out = t.TempDir()
	}
	r, err := ComposeFleet(insts, k, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func fleetSchema(t *testing.T) *ProviderSchema {
	t.Helper()
	ps, err := LoadProviderSchema([]string{"testdata/fleet/google-provider-schema.json"})
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func fleetChart(t *testing.T, r *FleetResult, name string) *FleetComposed {
	t.Helper()
	for _, c := range r.Charts {
		if c.Spec.Chart.Name == name {
			return c
		}
	}
	var names []string
	for _, c := range r.Charts {
		names = append(names, c.Spec.Chart.Name)
	}
	t.Fatalf("no chart %s (have %v)", name, names)
	return nil
}

// fieldsIn lists a chart's resource fields in one bucket, as
// "resource path" (with " = template" for derived ones).
func fieldsIn(spec *ChartSpec, bucket string) []string {
	var out []string
	for _, f := range spec.Fleet.Fields {
		if f.Bucket != bucket || f.Resource == "" {
			continue
		}
		s := f.Resource + " " + f.Path
		if f.Template != "" {
			s += " = " + f.Template
		}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func sameList(t *testing.T, what string, got, want []string) {
	t.Helper()
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

// The derived interface matches the fixture exactly: every value, every
// field's bucket, every resource whose count differs. Every instance of
// both flavors renders from its values with zero diff.
func TestFleetInterface(t *testing.T) {
	needHelm(t)
	r := fleetFixture(t, FleetOptions{Schema: fleetSchema(t)})
	if len(r.Charts) != 2 {
		t.Fatalf("want 2 charts (one per ref), got %d", len(r.Charts))
	}
	for _, c := range r.Charts {
		if !c.Verify.OK() {
			t.Errorf("%s not proven:\n%s", c.Spec.Chart.Name, FleetVerifyReport(c.Verify))
		}
	}
	c := fleetChart(t, r, "app-stack-v1-4-0")
	spec := c.Spec
	var insts []string
	for _, in := range c.Verify.Instances {
		insts = append(insts, in.Name)
	}
	sameList(t, "verified instances", insts, []string{"alpha", "bravo", "charlie", "delta"})

	// Values: the placement block always; what varies; a known knob that
	// does not (suggested); the list values and the toggle.
	evidence := map[string]string{}
	for _, v := range spec.Values {
		evidence[v.Name] = v.Tier + "/" + v.Evidence
	}
	want := map[string]string{
		"projectId": "placement/house-rule", "region": "placement/house-rule", "network": "placement/house-rule",
		"subnetwork": "placement/house-rule", "codeName": "placement/house-rule", "environment": "placement/house-rule",
		"labels": "placement/house-rule", "deletionPolicy": "adoption/", "names": "override/",
		"ipCidrRange": "knob/varies", "internalIpv6Range": "knob/varies", "versioningEnabled": "knob/varies",
		"storageClass": "knob/constant",
		"ingress":      "knob/for_each", "egress": "knob/count", "enableCi": "knob/toggle",
	}
	if !reflect.DeepEqual(evidence, want) {
		t.Errorf("values:\n got  %v\n want %v", evidence, want)
	}

	sameList(t, "varies", fieldsIn(spec, BucketVaries), []string{
		"computenetwork-vpc spec.internalIpv6Range",
		"computesubnetwork-main spec.ipCidrRange",
		"storagebucket-assets spec.versioning.enabled",
		"computefirewall-ingress spec.allow",
		"computefirewall-ingress spec.sourceRanges",
		"computeroute-egress spec.destRange",
	})
	sameList(t, "derived", fieldsIn(spec, BucketDerived), []string{
		"computefirewall-ingress metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"computefirewall-ingress metadata.name = ${values.codeName}-allow-${each.key}",
		"computefirewall-ingress spec.resourceID = ${values.codeName}-allow-${each.key}",
		"computenetwork-vpc metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"computenetwork-vpc metadata.name = ${values.network}",
		"computenetwork-vpc spec.resourceID = ${values.network}",
		"computeroute-egress metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"computeroute-egress metadata.name = ${values.codeName}-egress-${each.key}",
		"computeroute-egress spec.nextHopGateway = https://www.googleapis.com/compute/v1/projects/${values.projectId}/global/gateways/default-internet-gateway",
		"computeroute-egress spec.resourceID = ${values.codeName}-egress-${each.key}",
		"computesubnetwork-main metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"computesubnetwork-main metadata.name = ${values.subnetwork}",
		"computesubnetwork-main spec.description = ${values.codeName} subnet in ${values.region}",
		"computesubnetwork-main spec.region = ${values.region}",
		"computesubnetwork-main spec.resourceID = ${values.subnetwork}",
		"iamserviceaccount-ci metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"iamserviceaccount-ci metadata.name = ${values.codeName}-ci",
		"iamserviceaccount-ci spec.displayName = CI for ${values.codeName} in ${values.environment}",
		"iamserviceaccount-ci spec.resourceID = ${values.codeName}-ci",
		"storagebucket-assets metadata.annotations.cnrm.cloud.google.com/project-id = ${values.projectId}",
		"storagebucket-assets metadata.labels.env = ${values.environment}",
		"storagebucket-assets metadata.name = ${values.projectId}-${values.codeName}-${locals.regionShort}-assets",
		"storagebucket-assets spec.resourceID = ${values.projectId}-${values.codeName}-${locals.regionShort}-assets",
	})
	sameList(t, "references", fieldsIn(spec, BucketReference), []string{
		"computefirewall-ingress spec.networkRef",
		"computeroute-egress spec.networkRef",
		"computesubnetwork-main spec.networkRef",
	})
	sameList(t, "computed", fieldsIn(spec, BucketComputed), []string{
		"computefirewall-ingress terraform.creation_timestamp", "computefirewall-ingress terraform.firewall_id", "computefirewall-ingress terraform.self_link",
		"computenetwork-vpc terraform.network_id", "computenetwork-vpc terraform.numeric_id", "computenetwork-vpc terraform.self_link",
		"computeroute-egress terraform.self_link",
		"computesubnetwork-main terraform.creation_timestamp", "computesubnetwork-main terraform.fingerprint", "computesubnetwork-main terraform.gateway_address",
		"computesubnetwork-main terraform.self_link", "computesubnetwork-main terraform.subnetwork_id",
		"iamserviceaccount-ci terraform.email", "iamserviceaccount-ci terraform.member", "iamserviceaccount-ci terraform.name", "iamserviceaccount-ci terraform.unique_id",
		"storagebucket-assets terraform.effective_labels", "storagebucket-assets terraform.project_number", "storagebucket-assets terraform.self_link",
		"storagebucket-assets terraform.terraform_labels", "storagebucket-assets terraform.time_created", "storagebucket-assets terraform.updated", "storagebucket-assets terraform.url",
	})
	// Fields the provider fills are flagged, and asked about.
	var fills []string
	for _, f := range spec.Fleet.Fields {
		if f.ProviderFills {
			fills = append(fills, f.Resource+" "+f.Path)
		}
	}
	sameList(t, "provider fills", fills, []string{"computenetwork-vpc spec.internalIpv6Range", "computesubnetwork-main spec.ipCidrRange"})

	shapes := map[string]string{}
	for _, s := range spec.Fleet.Shapes {
		b, _ := json.Marshal(s.Counts)
		shapes[s.Address] = s.Shape + " " + s.Value + " " + string(b)
	}
	if want := map[string]string{
		"google_compute_firewall.ingress": `map ingress {"alpha":2,"bravo":1,"charlie":2,"delta":1}`,
		"google_compute_route.egress":     `list egress {"alpha":2,"bravo":1,"charlie":3,"delta":2}`,
		"google_service_account.ci":       `toggle enableCi {"alpha":1,"bravo":0,"charlie":1,"delta":0}`,
	}; !reflect.DeepEqual(shapes, want) {
		t.Errorf("shapes:\n got  %v\n want %v", shapes, want)
	}
	// The subnetwork value is <codename>-<region short name> in every
	// instance; it stays a value (house rules).
	for _, f := range spec.Fleet.Fields {
		if f.Path == "values.subnetwork" && f.Template != "${values.codeName}-${locals.regionShort}" {
			t.Errorf("subnetwork's derivation: %q", f.Template)
		}
	}
	// Four instances are enough: the only question is the provider's.
	var kinds []string
	for _, q := range spec.Questions {
		kinds = append(kinds, q.Kind)
	}
	sameList(t, "questions", kinds, []string{"provider-fills"})

	// The older ref: its own chart, a drift finding, and with one instance
	// a question about everything it holds fixed.
	old := fleetChart(t, r, "app-stack-v1-3-0").Spec
	drift := false
	for _, f := range old.Findings {
		drift = drift || strings.HasPrefix(f.Reason, "version drift: echo runs")
	}
	if !drift {
		t.Errorf("no version drift finding on the v1.3.0 chart: %v", old.Findings)
	}
	kinds = nil
	for _, q := range old.Questions {
		kinds = append(kinds, q.Kind)
	}
	sameList(t, "questions (one instance)", kinds, []string{"constants"})
}

// Every fleet spec validates against the ChartSpec schema, questions
// included.
func TestFleetChartSpecSchema(t *testing.T) {
	needHelm(t)
	sch, err := jsonschema.NewCompiler().Compile("../../schema/chartspec.v1alpha1.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*FleetResult{fleetFixture(t, FleetOptions{Schema: fleetSchema(t)}), fleetFromStates(t, FleetOptions{})} {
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
}

func fleetFromStates(t *testing.T, opt FleetOptions) *FleetResult {
	t.Helper()
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, f := range []string{"alpha.tfstate", "bravo.tfstate", "charlie.terraform-1.5.4.show.json", "delta.opentofu-1.13.11.show.json", "echo.tfstate"} {
		paths = append(paths, filepath.Join("testdata/fleet", f))
	}
	insts, err := FleetFromStates(paths)
	if err != nil {
		t.Fatal(err)
	}
	opt.Out = t.TempDir()
	r, err := ComposeFleet(insts, k, opt)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Without the module's source, states group by their set of resources:
// the instances without the CI account and the one without ingress rules
// are flavors of their own, each with a drift finding and a question.
// With two instances or fewer, fields the same in all of them are asked
// about; the threshold is an option.
func TestFleetFingerprintDrift(t *testing.T) {
	needHelm(t)
	r := fleetFromStates(t, FleetOptions{})
	groups := map[string]string{}
	for _, c := range r.Charts {
		if !c.Verify.OK() {
			t.Errorf("%s not proven:\n%s", c.Spec.Chart.Name, FleetVerifyReport(c.Verify))
		}
		var names []string
		for _, in := range c.Spec.Fleet.Instances {
			names = append(names, in.Name)
		}
		var kinds []string
		for _, q := range c.Spec.Questions {
			kinds = append(kinds, q.Kind)
		}
		drift := ""
		for _, f := range c.Spec.Findings {
			if strings.HasPrefix(f.Reason, "drift: ") {
				drift = " drift"
			}
		}
		groups[strings.Join(names, ",")] = c.Spec.Fleet.Grouping + drift + " " + strings.Join(kinds, ",")
	}
	want := map[string]string{
		"bravo,delta":   "fingerprint constants,derived",
		"alpha,charlie": "fingerprint drift drift,constants,derived",
		"echo":          "fingerprint drift drift,constants",
	}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("flavors:\n got  %v\n want %v", groups, want)
	}
	// The drift question names the resource the flavor adds.
	for _, c := range r.Charts {
		for _, q := range c.Spec.Questions {
			if q.Kind == "drift" && c.Spec.Fleet.Instances[0].Name == "alpha" {
				if len(q.Fields) != 1 || q.Fields[0].Path != "google_service_account.ci" || q.Default != "drift" {
					t.Errorf("drift question: %+v", q)
				}
			}
		}
	}
	// A threshold of 2 trusts two instances.
	for _, c := range fleetFromStates(t, FleetOptions{MinInstances: 2}).Charts {
		for _, q := range c.Spec.Questions {
			if q.Kind == "constants" && len(c.Spec.Fleet.Instances) == 2 {
				t.Errorf("%s: asks about constants with 2 instances and a threshold of 2", c.Spec.Chart.Name)
			}
		}
	}
}

// The zero-diff check fails for the one instance whose values no longer
// render its state.
func TestFleetVerifyCatchesDifference(t *testing.T) {
	needHelm(t)
	r := fleetFixture(t, FleetOptions{})
	c := fleetChart(t, r, "app-stack-v1-4-0")
	for i := range c.Spec.Fleet.Instances {
		if c.Spec.Fleet.Instances[i].Name == "bravo" {
			c.Spec.Fleet.Instances[i].Values["ipCidrRange"] = "10.99.0.0/20"
		}
	}
	objs := map[string][]*Object{}
	insts, err := ReadFleetManifest("testdata/fleet/fleet.yaml")
	if err != nil {
		t.Fatal(err)
	}
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range insts {
		objs[in.Name] = ConvertState(in.State, k, Options{DeletionPolicy: "abandon"}).Objects
	}
	v := VerifyFleet(c.Spec, c.Dir, objs)
	if v.OK() {
		t.Fatal("verified a changed CIDR")
	}
	for _, in := range v.Instances {
		want := 0
		if in.Name == "bravo" {
			want = 1
		}
		if len(in.Differences) != want || want == 1 && !strings.Contains(in.Differences[0].Path, "ipCidrRange") {
			t.Errorf("%s: want %d ipCidrRange difference, got %v", in.Name, want, in.Differences)
		}
	}
}

// The values files Compile writes render their instances, and a new
// instance (another codename, region and set of rules) gets its own names.
func TestFleetInstanceFiles(t *testing.T) {
	needHelm(t)
	c := fleetChart(t, fleetFixture(t, FleetOptions{}), "app-stack-v1-4-0")
	b, err := os.ReadFile(filepath.Join(c.Dir, "instances", "delta.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var vals map[string]any
	if err := yaml.Unmarshal(b, &vals); err != nil {
		t.Fatal(err)
	}
	if vals["codeName"] != "delta" || vals["enableCi"] != false {
		t.Errorf("delta.yaml: %v", vals)
	}
	objs, err := renderChart(c.Dir, "x", "", map[string]any{"codeName": "kite", "region": "europe-west4",
		"ingress": map[string]any{"web": map[string]any{"allow": []any{map[string]any{"protocol": "tcp", "ports": []any{"80"}}}, "sourceRanges": []any{"0.0.0.0/0"}}}})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, o := range objs {
		names[str(o["kind"])+"/"+str(dig(o, "metadata", "name"))] = str(dig(o, "spec", "resourceID"))
	}
	for _, n := range []string{"ComputeFirewall/kite-allow-web", "StorageBucket/acme-pay-prod-kite-euw4-assets", "IAMServiceAccount/kite-ci", "ComputeRoute/kite-egress-1"} {
		if _, ok := names[n]; !ok {
			t.Errorf("no %s in %v", n, names)
		}
	}
}

// A fleet of the same state in every form both tools write (raw and
// show -json, Terraform and OpenTofu, one with a deposed instance) is one
// flavor per module call, every field fixed, every instance proven.
func TestFleetAllStateForms(t *testing.T) {
	needHelm(t)
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	insts, err := FleetFromStates([]string{
		"testdata/synthetic/gke/terraform.tfstate",
		"testdata/stateformats/gke.opentofu.tfstate",
		"testdata/stateformats/gke.terraform-1.17.2.show.json",
		"testdata/stateformats/gke.opentofu-1.10.7.show.json",
		"testdata/stateformats/gke.deposed.tfstate",
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := ComposeFleet(insts, k, FleetOptions{Out: t.TempDir(), Environment: "prod"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Charts) != 2 {
		t.Fatalf("want one chart per call (gke_standard, network), got %d", len(r.Charts))
	}
	for _, c := range r.Charts {
		if !c.Verify.OK() || len(c.Verify.Instances) != 5 {
			t.Errorf("%s not proven on 5 instances:\n%s", c.Spec.Chart.Name, FleetVerifyReport(c.Verify))
		}
		if v := fieldsIn(c.Spec, BucketVaries); len(v) > 0 {
			t.Errorf("%s: fields vary across copies of one state: %v", c.Spec.Chart.Name, v)
		}
		if len(c.Spec.Fleet.Shapes) > 0 {
			t.Errorf("%s: shapes in copies of one state: %v", c.Spec.Chart.Name, c.Spec.Fleet.Shapes)
		}
	}
}

// A terragrunt.hcl beside each state gives the module's source and ref:
// the instances group by it, and the CI account some lack is a toggle.
func TestFleetTerragruntSource(t *testing.T) {
	needHelm(t)
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var paths []string
	for _, n := range []string{"alpha", "bravo"} {
		d := filepath.Join(dir, n)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join("testdata/fleet", n+".tfstate"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "terraform.tfstate"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		hcl := "terraform {\n  source = \"git::https://git.example.com/platform/app-stack.git?ref=v1.4.0\"\n}\n"
		if err := os.WriteFile(filepath.Join(d, "terragrunt.hcl"), []byte(hcl), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, filepath.Join(d, "terraform.tfstate"))
	}
	insts, err := FleetFromStates(paths)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ComposeFleet(insts, k, FleetOptions{Out: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Charts) != 1 {
		t.Fatalf("want one chart, got %d", len(r.Charts))
	}
	c := r.Charts[0]
	if c.Spec.Chart.Name != "app-stack" || c.Spec.Fleet.Grouping != "source" || c.Spec.Fleet.Ref != "v1.4.0" || !c.Verify.OK() {
		t.Errorf("%s grouping %s ref %s ok %v", c.Spec.Chart.Name, c.Spec.Fleet.Grouping, c.Spec.Fleet.Ref, c.Verify.OK())
	}
	toggle := false
	for _, s := range c.Spec.Fleet.Shapes {
		toggle = toggle || s.Shape == "toggle" && s.Value == "enableCi"
	}
	if !toggle {
		t.Errorf("no enableCi toggle: %v", c.Spec.Fleet.Shapes)
	}
}

func TestRegionShort(t *testing.T) {
	for in, want := range map[string]string{
		"us-east4": "use4", "us-central1": "usc1", "europe-west1": "euw1", "asia-southeast1": "asse1",
		"northamerica-northeast2": "nane2", "us-east-1": "use1", "ap-southeast-2": "apse2",
		"us-east4-a": "", "global": "", "US": "",
	} {
		if got := RegionShort(in); got != want {
			t.Errorf("RegionShort(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitAddress(t *testing.T) {
	for in, want := range map[string][3]string{
		`google_compute_route.egress[2]`:                                {"google_compute_route.egress", "[2]", "2"},
		`google_compute_firewall.ingress["ssh"]`:                        {"google_compute_firewall.ingress", `["ssh"]`, "ssh"},
		`module.subnets.google_compute_subnetwork.this["us-east4/a]b"]`: {"module.subnets.google_compute_subnetwork.this", `["us-east4/a]b"]`, "us-east4/a]b"},
		`google_compute_network.vpc`:                                    {"google_compute_network.vpc", "", ""},
	} {
		b, raw, key := splitAddress(in)
		if [3]string{b, raw, key} != want {
			t.Errorf("splitAddress(%s) = %q %q %q, want %v", in, b, raw, key, want)
		}
	}
	if got := relAddress(`module.vpc["a"].module.subnets.google_x.y[0]`, "vpc"); got != "module.subnets.google_x.y[0]" {
		t.Errorf("relAddress: %s", got)
	}
	if s, r := splitSourceRef("git::https://h/x.git//mod?ref=v2&depth=1", ""); s != "git::https://h/x.git//mod?depth=1" || r != "v2" {
		t.Errorf("splitSourceRef: %s %s", s, r)
	}
	if got := moduleName("git::https://h/platform/app-stack.git//modules/net?ref=v1"); got != "net" {
		t.Errorf("moduleName: %s", got)
	}
}
