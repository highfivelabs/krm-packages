// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// The map's overrides. The map keeps what they did, so each is applied again
// on every run and must settle: one already done changes nothing.

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Apply applies the map's overrides. An override that names nothing in the
// map is a finding, never ignored.
func (m *StructureMap) Apply() {
	m.applyOverrides()
	if m.units != nil {
		m.derive()
	}
}

// component finds one Component by "name" or "stack/name", by its name now,
// else by a name a rename took away.
func (m *StructureMap) component(ref string) (*MapStack, *MapComponent, error) {
	stack, name, scoped := strings.Cut(ref, "/")
	if !scoped {
		stack, name = "", ref
	}
	for _, former := range []bool{false, true} {
		var st *MapStack
		var found *MapComponent
		n := 0
		for _, s := range m.Stacks {
			if stack != "" && s.Name != stack && s.Reference() != stack && !slices.Contains(s.Formerly, stack) {
				continue
			}
			for _, c := range s.Components {
				if !former && c.Name == name || former && slices.Contains(c.Formerly, name) {
					st, found = s, c
					n++
				}
			}
		}
		if n > 1 {
			return nil, nil, fmt.Errorf("%d Components are named %s: use stack/component or instance@environment/component", n, ref)
		}
		if n == 1 {
			return st, found, nil
		}
	}
	return nil, nil, fmt.Errorf("no component %s", ref)
}

// stack finds one stack by name, now or formerly, preferring environment.
func (m *StructureMap) stack(name, environment string) (*MapStack, error) {
	for _, s := range m.Stacks {
		if s.Instance != "" && s.Reference() == name {
			return s, nil
		}
	}
	for _, former := range []bool{false, true} {
		var found []*MapStack
		for _, s := range m.Stacks {
			if !former && s.Name == name || former && slices.Contains(s.Formerly, name) {
				found = append(found, s)
			}
		}
		var local []*MapStack
		for _, s := range found {
			if s.Environment == environment {
				local = append(local, s)
			}
		}
		if len(local) == 1 {
			return local[0], nil
		}
		if len(found) > 1 {
			return nil, fmt.Errorf("stack %s has %d instances: use instance@environment", name, len(found))
		}
		if len(found) == 1 {
			return found[0], nil
		}
	}
	return nil, nil
}

// kinds are the fields of an override that are set.
func (o MapOverride) kinds() int {
	n := 0
	for _, set := range []bool{o.Package != nil, o.Merge != nil, o.Split != nil, o.Move != nil, o.Rename != nil, o.Accept != nil} {
		if set {
			n++
		}
	}
	return n
}

func (m *StructureMap) applyOverrides() {
	var applied []string
	for i, o := range m.Overrides {
		src := fmt.Sprintf("overrides[%d]", i)
		fail := func(format string, args ...any) { m.find(src, "override", format, args...) }
		if o.kinds() != 1 {
			fail("an override sets exactly one of package, merge, split, move, rename or accept")
			continue
		}
		// An accept that goes makes its dependency a finding again.
		if o.Accept == nil {
			b, _ := json.Marshal(o)
			applied = append(applied, string(b))
		}
		switch {
		case o.Package != nil:
			_, c, err := m.component(o.Package.Component)
			if err == nil {
				err = checkPackageStatus(o.Package.Use.Status)
			}
			if err != nil {
				fail("package %s: %v", o.Package.Component, err)
				continue
			}
			c.Package = o.Package.Use.Name
			c.PackageVersion = o.Package.Use.Version
			c.PackageStatus = o.Package.Use.Status
		case o.Merge != nil:
			m.merge(o.Merge, fail)
		case o.Split != nil:
			m.split(o.Split, fail)
		case o.Move != nil:
			m.move(o.Move, fail)
		case o.Rename != nil:
			m.rename(o.Rename, fail)
		}
	}
	for _, was := range m.Applied {
		if !slices.Contains(applied, was) {
			m.find("overrides", "override", "the override %s was removed, and removing one does not undo it: this run keeps what it did. Undo it by hand or with another override", was)
		}
	}
	sort.Strings(applied)
	m.Applied = applied
}

type failf func(format string, args ...any)

