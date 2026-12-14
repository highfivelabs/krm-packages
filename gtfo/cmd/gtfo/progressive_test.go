// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

// Progressive import (BND-488): the map is the state of an import. These
// drive `gtfo structure` as a person would, one step at a time.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

type tree struct {
	t *testing.T
	// dir is a git repository holding live/<env>/<unit>; mapPath its map.
	dir, mapPath string
}

func newTree(t *testing.T, units map[string]string) *tree {
	t.Helper()
	tr := &tree{t: t, dir: t.TempDir()}
	tr.write(".git/HEAD", "ref: refs/heads/main\n")
	tr.mapPath = filepath.Join(tr.dir, "import", "map.yaml")
	for u, body := range units {
		tr.write(u+"/terragrunt.hcl", body)
	}
	return tr
}

func (tr *tree) write(rel, body string) {
	tr.t.Helper()
	p := filepath.Join(tr.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		tr.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		tr.t.Fatal(err)
	}
}

// run imports a directory of the tree and returns the map; blocked says
// whether it ended with a finding (exit 1).
func (tr *tree) run(dir string) (m *gtfo.StructureMap, blocked bool) {
	tr.t.Helper()
	err := cmdStructure([]string{"--estate", filepath.Join(tr.dir, dir), "--out", tr.mapPath})
	if err != nil && !errors.Is(err, errBlocked) {
		tr.t.Fatal(err)
	}
	m, rerr := gtfo.ReadMap(tr.mapPath)
	if rerr != nil {
		tr.t.Fatal(rerr)
	}
	return m, err != nil
}

func (tr *tree) ok(dir string) *gtfo.StructureMap {
	tr.t.Helper()
	m, blocked := tr.run(dir)
	if blocked {
		tr.t.Fatalf("%s: findings %+v", dir, m.Findings)
	}
	return m
}

// edit replaces text of the map, as a person editing it would.
func (tr *tree) edit(old, new string) {
	tr.t.Helper()
	b, err := os.ReadFile(tr.mapPath)
	if err != nil {
		tr.t.Fatal(err)
	}
	if !strings.Contains(string(b), old) {
		tr.t.Fatalf("the map holds no %q:\n%s", old, b)
	}
	tr.write("import/map.yaml", strings.Replace(string(b), old, new, 1))
}

func (tr *tree) append(s string) {
	tr.t.Helper()
	b, err := os.ReadFile(tr.mapPath)
	if err != nil {
		tr.t.Fatal(err)
	}
	tr.write("import/map.yaml", string(b)+s)
}

func shape(m *gtfo.StructureMap) string {
	var out []string
	for _, s := range m.Stacks {
		var cs []string
		for _, c := range s.Components {
			cs = append(cs, c.Name)
		}
		out = append(out, s.Name+"("+s.Environment+"): "+strings.Join(cs, " "))
	}
	return strings.Join(out, "; ")
}

func comp(t *testing.T, m *gtfo.StructureMap, unit string) *gtfo.MapComponent {
	t.Helper()
	_, c := m.Component(unit)
	if c == nil {
		t.Fatalf("no Component holds %s: %s", unit, shape(m))
	}
	return c
}

const vpcHCL = "terraform { source = \"tfr:///org/net/google?version=1\" }\ninputs = { name = \"v\" }\n"

const appHCL = `terraform { source = "tfr:///org/app/google?version=1" }
dependency "vpc" { config_path = "../vpc" }
inputs = { network = dependency.vpc.outputs.name }
`

func devTree(t *testing.T) *tree {
	return newTree(t, map[string]string{"live/dev/vpc": vpcHCL, "live/dev/app": appHCL})
}

