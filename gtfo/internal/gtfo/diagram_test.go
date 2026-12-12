// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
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
	for _, id := range []string{"template:dev-gcp", "instance:dev-gcp/dev", "component:dev-gcp/gke", "component:global-gcp/folders"} {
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
	many := map[string][]string{}
	for _, n := range strings.Fields("a b c d e f") {
		unit := "dev/gcp/" + n
		c := &MapComponent{Name: n, Units: []string{unit}, Package: "p", DependsOn: []string{"vpc"},
			External: []MapExternal{{Stack: "global-gcp", Unit: "global/gcp/folders", Order: true, Status: "pinned-external"}}}
		m.Stacks[0].Components = append(m.Stacks[0].Components, c)
		for i := range 40 {
			many[unit] = append(many[unit], "google_x.r"+strings.Repeat("i", i))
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
	d := build(t, m, DiagramOptions{Ledger: l, Modules: map[string][]string{"dev/gcp/vpc": {"google_unused.x"}, "dev/gcp/gke": {"google_container_cluster.c", "module.x (remote, not read)"}}})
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
	for _, s := range []string{"! cycle, shared, split, unmapped", "google_x.gap  ! unmapped", "Package net-vpc · import-only"} {
		if !strings.Contains(svg, s) {
			t.Errorf("the SVG does not say %q", s)
		}
	}
	l.Rows = append(l.Rows, &LedgerRow{Address: "google_x.lost", State: "nowhere"})
	if _, err := BuildDiagram(m, DiagramOptions{Ledger: l}); err == nil {
		t.Error("a ledger row of no Component was dropped")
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
	m.Stacks = append(m.Stacks, &prod)
	d := build(t, m, DiagramOptions{})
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
	d := build(t, m, DiagramOptions{Modules: ModuleResources(units)})
	checkPlacement(t, d)
}
