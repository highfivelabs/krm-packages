// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// The structure diagram is a view of import/map.yaml (BND-472): the map is
// the source of truth, and the same map, states, ledger and modules always
// give the same diagram. Every box and edge has an ID and a short name, so a person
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

// DiagramInstance is a StackInstance in an environment.
type DiagramInstance struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Environment string              `json:"environment"`
	Labels      map[string]string   `json:"labels,omitempty"`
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
	Status string   `json:"status"`
	Flags  []string `json:"flags,omitempty"`
	// StateUnits are the units whose resources were read from their state.
	StateUnits []string           `json:"stateUnits,omitempty"`
	Resources  []*DiagramResource `json:"resources,omitempty"`
}

// DiagramResource is one Terraform resource of a Component: an instance in
// a unit's state or in the ledger, or a block declared in its module when
// there is neither.
type DiagramResource struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	// From is "state", "ledger", "module", or "unread": a line saying a
	// module was not read, which is no resource.
	From string `json:"from"`
	// LiveID is the state's id attribute, the live resource's; empty when
	// the state marks it sensitive, or the resource is not from a state.
	LiveID string   `json:"liveId,omitempty"`
	Flags  []string `json:"flags,omitempty"`
}

// DiagramEdge points from the producer to the consumer. Kind is wired (a
// reference), ordered, or pinned-external (a literal that leaves the
// StackInstance).
type DiagramEdge struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	From       string   `json:"from"` // producer component ID
	To         string   `json:"to"`   // consumer component ID
	Kind       string   `json:"kind"`
	Mechanisms []string `json:"mechanisms,omitempty"`
	Wires      []string `json:"wires,omitempty"` // "output -> input"
	Flags      []string `json:"flags,omitempty"`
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

// DiagramOptions adds what the map does not hold. For each unit, its state
// is preferred, then the ledger's rows, then its module's blocks.
type DiagramOptions struct {
	// States are the units' states, by unit path.
	States map[string]*State
	// Ledger are the accounting rows, placed on Components by each row's
	// state (a unit path) or its Stack and Component. They also flag the
	// resources a state lists.
	Ledger *Ledger
	// Modules are the resources a unit's module declares.
	Modules map[string][]ModuleResource
}

// ModuleResource is one resource block a unit's module declares, or, when
// Unread, a line saying which module was not read.
type ModuleResource struct {
	Address string
	Unread  bool
}

