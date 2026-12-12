// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The structure diagram is a view of import/map.yaml (BND-472): the map is
// the source of truth, and the same map, ledger and modules always give the
// same diagram. Every box and edge has an ID and a short name, so a person
// can point at one and their agent can find it, and a later step can turn
// an edited diagram back into map overrides.
//
// Diagram is that view as data; Layout places it, and the Excalidraw and
// SVG writers draw the same placement.
type Diagram struct {
	Estate string          `json:"estate"`
	Stacks []*DiagramStack `json:"stacks"`
	Edges  []*DiagramEdge  `json:"edges"`
	// Findings are the map's own, and the flags that belong to no one box.
	Findings []string `json:"findings,omitempty"`
}

// DiagramStack is one StackTemplate and its StackInstances.
type DiagramStack struct {
	ID        string             `json:"id"`
	Name      string             `json:"name"`
	Instances []*DiagramInstance `json:"instances"`
}

// DiagramInstance is a StackInstance, one per environment.
type DiagramInstance struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Environment string              `json:"environment"`
	Components  []*DiagramComponent `json:"components"`
}

// DiagramComponent is one Component with what the map and the ledger say
// about it.
type DiagramComponent struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Stack          string   `json:"stack"`
	Units          []string `json:"units"`
	Package        string   `json:"package"`
	PackageVersion string   `json:"packageVersion,omitempty"`
	// Status is import-only until a fresh-instance render qualifies the
	// Package.
	Status    string             `json:"status"`
	Flags     []string           `json:"flags,omitempty"`
	Resources []*DiagramResource `json:"resources,omitempty"`
}

// DiagramResource is one Terraform resource of a Component: an instance
// from the ledger, or a block declared in its module when there is none.
type DiagramResource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	// From is "ledger", "module", or "unread": a line saying a module was
	// not read, which is no resource.
	From  string   `json:"from"`
	Flags []string `json:"flags,omitempty"`
}

// DiagramEdge points from the producer to the consumer. Kind is wired (a
// reference), ordered, or pinned-external (a literal that leaves the
// StackInstance).
type DiagramEdge struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	From  string   `json:"from"` // producer component ID
	To    string   `json:"to"`   // consumer component ID
	Kind  string   `json:"kind"`
	Wires []string `json:"wires,omitempty"` // "output -> input"
	Flags []string `json:"flags,omitempty"`
}

// Package statuses.
const (
	StatusImportOnly = "import-only"
	StatusQualified  = "qualified"
)

// Flags.
const (
	FlagUnmapped = "unmapped"
	FlagSplit    = "split"
	FlagShared   = "shared"
	FlagCycle    = "cycle"
)

// DiagramOptions adds what the map does not hold.
type DiagramOptions struct {
	// Ledger are the accounting rows, placed on Components by each row's
	// state (a unit path) or its Stack and Component.
	Ledger *Ledger
	// Modules are the declared resource addresses of a unit, used for a
	// Component the ledger says nothing about.
	Modules map[string][]string
}