// One unit, then a second, then their parent: the lone stacks combine into
// one StackTemplate wired from the dependency block, and each Component
// keeps its name, ID and Package.
func TestProgressiveImport(t *testing.T) {
	tr := devTree(t)
	m := tr.ok("live/dev/vpc")
	if got := shape(m); got != "live-dev-vpc(dev): vpc" {
		t.Fatalf("step 1: %s", got)
	}
	vpc := comp(t, m, "live/dev/vpc")

	m = tr.ok("live/dev/app")
	if got := shape(m); got != "live-dev-app(dev): app; live-dev-vpc(dev): vpc" {
		t.Fatalf("step 2: %s", got)
	}
	app := comp(t, m, "live/dev/app")
	if len(app.Wires) != 0 || len(app.External) != 1 || app.External[0].Unit != "live/dev/vpc" {
		t.Fatalf("step 2: app %+v", app)
	}

	m = tr.ok("live/dev")
	if got := shape(m); got != "live-dev(dev): app vpc" {
		t.Fatalf("step 3: %s", got)
	}
	got := comp(t, m, "live/dev/app")
	if len(got.Wires) != 1 || got.Wires[0] != (gtfo.MapWire{Input: "network", Component: "vpc", Output: "name", Mechanism: "dependency"}) || len(got.External) != 0 {
		t.Errorf("step 3: app %+v", got)
	}
	v := comp(t, m, "live/dev/vpc")
	if v.ID == "" || v.ID != vpc.ID || v.Package != vpc.Package || got.ID != app.ID {
		t.Errorf("step 3: IDs or Packages changed: %+v %+v", v, got)
	}

	before, _ := os.ReadFile(tr.mapPath)
	tr.ok("live/dev")
	tr.ok("live/dev/vpc")
	if after, _ := os.ReadFile(tr.mapPath); string(after) != string(before) {
		t.Errorf("a rerun changed the map:\n%s\nwas\n%s", after, before)
	}
}

// A person's edits of names, grouping and Packages survive a rerun.
func TestProgressiveKeepsEdits(t *testing.T) {
	tr := devTree(t)
	tr.ok("live")
	tr.edit("name: dev\n", "name: platform\n")
	tr.edit("package: org-net-google", "package: our-vpc")
	tr.edit("  environment: dev", "  environment: development")
	m := tr.ok("live")
	if got := shape(m); got != "platform(development): app vpc" {
		t.Fatalf("stack name lost: %s", got)
	}
	if p := comp(t, m, "dev/vpc").Package; p != "our-vpc" {
		t.Errorf("package lost: %s", p)
	}
	// A new unit joins the renamed stack.
	tr.write("live/dev/db/terragrunt.hcl", vpcHCL)
	if got := shape(tr.ok("live")); got != "platform(development): app vpc db" {
		t.Errorf("after adding db: %s", got)
	}
}

// A Component moved to another stack by hand stays there, and its wire
// becomes an edge that leaves the StackInstance.
func TestProgressiveKeepsHandMove(t *testing.T) {
	tr := devTree(t)
	m := tr.ok("live")
	var app *gtfo.MapComponent
	for i, c := range m.Stacks[0].Components {
		if c.Name == "app" {
			app = c
			m.Stacks[0].Components = append(m.Stacks[0].Components[:i:i], m.Stacks[0].Components[i+1:]...)
			break
		}
	}
	m.Stacks = append(m.Stacks, &gtfo.MapStack{Name: "apps", Environment: "dev", Components: []*gtfo.MapComponent{app}})
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	tr.write("import/map.yaml", string(b))
	m, blocked := tr.run("live")
	if !blocked || !strings.Contains(findings(m), "now pinned-external") {
		t.Fatalf("missing wiring change: %s", findings(m))
	}
	tr.ok("live")
	if got := shape(m); got != "apps(dev): app; dev(dev): vpc" {
		t.Fatalf("move lost: %s", got)
	}
	a := comp(t, m, "dev/app")
	if len(a.Wires) != 0 || len(a.External) != 1 || a.External[0].Stack != "dev" {
		t.Errorf("app %+v", a)
	}
}

// What gtfo derives from the units and cannot keep as an edit is a finding,
// and the edit stays in the map.
func TestProgressiveDerivedEditIsAFinding(t *testing.T) {
	tr := devTree(t)
	tr.ok("live")
	tr.edit("input: network", "input: subnetwork")
	for range 2 {
		m, blocked := tr.run("live")
		if !blocked || !strings.Contains(findings(m), "edited by hand") {
			t.Fatalf("blocked %v, findings %s", blocked, findings(m))
		}
		if w := comp(t, m, "dev/app").Wires; len(w) != 1 || w[0].Input != "subnetwork" {
			t.Fatalf("the edit is gone: %+v", w)
		}
	}
}