func (m *StructureMap) merge(o *MergeOverride, fail failf) {
	st, into, err := m.component(o.Into)
	if err != nil {
		fail("merge: %v", err)
		return
	}
	snap, _ := json.Marshal(m.Stacks)
	changed := false
	for _, n := range o.Components {
		if slices.ContainsFunc(into.Merged, func(x MapMerged) bool { return x.Name == n }) {
			continue
		}
		st2, c, err := m.component(n)
		// Merged by an earlier run and split out again since.
		if err == nil && slices.ContainsFunc(m.Overrides, func(x MapOverride) bool {
			return x.Split != nil && x.Split.Into == c.Name && x.Split.Component == o.Into
		}) {
			continue
		}
		if err != nil || st2 != st || c == into {
			fail("merge: %s is no other component of stack %s", n, st.Name)
			continue
		}
		m.mergeInto(st, into, c)
		changed = true
	}
	if !changed {
		return
	}
	if m.units != nil {
		found := len(m.Findings)
		m.derive()
		m.Findings = m.Findings[:found]
	}
	if cyc := componentCycle(st); len(cyc) > 0 {
		var prev []*MapStack
		if json.Unmarshal(snap, &prev) == nil {
			m.Stacks = prev
		}
		fail("merge into %s refused: it makes a dependency cycle among %s in stack %s, and Bundt blocks a cycle; merge the whole cycle or none of it", o.Into, strings.Join(cyc, ", "), st.Name)
	}
}

func (m *StructureMap) mergeInto(st *MapStack, into, c *MapComponent) {
	into.Merged = append(into.Merged, MapMerged{
		Name: c.Name, ID: c.ID, Formerly: c.Formerly, Units: c.Units,
		Package: c.Package, PackageVersion: c.PackageVersion, PackageStatus: c.PackageStatus, Source: c.Source,
	})
	into.Merged = append(into.Merged, c.Merged...)
	into.Units = append(into.Units[:len(into.Units):len(into.Units)], c.Units...)
	for _, d := range c.DependsOn {
		if d != into.Name {
			into.DependsOn = appendUnique(into.DependsOn, d)
		}
	}
	into.Wires = append(into.Wires, c.Wires...)
	into.External = append(into.External, c.External...)
	st.Components = slices.DeleteFunc(st.Components, func(x *MapComponent) bool { return x == c })
	// Everything that pointed at the merged Component points at the target;
	// an edge between the two becomes internal.
	for _, x := range st.Components {
		var deps []string
		for _, d := range x.DependsOn {
			if d == c.Name {
				d = into.Name
			}
			if d != x.Name {
				deps = appendUnique(deps, d)
			}
		}
		x.DependsOn = deps
		var ws []MapWire
		for _, w := range x.Wires {
			if w.Component == c.Name {
				w.Component = into.Name
			}
			if w.Component != x.Name {
				ws = append(ws, w)
			}
		}
		x.Wires = ws
		x.pruneWired()
	}
	into.pruneWired()
}

func (m *StructureMap) split(o *SplitOverride, fail failf) {
	units := slices.Clone(o.Units)
	sort.Strings(units)
	same := func(a []string) bool {
		a = slices.Clone(a)
		sort.Strings(a)
		return slices.Equal(a, units)
	}
	st, c, err := m.component(o.Component)
	if err != nil {
		fail("split: %v", err)
		return
	}
	for _, x := range st.Components {
		if x.Name == o.Into {
			if !same(x.Units) {
				fail("split: stack %s already has a component %s", st.Name, o.Into)
			}
			return
		}
	}
	held := 0
	for _, u := range units {
		if slices.Contains(c.Units, u) {
			held++
		}
	}
	if o.Into == "" || held == 0 || held != len(units) || held == len(c.Units) {
		fail("split: name into, and units of %s that are some of its %s, not all", c.Name, strings.Join(c.Units, ", "))
		return
	}
	n := &MapComponent{Name: o.Into, ID: st.Name + "@" + st.Environment + "/" + o.Into, Units: units}
	ids := m.ids()
	restored := false
	for _, x := range c.Merged {
		if same(x.Units) {
			n.Package, n.PackageVersion, n.PackageStatus, n.Source = x.Package, x.PackageVersion, x.PackageStatus, x.Source
			n.Formerly = slices.Clone(x.Formerly)
			if x.Name != n.Name {
				n.Formerly = appendUnique(n.Formerly, x.Name)
			}
			if x.ID != "" {
				n.ID = x.ID
				restored = true
			}
			break
		}
	}
	if !restored {
		for i, base := 2, n.ID; ids[n.ID]; i++ {
			n.ID = fmt.Sprintf("%s-%d", base, i)
		}
	}
	if n.Package == "" {
		if u := m.units[units[0]]; u != nil {
			n.Source = sourceOf(u, m.base)
		}
		n.Package = packageOf(n.Source, logicalPath(units[0]))
	}
	c.Merged = slices.DeleteFunc(c.Merged, func(x MapMerged) bool {
		if slices.ContainsFunc(x.Units, func(u string) bool { return !slices.Contains(units, u) }) {
			return false
		}
		if !same(x.Units) {
			n.Merged = append(n.Merged, x)
		}
		return true
	})
	c.Units = slices.DeleteFunc(slices.Clone(c.Units), func(u string) bool { return slices.Contains(units, u) })
	st.Components = append(st.Components, n)
}