// BuildDiagram makes the view of a map.
func BuildDiagram(m *StructureMap, opt DiagramOptions) (*Diagram, error) {
	d := &Diagram{Estate: m.Estate}
	stacks := append([]*MapStack(nil), m.Stacks...)
	sort.SliceStable(stacks, func(i, j int) bool {
		if stacks[i].Name != stacks[j].Name {
			return stacks[i].Name < stacks[j].Name
		}
		return stacks[i].Environment < stacks[j].Environment
	})
	byStack := map[string]*DiagramStack{}
	comps := map[string]*DiagramComponent{} // by ID
	mapped := map[string]*MapComponent{}
	unitComp := map[string]*DiagramComponent{}
	// A StackTemplate with several StackInstances names its Components by
	// environment too, so each box keeps its own ID.
	instances := map[string]int{}
	for _, s := range stacks {
		instances[s.Name]++
	}
	seenInstance := map[string]bool{}
	for _, s := range stacks {
		key := s.Name
		if instances[s.Name] > 1 {
			key += "@" + s.Environment
		}
		if seenInstance[s.Name+"@"+s.Environment] {
			return nil, fmt.Errorf("the map has stack %s twice for environment %s", s.Name, s.Environment)
		}
		seenInstance[s.Name+"@"+s.Environment] = true
		ds := byStack[s.Name]
		if ds == nil {
			ds = &DiagramStack{ID: "template:" + s.Name, Name: s.Name}
			byStack[s.Name] = ds
			d.Stacks = append(d.Stacks, ds)
		}
		in := &DiagramInstance{ID: "instance:" + s.Name + "/" + s.Environment, Name: s.Name, Environment: s.Environment}
		ds.Instances = append(ds.Instances, in)
		mc := append([]*MapComponent(nil), s.Components...)
		sort.SliceStable(mc, func(i, j int) bool { return mc[i].Name < mc[j].Name })
		for _, c := range mc {
			id := "component:" + key + "/" + c.Name
			if comps[id] != nil {
				return nil, fmt.Errorf("the map has two Components %s/%s", s.Name, c.Name)
			}
			dc := &DiagramComponent{ID: id, Name: c.Name, Stack: s.Name, Units: append([]string(nil), c.Units...),
				Package: c.Package, PackageVersion: c.PackageVersion, Status: StatusImportOnly}
			sort.Strings(dc.Units)
			if c.PackageStatus != "" {
				if c.PackageStatus != StatusImportOnly && c.PackageStatus != StatusQualified {
					return nil, fmt.Errorf("%s/%s: packageStatus %q is neither %s nor %s", s.Name, c.Name, c.PackageStatus, StatusImportOnly, StatusQualified)
				}
				dc.Status = c.PackageStatus
			}
			comps[id], mapped[id] = dc, c
			for _, u := range c.Units {
				unitComp[u] = dc
			}
			in.Components = append(in.Components, dc)
		}
	}
	for _, f := range m.Findings {
		if c := unitComp[f.Source]; c != nil {
			c.Flags = appendUnique(c.Flags, f.Type)
		}
		d.Findings = append(d.Findings, f.Source+": "+f.Reason)
	}

	// Edges: one per producer, consumer and kind, with every wire on it.
	edges := map[string]*DiagramEdge{}
	edge := func(from, to, kind, wire string) {
		id := "edge:" + strings.TrimPrefix(from, "component:") + ">" + strings.TrimPrefix(to, "component:") + ":" + kind
		e := edges[id]
		if e == nil {
			e = &DiagramEdge{ID: id, From: from, To: to, Kind: kind}
			edges[id] = e
		}
		if wire != "" {
			e.Wires = appendUnique(e.Wires, wire)
		}
	}
	// sibling is the ID of a Component of the same StackInstance.
	sibling := func(c *DiagramComponent, name string) string {
		return strings.TrimSuffix(c.ID, c.Name) + name
	}
	for _, in := range allInstances(d) {
		for _, dc := range in.Components {
			c := mapped[dc.ID]
			wired := map[string]bool{}
			for _, w := range c.Wires {
				from := sibling(dc, w.Component)
				if comps[from] == nil {
					d.Findings = append(d.Findings, fmt.Sprintf("%s/%s: input %s reads %s, which is no Component of the stack", dc.Stack, dc.Name, w.Input, w.Component))
					continue
				}
				wired[w.Component] = true
				edge(from, dc.ID, "wired", w.Output+" -> "+w.Input)
			}
			for _, n := range c.DependsOn {
				from := sibling(dc, n)
				if comps[from] == nil {
					d.Findings = append(d.Findings, fmt.Sprintf("%s/%s: depends on %s, which is no Component of the stack", dc.Stack, dc.Name, n))
				} else if !wired[n] {
					edge(from, dc.ID, "ordered", "")
				}
			}
			for _, e := range c.External {
				p := unitComp[e.Unit]
				if p == nil {
					d.Findings = append(d.Findings, fmt.Sprintf("%s/%s: reads unit %s, which no Component holds", dc.Stack, dc.Name, e.Unit))
					continue
				}
				wire := ""
				if !e.Order {
					wire = e.Output + " -> " + e.Input
				}
				edge(p.ID, dc.ID, "pinned-external", wire)
			}
		}
	}
	for _, e := range edges {
		sort.Strings(e.Wires)
		d.Edges = append(d.Edges, e)
	}
	sort.Slice(d.Edges, func(i, j int) bool { return d.Edges[i].ID < d.Edges[j].ID })
	nameEdges(d.Edges)
	flagCycles(d, comps)

	if err := addResources(d, comps, unitComp, opt); err != nil {
		return nil, err
	}
	for _, c := range comps {
		sort.Strings(c.Flags)
	}
	return d, nil
}