// Comments cannot survive the map being written again.
func TestProgressiveCommentIsAFinding(t *testing.T) {
	tr := devTree(t)
	tr.ok("live")
	tr.edit("stacks:\n", "# why\nstacks:\n")
	if m, blocked := tr.run("live"); !blocked || !strings.Contains(findings(m), "comment") {
		t.Fatalf("findings %s", findings(m))
	}
}

func findings(m *gtfo.StructureMap) string {
	var out []string
	for _, f := range m.Findings {
		out = append(out, f.Source+": "+f.Reason)
	}
	return strings.Join(out, "\n")
}

// move, rename and split are data, applied once and again with the same
// result; removing one does not undo it and says so.
func TestProgressiveOverrides(t *testing.T) {
	tr := devTree(t)
	tr.write("live/dev/db/terragrunt.hcl", vpcHCL)
	tr.ok("live")
	tr.append(`overrides:
- merge: {into: vpc, components: [db]}
- split: {component: vpc, units: [dev/db], into: database}
- move: {component: app, to: apps}
- rename: {component: app, to: web}
- rename: {stack: dev, to: network}
- rename: {package: org-net-google, to: our-net}
`)
	want := "apps(dev): web; network(dev): vpc database"
	var first string
	for range 3 {
		m, blocked := tr.run("live")
		if blocked != (first == "") {
			t.Fatalf("blocked %v: %s", blocked, findings(m))
		}
		m.Findings = nil
		if got := shape(m); got != want {
			t.Fatalf("%s, want %s (%s)", got, want, findings(m))
		}
		if p := comp(t, m, "dev/db").Package; p != "our-net" {
			t.Errorf("package rename: %s", p)
		}
		b, _ := m.Encode()
		if first != "" && first != string(b) {
			t.Errorf("the overrides did not settle:\n%s\nwas\n%s", b, first)
		}
		first = string(b)
	}
	tr.edit("- rename:\n    component: app\n    to: web\n", "")
	m, blocked := tr.run("live")
	if !blocked || !strings.Contains(findings(m), "removed") {
		t.Fatalf("removing an override: %s", findings(m))
	}
	if got := shape(tr.ok("live")); got != want {
		t.Errorf("after accepting the removal: %s", got)
	}
}

func TestProgressiveBadOverride(t *testing.T) {
	tr := devTree(t)
	tr.ok("live")
	tr.append("overrides:\n- move: {component: nope, to: x}\n- rename: {component: vpc, to: app}\n")
	m, blocked := tr.run("live")
	if !blocked || !strings.Contains(findings(m), "nope") || !strings.Contains(findings(m), "app") {
		t.Fatalf("findings %s", findings(m))
	}
}

// A dependency on a unit that is not imported is one finding, which the
// person accepts in the map; importing the producer later needs no change.
func TestProgressiveOutsideDependency(t *testing.T) {
	tr := devTree(t)
	m, blocked := tr.run("live/dev/app")
	if !blocked || len(m.Findings) != 1 || !strings.Contains(m.Findings[0].Reason, "accept: {unit: live/dev/vpc}") {
		t.Fatalf("findings %+v", m.Findings)
	}
	tr.append("overrides:\n- accept: {unit: live/dev/vpc}\n")
	m = tr.ok("live/dev/app")
	if len(m.Findings) != 1 || !m.Findings[0].Accepted {
		t.Fatalf("findings %+v", m.Findings)
	}
	if e := comp(t, m, "live/dev/app").External; len(e) != 1 || e[0].Status != "pinned-external" || e[0].Unit != "live/dev/vpc" || e[0].Stack != "" {
		t.Fatalf("external %+v", e)
	}
	tr.ok("live/dev/vpc")
	if m = tr.ok("live/dev"); len(m.Findings) != 0 || len(comp(t, m, "live/dev/app").Wires) != 1 {
		t.Fatalf("after importing the producer: %+v", m.Findings)
	}
}