// BuildDiagram makes the view of a map.
func BuildDiagram(m *StructureMap, opt DiagramOptions) (*Diagram, error) {
	d := &Diagram{Estate: m.Estate}
	stacks := append([]*MapStack(nil), m.Stacks...)
	sort.SliceStable(stacks, func(i, j int) bool {
		if stacks[i].Name != stacks[j].Name {
			return stacks[i].Name < stacks[j].Name
		}
		return stacks[i].instanceKey() < stacks[j].instanceKey()
	})
	byStack := map[string]*DiagramStack{}
	comps := map[string]*DiagramComponent{} // by ID
	mapped := map[string]*MapComponent{}
	unitComp := map[string]*DiagramComponent{}
	named := map[string]string{}      // stack@env/name -> ID
	instanceOf := map[string]string{} // ID -> stack@env/
	// A Component's ID always names its environment, so it does not change
	// when its StackTemplate gains another StackInstance.
	seenInstance := map[string]bool{}
	for _, s := range stacks {
		if seenInstance[s.instanceScope()] {
			return nil, fmt.Errorf("the map has StackInstance %s twice for environment %s", s.instanceName(), s.Environment)
		}
		seenInstance[s.instanceScope()] = true
		ds := byStack[s.Name]
		if ds == nil {
			ds = &DiagramStack{ID: "template:" + s.Name, Name: s.Name}
			byStack[s.Name] = ds
			d.Stacks = append(d.Stacks, ds)
		}
		id := "instance:" + s.Name + "/" + s.Environment
		if s.Instance != "" {
			id += "/" + s.Instance
		}
		in := &DiagramInstance{ID: id, Name: s.instanceName(), Environment: s.Environment, Labels: s.Labels}
		ds.Instances = append(ds.Instances, in)
		mc := append([]*MapComponent(nil), s.Components...)
		sort.SliceStable(mc, func(i, j int) bool { return mc[i].Name < mc[j].Name })
		for _, c := range mc {
			id := "component:" + c.ID
			if c.ID == "" {
				id = "component:" + s.instanceKey() + "/" + c.Name
			}
			if named[s.instanceKey()+"/"+c.Name] != "" {
				return nil, fmt.Errorf("the map has two Components %s/%s", s.Name, c.Name)
			}
			if comps[id] != nil {
				return nil, fmt.Errorf("the map has the ID %s twice", c.ID)
			}
			named[s.instanceKey()+"/"+c.Name] = id
			instanceOf[id] = s.instanceKey() + "/"
			dc := &DiagramComponent{ID: id, Name: c.Name, Stack: s.Name, Units: append([]string(nil), c.Units...),
				Package: c.Package, PackageVersion: c.PackageVersion, Status: StatusImportOnly}
			sort.Strings(dc.Units)
			if c.PackageStatus != "" {
				if err := checkPackageStatus(c.PackageStatus); err != nil {
					return nil, fmt.Errorf("%s/%s: %w", s.Name, c.Name, err)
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
	edge := func(from, to, kind, wire, mechanism string) {
		id := "edge:" + strings.TrimPrefix(from, "component:") + ">" + strings.TrimPrefix(to, "component:") + ":" + kind
		e := edges[id]
		if e == nil {
			e = &DiagramEdge{ID: id, From: from, To: to, Kind: kind}
			edges[id] = e
		}
		if wire != "" {
			e.Wires = appendUnique(e.Wires, wire)
		}
		if mechanism != "" {
			for _, name := range strings.Split(mechanism, ",") {
				e.Mechanisms = appendUnique(e.Mechanisms, name)
			}
		}
	}
	// sibling is the ID of a Component of the same StackInstance.
	sibling := func(c *DiagramComponent, name string) string {
		return named[instanceOf[c.ID]+name]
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
				edge(from, dc.ID, "wired", w.Output+" -> "+w.Input, w.Mechanism)
			}
			orders := map[string]string{}
			for _, o := range c.Orders {
				orders[o.Component] = o.Mechanism
			}
			for _, n := range c.DependsOn {
				from := sibling(dc, n)
				if comps[from] == nil {
					d.Findings = append(d.Findings, fmt.Sprintf("%s/%s: depends on %s, which is no Component of the stack", dc.Stack, dc.Name, n))
				} else if !wired[n] {
					edge(from, dc.ID, "ordered", "", orders[n])
				}
			}
			for _, e := range c.External {
				p := unitComp[e.Unit]
				if p == nil && e.Stack == "" {
					continue // not imported: the map's findings say so
				}
				if p == nil {
					d.Findings = append(d.Findings, fmt.Sprintf("%s/%s: reads unit %s, which no Component holds", dc.Stack, dc.Name, e.Unit))
					continue
				}
				wire := ""
				if !e.Order {
					wire = e.Output + " -> " + e.Input
				}
				edge(p.ID, dc.ID, "pinned-external", wire, e.Mechanism)
			}
		}
	}
	for _, e := range edges {
		sort.Strings(e.Wires)
		sort.Strings(e.Mechanisms)
		d.Edges = append(d.Edges, e)
	}
	sort.Slice(d.Edges, func(i, j int) bool { return d.Edges[i].ID < d.Edges[j].ID })
	nameEdges(d.Edges)
	flagCycles(d, comps)

	addResources(d, comps, unitComp, opt)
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
// however the rest of the map is regrouped: four hex digits of the ID's
// hash, and more only for the edges whose digits clash.
func nameEdges(edges []*DiagramEdge) {
	sums := make([]string, len(edges))
	for i, e := range edges {
		h := sha256.Sum256([]byte(e.ID))
		sums[i] = hex.EncodeToString(h[:])
	}
	sorted := append([]string(nil), sums...)
	sort.Strings(sorted)
	// In sorted order, the longest prefix a sum shares is with a neighbor.
	shared := func(a, b string) int {
		n := 0
		for n < len(a) && a[n] == b[n] {
			n++
		}
		return n
	}
	for i, e := range edges {
		at := sort.SearchStrings(sorted, sums[i])
		n := 4
		if at > 0 {
			n = max(n, shared(sums[i], sorted[at-1])+1)
		}
		if at+1 < len(sorted) {
			n = max(n, shared(sums[i], sorted[at+1])+1)
		}
		e.Name = "e-" + sums[i][:min(n, len(sums[i]))]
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

// addResources puts each Component's resources in it, unit by unit: the
// instances in the unit's state, else the ledger's rows for it, else the
// blocks its module declares. The ledger's flags are kept on the resources a
// state lists.
func addResources(d *Diagram, comps map[string]*DiagramComponent, unitComp map[string]*DiagramComponent, opt DiagramOptions) {
	rows := map[string][]*LedgerRow{} // component ID -> its rows
	owners := map[string]map[string]bool{}
	dest := func(t LedgerTarget) string {
		if t.Chart != "" {
			return t.Chart + "/" + t.ID
		}
		return t.Kind + "/" + t.Name
	}
	if opt.Ledger != nil {
		// A row that names no unit is placed by its stack and Component.
		named := map[string][]*DiagramComponent{}
		for _, in := range allInstances(d) {
			for _, c := range in.Components {
				named[c.Stack+"/"+c.Name] = append(named[c.Stack+"/"+c.Name], c)
				ref := in.Name + "@" + in.Environment + "/" + c.Name
				named[ref] = append(named[ref], c)
			}
		}
		lost := map[string][]string{} // state -> addresses
		for _, r := range opt.Ledger.Rows {
			c := unitComp[r.State]
			if c == nil && len(named[r.Stack+"/"+r.Component]) == 1 {
				c = named[r.Stack+"/"+r.Component][0]
			}
			if c == nil {
				lost[r.State] = append(lost[r.State], r.Address)
				continue
			}
			rows[c.ID] = append(rows[c.ID], r)
			for _, t := range r.To {
				if owners[dest(t)] == nil {
					owners[dest(t)] = map[string]bool{}
				}
				owners[dest(t)][c.ID] = true
			}
		}
		for _, state := range sortedKeys(lost) {
			d.Findings = append(d.Findings, fmt.Sprintf("ledger: %d rows of state %q belong to no one Component of the map and are not drawn, first %s: name their unit with --ledger UNIT=FILE", len(lost[state]), state, lost[state][0]))
		}
	}
	address := func(r *LedgerRow) string {
		if r.Deposed != "" {
			return r.Address + " (deposed " + r.Deposed + ")"
		}
		return r.Address
	}
	flags := func(r *LedgerRow) []string {
		var out []string
		switch r.Disposition {
		case DispGap, DispUnaccounted, "":
			out = append(out, FlagUnmapped)
		}
		if len(r.To) > 1 {
			out = append(out, FlagSplit)
		}
		for _, t := range r.To {
			if len(owners[dest(t)]) > 1 {
				out = appendUnique(out, FlagShared)
			}
		}
		return out
	}
	ids := map[string]bool{}
	for _, in := range allInstances(d) {
		for _, c := range in.Components {
			// add puts one resource in c; an address is prefixed with its
			// unit when c holds several.
			add := func(unit string, res *DiagramResource) {
				// The ID names the unit, not the Component, so it stays when
				// the Component gains units or moves.
				res.ID = "resource:" + unit + "/" + res.Address
				if unit == "" {
					res.ID = "resource:" + strings.TrimPrefix(c.ID, "component:") + "//" + res.Address
				}
				for i, base := 2, res.ID; ids[res.ID]; i++ {
					res.ID = fmt.Sprintf("%s#%d", base, i)
				}
				ids[res.ID] = true
				if len(c.Units) > 1 && unit != "" {
					res.Address = unit + ": " + res.Address
				}
				for _, f := range res.Flags {
					c.Flags = appendUnique(c.Flags, f)
				}
				c.Resources = append(c.Resources, res)
			}
			byUnit := map[string][]*LedgerRow{}
			var unitless []*LedgerRow
			for _, r := range rows[c.ID] {
				if unitComp[r.State] == c {
					byUnit[r.State] = append(byUnit[r.State], r)
				} else {
					unitless = append(unitless, r)
				}
			}
			for _, u := range c.Units {
				if st := opt.States[u]; st != nil {
					c.StateUnits = append(c.StateUnits, u)
					known := map[string]*LedgerRow{}
					for _, r := range append(append([]*LedgerRow(nil), unitless...), byUnit[u]...) {
						known[address(r)] = r
					}
					inState := map[string]bool{}
					for _, res := range stateResources(st) {
						inState[res.Address] = true
						if r := known[res.Address]; r != nil {
							res.Flags = flags(r)
						}
						add(u, res)
					}
					for _, r := range byUnit[u] {
						if !inState[address(r)] {
							d.Findings = append(d.Findings, fmt.Sprintf("ledger: row %s of unit %s is not in its state and is not drawn", address(r), u))
						}
					}
				}
			}
			// Rows that name no unit cannot be told apart from a state's
			// instances, so they are drawn only when no state was read.
			if len(c.StateUnits) == 0 {
				for _, r := range unitless {
					add(r.State, &DiagramResource{Address: address(r), From: "ledger", Flags: flags(r)})
				}
			}
			for _, u := range c.Units {
				switch {
				case opt.States[u] != nil:
				case len(byUnit[u]) > 0:
					for _, r := range byUnit[u] {
						add(u, &DiagramResource{Address: address(r), From: "ledger", Flags: flags(r)})
					}
				case len(unitless) == 0 || len(c.StateUnits) > 0:
					for _, m := range opt.Modules[u] {
						from := "module"
						if m.Unread {
							from = "unread"
						}
						add(u, &DiagramResource{Address: m.Address, From: from})
					}
				}
			}
			sort.SliceStable(c.Resources, func(i, j int) bool { return c.Resources[i].Address < c.Resources[j].Address })
			for _, r := range c.Resources {
				r.Name = r.Address
			}
		}
	}
}

// stateResources are a state's managed instances, deposed ones included. A
// sensitive id is never read.
func stateResources(st *State) []*DiagramResource {
	var out []*DiagramResource
	for _, r := range st.Resources {
		if r.Mode == "data" {
			continue
		}
		for _, in := range r.Instances {
			res := &DiagramResource{Address: instanceAddress(r, in), From: "state"}
			if in.Deposed != "" {
				res.Address += " (deposed " + in.Deposed + ")"
			} else {
				attrs, _ := redact(in.Attributes, in.SensitiveAttributes)
				res.LiveID, _ = attrs["id"].(string)
			}
			out = append(out, res)
		}
	}
	return out
}

// ModuleResources reads, for each unit of an estate, the resource blocks
// its module declares: the unit's local module source (or its own
// directory), or a remote source mapped to a local checkout, local child
// modules included. A module that is not in the checkout is named as one
// line, never guessed.
func ModuleResources(units []*TGUnit, sourceMap map[string]string) map[string][]ModuleResource {
	out := map[string][]ModuleResource{}
	for _, u := range units {
		var dir string
		switch {
		case u.Source == "":
			dir = u.Dir
		case isLocalSource(u.Source):
			dir = localSource(u.Dir, u.Source)
		default:
			dir = mappedSource(u.Source, sourceMap)
		}
		if dir == "" {
			out[u.Rel] = []ModuleResource{{"(remote module, not read)", true}}
			continue
		}
		mod, err := ReadModule(dir)
		if err != nil {
			out[u.Rel] = []ModuleResource{{"(module not read)", true}}
			continue
		}
		var list []ModuleResource
		var walk func(m *Module, prefix string)
		walk = func(m *Module, prefix string) {
			for _, r := range m.Resources {
				if r.Mode != "data" {
					list = append(list, ModuleResource{Address: prefix + r.Address()})
				}
			}
			for _, c := range m.Calls {
				if child := m.Children[c.Name]; child != nil {
					walk(child, prefix+"module."+c.Name+".")
				} else {
					list = append(list, ModuleResource{prefix + "module." + c.Name + " (remote, not read)", true})
				}
			}
		}
		walk(mod, "")
		sort.Slice(list, func(i, j int) bool { return list[i].Address < list[j].Address })
		out[u.Rel] = list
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