func allInstances(d *Diagram) []*DiagramInstance {
	var out []*DiagramInstance
	for _, s := range d.Stacks {
		out = append(out, s.Instances...)
	}
	return out
}

// nameEdges gives each edge a short name from its ID, so it keeps the name
// however the rest of the map is regrouped. A clash takes more digits.
func nameEdges(edges []*DiagramEdge) {
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	for n := 4; ; n++ {
		seen := map[string]bool{}
		clash := false
		for _, e := range edges {
			e.Name = "e-" + sum(e.ID)[:n]
			clash = clash || seen[e.Name]
			seen[e.Name] = true
		}
		if !clash {
			return
		}
	}
}

// flagCycles marks every Component and edge on a dependency cycle (the
// strongly connected components, stacks and external edges included).
func flagCycles(d *Diagram, comps map[string]*DiagramComponent) {
	next := map[string][]string{}
	for _, e := range d.Edges {
		next[e.From] = append(next[e.From], e.To)
	}
	ids := make([]string, 0, len(comps))
	for id := range comps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	index, low := map[string]int{}, map[string]int{}
	on := map[string]bool{}
	group := map[string]int{}
	var stack []string
	groups := 0
	var visit func(string)
	visit = func(v string) {
		index[v], low[v] = len(index)+1, len(index)+1
		stack = append(stack, v)
		on[v] = true
		for _, w := range next[v] {
			if index[w] == 0 {
				visit(w)
				low[v] = min(low[v], low[w])
			} else if on[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		i := len(stack) - 1
		for stack[i] != v {
			i--
		}
		members := stack[i:]
		stack = stack[:i]
		for _, w := range members {
			on[w] = false
		}
		if len(members) > 1 {
			groups++
			for _, w := range members {
				group[w] = groups
				comps[w].Flags = appendUnique(comps[w].Flags, FlagCycle)
			}
		}
	}
	for _, v := range ids {
		if index[v] == 0 {
			visit(v)
		}
	}
	for _, e := range d.Edges {
		if group[e.From] != 0 && group[e.From] == group[e.To] {
			e.Flags = appendUnique(e.Flags, FlagCycle)
		}
	}
}

// addResources puts each Component's resources in it: the ledger's rows,
// else the blocks its units' modules declare.
func addResources(d *Diagram, comps map[string]*DiagramComponent, unitComp map[string]*DiagramComponent, opt DiagramOptions) error {
	if opt.Ledger != nil {
		owners := map[string]map[string]bool{} // destination -> Components
		dest := func(t LedgerTarget) string {
			if t.Chart != "" {
				return t.Chart + "/" + t.ID
			}
			return t.Kind + "/" + t.Name
		}
		rowComp := make([]*DiagramComponent, len(opt.Ledger.Rows))
		for i, r := range opt.Ledger.Rows {
			c := unitComp[r.State]
			if c == nil {
				c = comps["component:"+r.Stack+"/"+r.Component]
			}
			if c == nil {
				return fmt.Errorf("ledger row %s (state %q) belongs to no Component of the map; name its unit with --ledger UNIT=FILE", r.Address, r.State)
			}
			rowComp[i] = c
			for _, t := range r.To {
				if owners[dest(t)] == nil {
					owners[dest(t)] = map[string]bool{}
				}
				owners[dest(t)][c.ID] = true
			}
		}
		for i, r := range opt.Ledger.Rows {
			c := rowComp[i]
			res := &DiagramResource{Address: r.Address, From: "ledger"}
			if r.Deposed != "" {
				res.Address += " (deposed " + r.Deposed + ")"
			}
			if len(c.Units) > 1 && r.State != "" {
				res.Address = r.State + ": " + res.Address
			}
			switch r.Disposition {
			case DispGap, DispUnaccounted, "":
				res.Flags = append(res.Flags, FlagUnmapped)
			}
			if len(r.To) > 1 {
				res.Flags = append(res.Flags, FlagSplit)
			}
			for _, t := range r.To {
				if len(owners[dest(t)]) > 1 {
					res.Flags = appendUnique(res.Flags, FlagShared)
				}
			}
			for _, f := range res.Flags {
				c.Flags = appendUnique(c.Flags, f)
			}
			c.Resources = append(c.Resources, res)
		}
	}
	fromLedger := map[string]bool{}
	for id, c := range comps {
		fromLedger[id] = len(c.Resources) > 0
	}
	for _, in := range allInstances(d) {
		for _, c := range in.Components {
			if !fromLedger[c.ID] {
				for _, u := range c.Units {
					for _, a := range opt.Modules[u] {
						if len(c.Units) > 1 {
							a = u + ": " + a
						}
						from := "module"
						if strings.HasSuffix(a, "not read)") {
							from = "unread"
						}
						c.Resources = append(c.Resources, &DiagramResource{Address: a, From: from})
					}
				}
			}
			sort.SliceStable(c.Resources, func(i, j int) bool { return c.Resources[i].Address < c.Resources[j].Address })
			for _, r := range c.Resources {
				r.ID = "resource:" + strings.TrimPrefix(c.ID, "component:") + "/" + r.Address
				r.Name = r.Address
			}
		}
	}
	return nil
}

// ModuleResources reads, for each unit of an estate, the resource blocks
// its module declares: the unit's local module source (or its own
// directory), local child modules included. A module that is not in the
// checkout is named as one line, never guessed.
func ModuleResources(units []*TGUnit) map[string][]string {
	out := map[string][]string{}
	for _, u := range units {
		dir := u.Dir
		if u.Source != "" {
			dir = u.Source
			if !filepath.IsAbs(dir) && (strings.HasPrefix(dir, ".") || strings.HasPrefix(dir, "/")) {
				dir = filepath.Join(u.Dir, dir)
			}
			if !filepath.IsAbs(dir) {
				out[u.Rel] = []string{"(remote module, not read)"}
				continue
			}
			dir = filepath.Clean(dir)
		}
		mod, err := ReadModule(dir)
		if err != nil {
			out[u.Rel] = []string{"(module not read)"}
			continue
		}
		var walk func(m *Module, prefix string)
		walk = func(m *Module, prefix string) {
			for _, r := range m.Resources {
				if r.Mode != "data" {
					out[u.Rel] = append(out[u.Rel], prefix+r.Address())
				}
			}
			for _, c := range m.Calls {
				if child := m.Children[c.Name]; child != nil {
					walk(child, prefix+"module."+c.Name+".")
				} else {
					out[u.Rel] = append(out[u.Rel], prefix+"module."+c.Name+" (remote, not read)")
				}
			}
		}
		walk(mod, "")
		sort.Strings(out[u.Rel])
	}
	return out
}

// ReadLedger adds a ledger.json to l. With a unit, every row is that
// unit's state (a ledger written by `gtfo state` names its state file).
func ReadLedger(l *Ledger, path, unit string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var in Ledger
	if err := json.Unmarshal(b, &in); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if unit != "" {
		for _, r := range in.Rows {
			r.State, r.Stack, r.Component = unit, "", ""
		}
	}
	l.Merge(&in)
	return nil
}