// A Component the person removed is not imported again without saying so.
func TestProgressiveRemovedComponent(t *testing.T) {
	tr := devTree(t)
	m := tr.ok("live")
	for i, c := range m.Stacks[0].Components {
		if c.Name == "app" {
			m.Stacks[0].Components = append(m.Stacks[0].Components[:i:i], m.Stacks[0].Components[i+1:]...)
			break
		}
	}
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	tr.write("import/map.yaml", string(b))
	m, blocked := tr.run("live")
	if !blocked || !strings.Contains(findings(m), "dev/app") {
		t.Fatalf("findings %s", findings(m))
	}
	if _, c := m.Component("dev/app"); c != nil {
		t.Errorf("the removed Component came back: %s", shape(m))
	}
}

// Conflicting unit environments fall back to the import's common path or a stand-in.
func TestProgressiveEnvironment(t *testing.T) {
	tr := newTree(t, map[string]string{
		"teams/payments/live/qa/a/vpc": "inputs = { environment = \"sandbox\" }\n",
		"teams/payments/live/qa/b/app": "locals { env = \"testing\" }\n",
	})
	m := tr.ok("teams/payments/live/qa")
	if m.Team != "payments" || m.Environment != "qa" || m.Namespace() != "payments-qa" {
		t.Fatalf("identity: %+v", m)
	}
	for _, s := range m.Stacks {
		if s.Environment != m.Environment {
			t.Errorf("%s: environment = %s", s.Name, s.Environment)
		}
	}
}

func TestProgressiveIdentityStaysWithImport(t *testing.T) {
	tr := newTree(t, map[string]string{
		"live/a/vpc": vpcHCL,
		"live/b/app": "inputs = { env = \"prod\" }\n",
	})
	for _, dir := range []string{"live/a/vpc", "live/b/app", "live"} {
		m := tr.ok(dir)
		if m.Team != "default" || m.Environment != "imported" || !m.TeamStandIn || !m.EnvironmentStandIn {
			t.Fatalf("%s: identity: %+v", dir, m)
		}
		for _, s := range m.Stacks {
			if s.Environment != m.Environment {
				t.Errorf("%s: environment = %s", s.Name, s.Environment)
			}
		}
	}
}

func TestProgressiveUnitOutsideGit(t *testing.T) {
	tr := devTree(t)
	if err := os.RemoveAll(filepath.Join(tr.dir, ".git")); err != nil {
		t.Fatal(err)
	}
	a := comp(t, tr.ok("live/dev/vpc"), "vpc")
	tr.ok("live/dev/app")
	m := tr.ok("live/dev")
	b := comp(t, m, "vpc")
	if a.ID != b.ID || len(m.Stacks) != 1 || len(comp(t, m, "app").Wires) != 1 {
		t.Fatalf("combined map: %s", shape(m))
	}
}

func TestProgressiveLoneEnvironmentEdit(t *testing.T) {
	tr := devTree(t)
	tr.ok("live/dev/vpc")
	tr.edit("  environment: dev", "  environment: qa")
	tr.ok("live/dev/app")
	if got := shape(tr.ok("live/dev")); got != "live-dev(qa): app vpc" {
		t.Fatalf("combined shape: %s", got)
	}
}

func TestProgressiveSplitRestoresID(t *testing.T) {
	tr := devTree(t)
	before := tr.ok("live")
	id := comp(t, before, "dev/app").ID
	tr.append("overrides:\n- rename: {component: app, to: web}\n- merge: {into: vpc, components: [web]}\n")
	merged := tr.ok("live")
	merged.Overrides = append(merged.Overrides, gtfo.MapOverride{Split: &gtfo.SplitOverride{Component: "vpc", Units: []string{"dev/app"}, Into: "frontend"}})
	b, err := merged.Encode()
	if err != nil {
		t.Fatal(err)
	}
	tr.write("import/map.yaml", string(b))
	after := tr.ok("live")
	if c := comp(t, after, "dev/app"); c.ID != id {
		t.Fatalf("restored ID %s, want %s", c.ID, id)
	}
	got := strings.Join(changes(merged, after), "\n")
	if !strings.Contains(got, "split") || strings.Contains(got, "vpc is now") {
		t.Fatalf("changes: %s", got)
	}
}