func (m *StructureMap) move(o *MoveOverride, fail failf) {
	st, c, err := m.component(o.Component)
	if err != nil {
		fail("move: %v", err)
		return
	}
	if o.To == "" {
		fail("move %s: name the stack in to", o.Component)
		return
	}
	to, err := m.stack(o.To, st.Environment)
	if err != nil {
		fail("move %s: %v", o.Component, err)
		return
	}
	if to == st {
		return
	}
	if to == nil {
		to = &MapStack{Name: sanitize(o.To), Environment: st.Environment}
		m.Stacks = append(m.Stacks, to)
	}
	if hasName(to, c.Name) {
		fail("move %s: stack %s already has a component %s; rename one first", o.Component, to.Name, c.Name)
		return
	}
	st.Components = slices.DeleteFunc(st.Components, func(x *MapComponent) bool { return x == c })
	to.Components = append(to.Components, c)
	to.Lone = ""
	if len(st.Components) == 0 {
		m.dropStack(st)
	}
}

func (m *StructureMap) rename(o *RenameOverride, fail failf) {
	named := 0
	for _, s := range []string{o.Component, o.Stack, o.Package} {
		if s != "" {
			named++
		}
	}
	if named != 1 || o.To == "" {
		fail("rename: set one of component, stack or package, and to")
		return
	}
	switch {
	case o.Component != "":
		to := sanitize(o.To)
		st, c, err := m.component(o.Component)
		if err != nil {
			// A later merge keeps the name and aliases of the folded Component.
			stack, name, scoped := strings.Cut(o.Component, "/")
			if !scoped {
				stack, name = "", o.Component
			}
			for _, s := range m.Stacks {
				if stack != "" && s.Name != stack && s.Reference() != stack && !slices.Contains(s.Formerly, stack) {
					continue
				}
				for _, owner := range s.Components {
					if slices.ContainsFunc(owner.Merged, func(x MapMerged) bool {
						return x.Name == to && (name == to || slices.Contains(x.Formerly, name))
					}) {
						return
					}
				}
			}
			fail("rename: %v", err)
			return
		}
		if c.Name == to {
			return
		}
		if hasName(st, to) {
			fail("rename %s: stack %s already has a component %s", o.Component, st.Name, to)
			return
		}
		c.Formerly = append(c.Formerly, c.Name)
		c.Name = to
	case o.Stack != "":
		st, err := m.stack(o.Stack, "")
		if err == nil && st == nil {
			err = fmt.Errorf("no stack %s", o.Stack)
		}
		if err != nil {
			fail("rename: %v", err)
			return
		}
		to := sanitize(o.To)
		if st.Name == to {
			return
		}
		if m.stackNamed(to) != nil {
			fail("rename %s: there is a stack %s already", o.Stack, to)
			return
		}
		st.Formerly = append(st.Formerly, st.Name)
		st.Name = to
	default:
		found := false
		for _, s := range m.Stacks {
			for _, c := range s.Components {
				if c.Package == o.Package {
					c.Package, found = o.To, true
				}
				found = found || c.Package == o.To
				for i := range c.Merged {
					if c.Merged[i].Package == o.Package {
						c.Merged[i].Package = o.To
					}
				}
			}
		}
		if !found {
			fail("rename: no component has the Package %s", o.Package)
		}
	}
}
