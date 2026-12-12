// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// diagramMap has two StackInstances, wires and an order edge inside one,
// and an edge that leaves the other.
func diagramMap() *StructureMap {
	return &StructureMap{Estate: "demo", Stacks: []*MapStack{
		{Name: "dev-gcp", Environment: "dev", Components: []*MapComponent{
			{Name: "gke", Units: []string{"dev/gcp/gke"}, Package: "gke", DependsOn: []string{"vpc", "dns"},
				Wires:    []MapWire{{Input: "network", Component: "vpc", Output: "name"}, {Input: "subnet", Component: "vpc", Output: "subnet"}},
				External: []MapExternal{{Input: "folder_id", Stack: "global-gcp", Unit: "global/gcp/folders", Output: "id", Status: "pinned-external"}}},
			{Name: "dns", Units: []string{"dev/gcp/dns"}, Package: "dns"},
			{Name: "vpc", Units: []string{"dev/gcp/vpc"}, Package: "net-vpc"},
		}},
		{Name: "global-gcp", Environment: "global", Components: []*MapComponent{
			{Name: "folders", Units: []string{"global/gcp/folders"}, Package: "folders"},
		}},
	}}
}

func build(t *testing.T, m *StructureMap, opt DiagramOptions) *Diagram {
	t.Helper()
	d, err := BuildDiagram(m, opt)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func excalidraw(t *testing.T, d *Diagram) []byte {
	t.Helper()
	b, err := d.Excalidraw()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The same map draws the same bytes, whatever order it lists things in.
func TestDiagramDeterministic(t *testing.T) {
	a := build(t, diagramMap(), DiagramOptions{})
	m := diagramMap()
	slices.Reverse(m.Stacks)
	for _, s := range m.Stacks {
		slices.Reverse(s.Components)
		for _, c := range s.Components {
			slices.Reverse(c.Wires)
			slices.Reverse(c.DependsOn)
		}
	}
	b := build(t, m, DiagramOptions{})
	if !bytes.Equal(excalidraw(t, a), excalidraw(t, b)) {
		t.Error("the .excalidraw differs for the same map in another order")
	}
	if !bytes.Equal(a.SVG(), b.SVG()) {
		t.Error("the SVG differs for the same map in another order")
	}
	dec := xml.NewDecoder(bytes.NewReader(a.SVG()))
	for {
		if _, err := dec.Token(); err != nil {
			if err != io.EOF {
				t.Fatalf("the SVG is not well-formed XML: %v", err)
			}
			break
		}
	}
}

// Every box and arrow carries its ID and a short name, IDs are unique, and
// a regrouping elsewhere leaves a name as it was.
func TestDiagramNames(t *testing.T) {
	d := build(t, diagramMap(), DiagramOptions{})
	var scene struct {
		Elements []struct {
			ID         string         `json:"id"`
			Type       string         `json:"type"`
			CustomData map[string]any `json:"customData"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(excalidraw(t, d), &scene); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range scene.Elements {
		if seen[e.ID] {
			t.Errorf("element ID %s twice", e.ID)
		}
		seen[e.ID] = true
		if e.Type == "text" {
			continue
		}
		if e.CustomData["id"] != e.ID || e.CustomData["name"] == nil || e.CustomData["name"] == "" || e.CustomData["kind"] == nil {
			t.Errorf("%s %s: customData %v lacks its kind, ID or name", e.Type, e.ID, e.CustomData)
		}
	}
	for _, id := range []string{"template:dev-gcp", "instance:dev-gcp/dev", "component:dev-gcp@dev/gke", "component:global-gcp@global/folders"} {
		if !seen[id] {
			t.Errorf("no element %s", id)
		}
	}
	kinds := map[string]int{}
	names := map[string]string{}
	for _, e := range d.Edges {
		kinds[e.Kind]++
		names[e.ID] = e.Name
	}
	// vpc to gke wired (both wires on one edge), dns to gke ordered.
	if kinds["wired"] != 1 || kinds["ordered"] != 1 || kinds["pinned-external"] != 1 {
		t.Errorf("edges by kind: %v", kinds)
	}
	m := diagramMap()
	m.Overrides = []MapOverride{{Merge: &MergeOverride{Into: "vpc", Components: []string{"dns"}}}}
	m.Apply()
	for _, e := range build(t, m, DiagramOptions{}).Edges {
		if was, ok := names[e.ID]; ok && was != e.Name {
			t.Errorf("%s was %s, is %s after an unrelated merge", e.ID, was, e.Name)
		}
	}
}

// checkPlacement: boxes nest, and no arrow runs through a Component box.
func checkPlacement(t *testing.T, d *Diagram) {
	t.Helper()
	l := layoutDiagram(d)
	shapes := map[string]*drawShape{}
	var comps []*drawShape
	for _, s := range l.Shapes {
		shapes[s.ID] = s
		if s.Data["kind"] == "component" {
			comps = append(comps, s)
		}
		if s.X < 0 || s.Y < 0 || s.X+s.W > l.W || s.Y+s.H > l.H {
			t.Errorf("%s is off the canvas", s.ID)
		}
		if len(s.Groups) < 2 {
			continue
		}
		p := shapes[s.Groups[1]]
		if p == nil || s.X < p.X || s.Y < p.Y || s.X+s.W > p.X+p.W || s.Y+s.H > p.Y+p.H {
			t.Errorf("%s is not inside %s", s.ID, s.Groups[1])
		}
	}
	for i, a := range comps {
		for _, b := range comps[i+1:] {
			if a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H {
				t.Errorf("%s overlaps %s", a.ID, b.ID)
			}
		}
	}
	for _, a := range l.Arrows {
		for i := 1; i < len(a.Points); i++ {
			p, q := a.Points[i-1], a.Points[i]
			if p[0] != q[0] && p[1] != q[1] {
				t.Errorf("%s: segment %v-%v is not straight", a.ID, p, q)
			}
			for _, c := range comps {
				if min(p[0], q[0]) < c.X+c.W && max(p[0], q[0]) > c.X && min(p[1], q[1]) < c.Y+c.H && max(p[1], q[1]) > c.Y {
					t.Errorf("%s crosses %s", a.ID, c.ID)
				}
			}
		}
	}
}

func TestDiagramPlacement(t *testing.T) {
	checkPlacement(t, build(t, diagramMap(), DiagramOptions{}))
	// Tall enough for several columns, with edges between them and from
	// another StackInstance into a later column.
	m := diagramMap()
	many := map[string][]ModuleResource{}
	for _, n := range strings.Fields("a b c d e f") {
		unit := "dev/gcp/" + n
		c := &MapComponent{Name: n, Units: []string{unit}, Package: "p", DependsOn: []string{"vpc"},
			External: []MapExternal{{Stack: "global-gcp", Unit: "global/gcp/folders", Order: true, Status: "pinned-external"}}}
		m.Stacks[0].Components = append(m.Stacks[0].Components, c)
		for i := range 40 {
			many[unit] = append(many[unit], ModuleResource{Address: "google_x.r" + strings.Repeat("i", i)})
		}
	}
	d := build(t, m, DiagramOptions{Modules: many})
	cols := map[int]bool{}
	for _, s := range layoutDiagram(d).Shapes {
		if s.Data["kind"] == "component" && s.Data["stack"] == "dev-gcp" {
			cols[s.X] = true
		}
	}
	if len(cols) < 2 {
		t.Fatalf("%d columns: the case does not wrap", len(cols))
	}
	checkPlacement(t, d)
}

func TestDiagramFlags(t *testing.T) {
	m := diagramMap()
	m.Stacks[0].Components[2].DependsOn = []string{"gke"} // vpc back to gke
	l := &Ledger{Rows: []*LedgerRow{
		{Address: "google_compute_network.n", State: "dev/gcp/vpc", Disposition: DispConverted, To: []LedgerTarget{{Kind: "ComputeNetwork", Name: "n"}, {Kind: "ComputeRoute", Name: "r"}}},
		{Address: "google_x.gap", State: "dev/gcp/vpc", Disposition: DispGap},
		{Address: "google_compute_route.r", Stack: "dev-gcp", Component: "dns", Disposition: DispConverted, To: []LedgerTarget{{Kind: "ComputeRoute", Name: "r"}}},
	}}
	d := build(t, m, DiagramOptions{Ledger: l, Modules: map[string][]ModuleResource{"dev/gcp/vpc": {{Address: "google_unused.x"}}, "dev/gcp/gke": {{Address: "google_container_cluster.c"}, {Address: "module.x (remote, not read)", Unread: true}}}})
	got := map[string]*DiagramComponent{}
	for _, c := range d.Stacks[0].Instances[0].Components {
		got[c.Name] = c
	}
	if want := []string{FlagCycle, FlagShared, FlagSplit, FlagUnmapped}; !slices.Equal(got["vpc"].Flags, want) {
		t.Errorf("vpc flags %v, want %v", got["vpc"].Flags, want)
	}
	if !slices.Contains(got["gke"].Flags, FlagCycle) || slices.Contains(got["dns"].Flags, FlagCycle) {
		t.Errorf("cycle flags: gke %v, dns %v", got["gke"].Flags, got["dns"].Flags)
	}
	// The ledger's rows win over the module's blocks.
	if len(got["vpc"].Resources) != 2 || got["vpc"].Resources[0].From != "ledger" {
		t.Errorf("vpc resources: %+v", got["vpc"].Resources)
	}
	if r := got["gke"].Resources; len(r) != 2 || r[0].From != "module" || r[1].From != "unread" {
		t.Errorf("gke resources: %+v", r)
	}
	svg := string(d.SVG())
	for _, s := range []string{"! cycle, shared, split, unmapped", "google_x.gap  [ledger]  ! unmapped", "Package net-vpc · import-only"} {
		if !strings.Contains(svg, s) {
			t.Errorf("the SVG does not say %q", s)
		}
	}
	// A row of no Component is named, and the rest is still drawn.
	l.Rows = append(l.Rows, &LedgerRow{Address: "google_x.lost", State: "nowhere"})
	d = build(t, m, DiagramOptions{Ledger: l})
	if !slices.ContainsFunc(d.Findings, func(f string) bool { return strings.Contains(f, "google_x.lost") }) {
		t.Errorf("a ledger row of no Component was dropped: %v", d.Findings)
	}
	if !strings.Contains(string(d.SVG()), "google_x.gap  [ledger]  ! unmapped") {
		t.Error("the other rows were not drawn")
	}
}

func TestDiagramPackageStatus(t *testing.T) {
	m := diagramMap()
	o := &PackageOverride{Component: "vpc"}
	o.Use.Name, o.Use.Version, o.Use.Status = "net-vpc", "1.2.0", StatusQualified
	m.Overrides = []MapOverride{{Package: o}}
	m.Apply()
	if !strings.Contains(string(build(t, m, DiagramOptions{}).SVG()), "Package net-vpc@1.2.0 · qualified") {
		t.Error("a qualified Package is not drawn as one")
	}
	m.Stacks[0].Components[2].PackageStatus = "proven"
	if _, err := BuildDiagram(m, DiagramOptions{}); err == nil {
		t.Error("an unknown packageStatus was drawn")
	}
}

// One StackTemplate, a StackInstance per environment, the same Component
// names in each: every box keeps its own ID and its own edges.
func TestDiagramInstancePerEnvironment(t *testing.T) {
	m := diagramMap()
	prod := *diagramMap().Stacks[0]
	prod.Environment = "prod"
	for _, c := range prod.Components {
		c.Units = []string{"prod/gcp/" + c.Name}
	}
	one := map[string]bool{}
	for _, b := range diagramIDs(build(t, m, DiagramOptions{})) {
		one[b] = true
	}
	m.Stacks = append(m.Stacks, &prod)
	d := build(t, m, DiagramOptions{})
	// A second environment changes no ID the first one had.
	two := diagramIDs(d)
	for id := range one {
		if !slices.Contains(two, id) {
			t.Errorf("%s changed when the template gained a second environment", id)
		}
	}
	if len(d.Stacks) != 2 || len(d.Stacks[0].Instances) != 2 {
		t.Fatalf("want one template with two instances: %+v", d.Stacks)
	}
	if id := d.Stacks[0].Instances[1].Components[0].ID; id != "component:dev-gcp@prod/dns" {
		t.Errorf("prod Component ID %s", id)
	}
	if len(d.Edges) != 6 || len(d.Findings) != 0 {
		t.Errorf("%d edges, findings %v", len(d.Edges), d.Findings)
	}
	checkPlacement(t, d)
}

// diagramIDs lists every Component and edge ID.
func diagramIDs(d *Diagram) []string {
	var out []string
	for _, in := range allInstances(d) {
		for _, c := range in.Components {
			out = append(out, c.ID)
		}
	}
	for _, e := range d.Edges {
		out = append(out, e.ID)
	}
	return out
}

// A clash of short names lengthens only the edges that clash.
func TestDiagramEdgeNameClash(t *testing.T) {
	var edges []*DiagramEdge
	for i := range 2000 { // enough for 4 hex digits to clash
		edges = append(edges, &DiagramEdge{ID: fmt.Sprintf("edge:%d", i)})
	}
	nameEdges(edges)
	seen := map[string]bool{}
	short := map[string]int{}
	for _, e := range edges {
		sum := sha256.Sum256([]byte(e.ID))
		short[hex.EncodeToString(sum[:])[:4]]++
	}
	clashes := 0
	for _, e := range edges {
		if seen[e.Name] {
			t.Fatalf("%s is named twice", e.Name)
		}
		seen[e.Name] = true
		sum := sha256.Sum256([]byte(e.ID))
		if short[hex.EncodeToString(sum[:])[:4]] > 1 {
			clashes++
		} else if len(e.Name) != len("e-0000") {
			t.Errorf("%s clashes with nothing and is named %s", e.ID, e.Name)
		}
	}
	if clashes == 0 {
		t.Fatal("no clash: the case tests nothing")
	}
}

// Every label inside a box is bound to it (containerId), one per box, so an
// edited diagram says which box a changed text belongs to.
func TestDiagramBoundLabels(t *testing.T) {
	d := build(t, diagramMap(), DiagramOptions{Modules: map[string][]ModuleResource{"dev/gcp/vpc": {{Address: "google_compute_network.n"}}}})
	var scene struct {
		Elements []struct {
			ID            string  `json:"id"`
			Type          string  `json:"type"`
			Text          string  `json:"text"`
			ContainerID   *string `json:"containerId"`
			BoundElements []struct {
				ID   string `json:"id"`
				Type string `json:"type"`
			} `json:"boundElements"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(excalidraw(t, d), &scene); err != nil {
		t.Fatal(err)
	}
	bound := map[string]string{} // box ID -> its text
	listed := map[string]string{}
	for _, e := range scene.Elements {
		for _, b := range e.BoundElements {
			if b.Type == "text" {
				if listed[b.ID] != "" {
					t.Errorf("%s is bound to two boxes", b.ID)
				}
				listed[b.ID] = e.ID
			}
		}
	}
	for _, e := range scene.Elements {
		if e.Type != "text" || e.ContainerID == nil {
			continue
		}
		if listed[e.ID] != *e.ContainerID {
			t.Errorf("%s says it is in %s, which lists %q", e.ID, *e.ContainerID, listed[e.ID])
		}
		bound[*e.ContainerID] = e.Text
	}
	if len(bound) != len(listed) {
		t.Errorf("%d bound texts, %d listed", len(bound), len(listed))
	}
	for _, e := range scene.Elements {
		if e.Type == "rectangle" && bound[e.ID] == "" {
			t.Errorf("%s has no bound label", e.ID)
		}
	}
	for id, want := range map[string]string{
		"component:dev-gcp@dev/vpc":                         "vpc\nPackage net-vpc · import-only",
		"resource:dev-gcp@dev/vpc/google_compute_network.n": "google_compute_network.n",
		"template:dev-gcp":                                  "StackTemplate dev-gcp",
		"instance:dev-gcp/dev":                              "StackInstance dev-gcp · env dev",
	} {
		if !strings.HasPrefix(bound[id], want) {
			t.Errorf("%s: bound text %q, want %q", id, bound[id], want)
		}
	}
}

func diagramState(t *testing.T, resources string) *State {
	t.Helper()
	s, err := ParseState([]byte(`{"version":4,"terraform_version":"1.9.0","resources":[` + resources + `]}`))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// State, then the ledger, then the module's blocks; each resource says which.
func TestDiagramLayers(t *testing.T) {
	st := diagramState(t, `
	 {"mode":"managed","type":"google_compute_network","name":"n","provider":"provider[\"registry.terraform.io/hashicorp/google\"]",
	  "instances":[{"attributes":{"id":"projects/p/global/networks/n"}}]},
	 {"mode":"data","type":"google_project","name":"p","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"id":"projects/p"}}]},
	 {"mode":"managed","type":"random_x","name":"s","provider":"provider[\"registry.terraform.io/hashicorp/random\"]",
	  "instances":[{"index_key":"a","attributes":{"id":"hunter2"},"sensitive_attributes":[[{"type":"get_attr","value":"id"}]]}]}`)
	l := &Ledger{Rows: []*LedgerRow{
		{Address: "google_compute_network.n", State: "dev/gcp/vpc", Disposition: DispGap},
		{Address: "google_x.stale", State: "dev/gcp/vpc", Disposition: DispConverted},
		{Address: "google_dns_managed_zone.z", State: "dev/gcp/dns", Disposition: DispConverted},
	}}
	mods := map[string][]ModuleResource{}
	for _, u := range []string{"dev/gcp/vpc", "dev/gcp/dns", "dev/gcp/gke"} {
		mods[u] = []ModuleResource{{Address: "google_declared.x"}}
	}
	d := build(t, diagramMap(), DiagramOptions{States: map[string]*State{"dev/gcp/vpc": st}, Ledger: l, Modules: mods})
	got := map[string]*DiagramComponent{}
	for _, c := range d.Stacks[0].Instances[0].Components {
		got[c.Name] = c
	}
	var vpc []string
	for _, r := range got["vpc"].Resources {
		vpc = append(vpc, fmt.Sprintf("%s|%s|%s|%s", r.Address, r.From, r.LiveID, strings.Join(r.Flags, ",")))
	}
	want := []string{
		"google_compute_network.n|state|projects/p/global/networks/n|unmapped",
		`random_x.s["a"]|state||`,
	}
	if !slices.Equal(vpc, want) {
		t.Errorf("vpc: %q, want %q", vpc, want)
	}
	if r := got["dns"].Resources; len(r) != 1 || r[0].From != "ledger" {
		t.Errorf("dns: %+v", r)
	}
	if r := got["gke"].Resources; len(r) != 1 || r[0].From != "module" {
		t.Errorf("gke: %+v", r)
	}
	svg := string(d.SVG())
	for _, s := range []string{"projects/p/global/networks/n", "[state]", "[ledger]", "[module]"} {
		if !strings.Contains(svg, s) {
			t.Errorf("the SVG does not say %q", s)
		}
	}
	if strings.Contains(svg, "hunter2") {
		t.Error("a sensitive ID was drawn")
	}
}

// A Component of two units takes each unit's best layer.
func TestDiagramLayersPerUnit(t *testing.T) {
	m := diagramMap()
	m.Stacks[1].Components[0].Units = []string{"global/a", "global/b"}
	m.Stacks[0].Components[0].External = nil
	st := diagramState(t, `{"mode":"managed","type":"x","name":"a","instances":[{"attributes":{"id":"1"}}]}`)
	d := build(t, m, DiagramOptions{States: map[string]*State{"global/a": st},
		Modules: map[string][]ModuleResource{"global/a": {{Address: "x.declared"}}, "global/b": {{Address: "x.b"}}}})
	var got []string
	for _, r := range d.Stacks[1].Instances[0].Components[0].Resources {
		got = append(got, r.Address+" "+r.From)
	}
	want := []string{"global/a: x.a state", "global/b: x.b module"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	// A ledger row that names no unit hides no other unit's module.
	d = build(t, m, DiagramOptions{States: map[string]*State{"global/a": st},
		Ledger:  &Ledger{Rows: []*LedgerRow{{Address: "x.a", State: "default.tfstate", Stack: "global-gcp", Component: "folders", Disposition: DispGap}}},
		Modules: map[string][]ModuleResource{"global/b": {{Address: "x.b"}}}})
	got = nil
	for _, r := range d.Stacks[1].Instances[0].Components[0].Resources {
		got = append(got, r.Address+" "+r.From)
	}
	if !slices.Equal(got, want) {
		t.Errorf("with a row of no unit: %q, want %q", got, want)
	}
}

// The header counts the edges that are drawn leaving a StackInstance.
func TestDiagramLeavingCount(t *testing.T) {
	m := diagramMap()
	m.Stacks[0].Components[1].External = []MapExternal{{Input: "i", Stack: "dev-gcp", Unit: "dev/gcp/vpc", Output: "o"}}
	if !strings.Contains(string(build(t, m, DiagramOptions{}).SVG()), ", 1 edges leaving a StackInstance") {
		t.Error("an external read inside one StackInstance is counted as leaving")
	}
}

// Local, remote, mapped and nested modules.
func TestModuleResources(t *testing.T) {
	root := t.TempDir()
	write := func(path, body string) {
		t.Helper()
		p := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("mods/local/main.tf", `resource "x" "a" {}
data "x" "d" {}
module "kid" { source = "./kid" }
module "far" { source = "git::https://example.com/far.git" }
`)
	write("mods/local/kid/main.tf", `resource "x" "k" {}`)
	write("checkout/modules/net/main.tf", `resource "x" "remote" {}`)
	units := []*TGUnit{
		{Rel: "local", Dir: filepath.Join(root, "units", "local"), Source: "../../mods/local"},
		{Rel: "remote", Dir: filepath.Join(root, "units", "remote"), Source: "git::https://example.com/org/repo.git//modules/net?ref=v1"},
		{Rel: "unmapped", Dir: filepath.Join(root, "units", "unmapped"), Source: "git::https://example.com/other.git//m"},
	}
	got := ModuleResources(units, map[string]string{"https://example.com/org/repo.git": filepath.Join(root, "checkout")})
	want := map[string][]ModuleResource{
		"local":    {{Address: "module.far (remote, not read)", Unread: true}, {Address: "module.kid.x.k"}, {Address: "x.a"}},
		"remote":   {{Address: "x.remote"}},
		"unmapped": {{Address: "(remote module, not read)", Unread: true}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// An unknown packageStatus is refused where the map is read or applied.
func TestMapPackageStatusChecked(t *testing.T) {
	p := filepath.Join(t.TempDir(), "map.yaml")
	for _, body := range []string{
		"estate: e\nstacks:\n- name: s\n  environment: e\n  components:\n  - {name: c, package: p, packageStatus: proven, units: [u]}\n",
		"estate: e\noverrides:\n- package:\n    component: c\n    use: {name: p, status: proven}\n",
	} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadMap(p); err == nil || !strings.Contains(err.Error(), "proven") {
			t.Errorf("ReadMap accepted it: %v", err)
		}
	}
	m := diagramMap()
	o := &PackageOverride{Component: "vpc"}
	o.Use.Name, o.Use.Status = "other", "proven"
	m.Overrides = []MapOverride{{Package: o}}
	m.Apply()
	if len(m.Findings) != 1 || m.Stacks[0].Components[2].Package != "net-vpc" {
		t.Errorf("Apply took it: %+v", m.Findings)
	}
}

// tf-infra's real tree, when it is checked out beside this repository.
func TestDiagramOnTfInfra(t *testing.T) {
	dir := tfInfraTree(t)
	units, err := ReadEstate(dir, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("tf-infra", units, dir)
	if err != nil {
		t.Fatal(err)
	}
	d := build(t, m, DiagramOptions{Modules: ModuleResources(units, nil)})
	checkPlacement(t, d)
}