func TestProgressiveDuplicateExternal(t *testing.T) {
	tr := devTree(t)
	tr.write("live/dev/app/terragrunt.hcl", `dependency "one" { config_path = "../vpc" }
dependency "two" { config_path = "../vpc" }
dependencies { paths = ["../vpc", "../vpc"] }
`)
	m, blocked := tr.run("live/dev/app")
	if e := comp(t, m, "live/dev/app").External; !blocked || len(e) != 1 || len(m.Findings) != 1 {
		t.Fatalf("external %+v, findings %+v", e, m.Findings)
	}
}

func TestProgressiveOutput(t *testing.T) {
	tr := newTree(t, map[string]string{"unit": vpcHCL})
	for _, format := range [][]string{{"--json"}, {"-o", "json"}, {"--output=yaml"}} {
		var out strings.Builder
		args := []string{"--estate", filepath.Join(tr.dir, "unit"), "--out", tr.mapPath}
		if err := runStructure(append(args, format...), &out); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(format[0], "=yaml") {
			if !strings.Contains(out.String(), "format_version:") || !strings.Contains(out.String(), "team_stand_in: true") {
				t.Fatalf("yaml: %s", &out)
			}
			continue
		}
		var result map[string]any
		if err := json.Unmarshal([]byte(out.String()), &result); err != nil || result["format_version"] == nil || result["team_stand_in"] != true || result["environment_stand_in"] != true {
			t.Fatalf("json: %s (%v)", &out, err)
		}
	}
}

// Each step composes only the Package whose source and states are new.
func TestProgressiveUnitsReuse(t *testing.T) {
	bucket := "terraform { source = \"tfr:///org/bucket/google?version=1\" }\n"
	mirror := strings.Replace(bucket, "/bucket/", "/mirror/", 1) +
		"dependency \"bucket\" { config_path = \"../a\" }\ninputs = { location = dependency.bucket.outputs.location }\n"
	tr := newTree(t, map[string]string{"live/dev/a": bucket, "live/dev/b": mirror})
	state := func(unit, name string) {
		tr.write("states/"+unit+"/terraform.tfstate", `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"`+name+`","project":"demo-p","location":"US"}}]}]}`)
	}
	state("live/dev/a", "demo-logs")
	state("live/dev/b", "demo-mirror")
	out := filepath.Join(tr.dir, "charts")
	units := func() string {
		t.Helper()
		var b strings.Builder
		bad, err := runUnits([]string{"--kcc", "../../internal/gtfo/testdata/kcc", "--map", tr.mapPath, "--states", filepath.Join(tr.dir, "states"), "--out", out}, &b)
		if err != nil || bad != 0 {
			t.Fatalf("units: %d, %v\n%s", bad, err, &b)
		}
		return b.String()
	}
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(out, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tr.ok("live/dev/a")
	if s := units(); strings.Contains(s, "reused") {
		t.Fatalf("first run: %s", s)
	}
	firstChart := read("org-bucket-google/chartspec.yaml")
	tr.ok("live/dev/b")
	if s := units(); strings.Count(s, "proof reused") != 1 {
		t.Fatalf("sibling run: %s", s)
	}
	secondChart := read("org-mirror-google/chartspec.yaml")
	tr.ok("live/dev")
	if s := units(); strings.Count(s, "proof reused") != 2 {
		t.Fatalf("combined run: %s", s)
	}
	if read("org-bucket-google/chartspec.yaml") != firstChart || read("org-mirror-google/chartspec.yaml") != secondChart {
		t.Fatal("combining the stack changed a proven chart")
	}
	if _, err := os.Stat(filepath.Join(out, "bundt/live-dev-a.yaml")); !os.IsNotExist(err) {
		t.Fatalf("the lone stack is still present: %v", err)
	}
	if got := read("bundt/live-dev.yaml"); !strings.Contains(got, "scope: default/dev") || !strings.Contains(got, "dependsOn:") {
		t.Fatalf("combined bundle: %s", got)
	}
	tr.append("tfCutover:\n  live/dev/a: [shop-net-tf]\n  live/dev/b: [shop-db-tf]\n" +
		"overrides:\n- rename: {component: a, to: network}\n- rename: {component: b, to: db}\n")
	tr.ok("live/dev")
	if s := units(); strings.Count(s, "proof reused") != 2 {
		t.Fatalf("cutover should reuse both chart proofs: %s", s)
	}
	if got := read("bundt/live-dev.yaml"); !strings.Contains(got, "hfl.dev/tf-cutover: db=shop-db-tf,network=shop-net-tf") {
		t.Fatalf("bundle did not use the confirmed states and renamed Components: %s", got)
	}
	if read("org-bucket-google/chartspec.yaml") != firstChart || read("org-mirror-google/chartspec.yaml") != secondChart {
		t.Fatal("confirming cutover changed a proven chart")
	}
	state("live/dev/a", "demo-logs-2")
	if s := units(); strings.Count(s, "proof reused") != 1 {
		t.Errorf("changing one state should reuse only the other proof: %s", s)
	}
}

func TestUnitsRejectsInvalidCutoverBeforeWriting(t *testing.T) {
	for _, tc := range []struct{ mapping, want string }{
		{"other: [shop-tf]", "unknown unit"},
		{"vpc: []", "at least one"},
		{`vpc: [""]`, "invalid state name"},
		{`vpc: ["shop-tf+other"]`, "invalid state name"},
		{`vpc: ["shop-tf", "shop-tf"]`, "duplicate state name"},
	} {
		t.Run(tc.mapping, func(t *testing.T) {
			tr := devTree(t)
			tr.ok("live/dev")
			tr.append("tfCutover:\n  " + tc.mapping + "\n")
			out := filepath.Join(tr.dir, "charts")
			args := []string{"--kcc", "../../internal/gtfo/testdata/kcc", "--map", tr.mapPath, "--out", out}
			if _, err := runUnits(args, &strings.Builder{}); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("units error = %v, want %q", err, tc.want)
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatalf("output exists after invalid map: %v", err)
			}
		})
	}
}

// A tree with a root configuration named terragrunt.hcl at its top is a tree,
// not one unit: its paths stay relative to it.
func TestProgressiveRootConfigIsNotAUnit(t *testing.T) {
	child := "include \"root\" { path = find_in_parent_folders() }\n"
	tr := newTree(t, map[string]string{"live": "inputs = {}\n", "live/dev/vpc": child})
	if m := tr.ok("live"); len(m.Imported) != 1 || m.Imported[0] != "dev/vpc" {
		t.Errorf("units %v, root %s", m.Imported, m.Base)
	}
}

// A refused merge does not take a hand edit with it.
func TestProgressiveRefusedMergeKeepsEdit(t *testing.T) {
	dep := func(on string) string {
		return "dependencies { paths = [\"../" + on + "\"] }\n"
	}
	tr := newTree(t, map[string]string{"live/dev/a": dep("x"), "live/dev/b": vpcHCL, "live/dev/x": dep("b"), "live/dev/app": appHCL, "live/dev/vpc": vpcHCL})
	tr.ok("live")
	tr.edit("input: network", "input: subnetwork")
	tr.append("overrides:\n- merge: {into: a, components: [b]}\n")
	m, _ := tr.run("live")
	if w := comp(t, m, "dev/app").Wires; len(w) != 1 || w[0].Input != "subnetwork" {
		t.Fatalf("the edit is gone: %+v (%s)", w, findings(m))
	}
}

func TestProgressiveDuplicateID(t *testing.T) {
	tr := devTree(t)
	m := tr.ok("live")
	tr.edit("id: "+comp(t, m, "dev/vpc").ID, "id: "+comp(t, m, "dev/app").ID)
	if m, blocked := tr.run("live"); !blocked || !strings.Contains(findings(m), "id") {
		t.Fatalf("findings %s", findings(m))
	}
}

// A map that records no base cannot be grown from some other directory.
func TestProgressiveMapWithoutRoot(t *testing.T) {
	tr := devTree(t)
	m := tr.ok("live")
	m.Base = ""
	for _, c := range m.Stacks[0].Components {
		c.ID, c.Derived = "", ""
	}
	m.Imported = nil
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	tr.write("import/map.yaml", string(b))
	err = cmdStructure([]string{"--estate", filepath.Join(tr.dir, "live/dev/vpc"), "--out", tr.mapPath})
	if err == nil || !strings.Contains(err.Error(), "--base-dir") {
		t.Fatalf("err %v", err)
	}
	if after, _ := os.ReadFile(tr.mapPath); string(after) != string(b) {
		t.Errorf("the map was written:\n%s", after)
	}
	tr.ok("live")
}

// An older map lists no edge to a unit outside its tree; that is no hand
// edit.
func TestProgressiveOlderMapOutsideDependency(t *testing.T) {
	tr := devTree(t)
	tr.write("import/map.yaml", "estate: e\nstacks:\n- name: root\n  environment: app\n  components:\n  - name: app\n    package: org-app-google\n    source: tfr:///org/app/google?version=1\n    units: [.]\n")
	m, _ := tr.run("live/dev/app")
	if strings.Contains(findings(m), "edited by hand") {
		t.Fatalf("findings %s", findings(m))
	}
}

// Running again over a map keeps its overrides and answers without --map.
func TestProgressiveKeepsOverridesAndAnswers(t *testing.T) {
	tr := devTree(t)
	tr.ok("live")
	tr.append("answers:\n  region: us\noverrides:\n- rename: {component: app, to: web}\n")
	tr.ok("live")
	m := tr.ok("live")
	if m.Answers["region"] != "us" || len(m.Overrides) != 1 || comp(t, m, "dev/app").Name != "web" {
		t.Errorf("answers %v, overrides %v", m.Answers, m.Overrides)
	}
}

// Nothing on a command line is ignored: an argument no command takes is
// refused before anything is read or written.
func TestStrayArgumentRefused(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	for name, run := range map[string]func() error{
		"state":      func() error { return cmdState([]string{"stray", "--out", out}) },
		"krm":        func() error { return cmdKRM([]string{"stray", "--out", out}) },
		"terragrunt": func() error { return cmdTerragrunt([]string{"stray", "--out", out}) },
		"names":      func() error { return cmdNames([]string{"stray", "--assets", "x"}) },
		"synth":      func() error { return cmdSynth([]string{"stray", "--out", out}) },
		"compose":    func() error { _, err := cmdCompose([]string{"stray", "--out", out}); return err },
		"structure":  func() error { return cmdStructure([]string{"stray", "--out", out}) },
		"units":      func() error { _, err := cmdUnits([]string{"stray", "--out", out}); return err },
		"ledger":     func() error { return cmdLedger([]string{"stray", "--out", out}) },
	} {
		if err := run(); err == nil || !strings.Contains(err.Error(), `"stray"`) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("something was written: %v", err)
	}
}

func TestImportStructuredCLIError(t *testing.T) {
	for name, run := range map[string]func([]string, *strings.Builder) error{
		"structure":  func(a []string, out *strings.Builder) error { return runStructure(a, out) },
		"diagram":    func(a []string, out *strings.Builder) error { return cmdDiagram(a, out) },
		"terragrunt": func(a []string, out *strings.Builder) error { return runTerragrunt(a, out) },
		"units":      func(a []string, out *strings.Builder) error { _, err := runUnits(a, out); return err },
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			if err := run([]string{"--invalid", "--json"}, &out); err == nil {
				t.Fatal("an invalid flag succeeded")
			}
			var result struct {
				Version int               `json:"format_version"`
				Error   map[string]string `json:"error"`
			}
			if err := json.Unmarshal([]byte(out.String()), &result); err != nil || result.Version != 1 || result.Error["next_step"] == "" {
				t.Fatalf("output: %s (%v)", &out, err)
			}
		})
	}
}

func TestProgressiveTeamFromRepositoryName(t *testing.T) {
	tr := devTree(t)
	repo := filepath.Join(tr.dir, "payments-infra")
	if err := os.Mkdir(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".git", "live"} {
		if err := os.Rename(filepath.Join(tr.dir, name), filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}
	tr.dir = repo
	tr.mapPath = filepath.Join(repo, "import", "map.yaml")
	m := tr.ok("live/dev/vpc")
	if m.Team != "payments" || m.TeamStandIn {
		t.Fatalf("Team %q, stand-in %v", m.Team, m.TeamStandIn)
	}
}
