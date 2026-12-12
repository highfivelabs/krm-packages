// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Progressive import (BND-488): the map is the state of an import. Each run
// reads the units the map holds and those under the directory imported, keeps
// every name and grouping the map has, adds the new units, combines the lone
// stacks of one directory, applies the overrides, and derives the edges from
// the dependency blocks.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/zclconf/go-cty/cty"
)

// ImportOptions say what one step imports.
type ImportOptions struct {
	// Base is the directory the units' paths are relative to, and Dir the
	// directory imported, inside it.
	Base, Dir string
	// Prev is the map of the steps before, nil for the first.
	Prev *StructureMap
}

// ReadUnits reads the units at these paths under base, each path relative to
// base. A directory with no terragrunt.hcl any more is left out.
func ReadUnits(base string, rels []string, opt TerragruntOptions) ([]*TGUnit, error) {
	base, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	r := &tgReader{opt: opt, cache: map[string]cty.Value{}}
	var out []*TGUnit
	for _, rel := range rels {
		c := filepath.Join(base, filepath.FromSlash(rel), "terragrunt.hcl")
		if _, err := os.Stat(c); os.IsNotExist(err) {
			continue
		}
		u, err := r.readUnit(base, c)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// ReadImport reads a step's units: those under Dir and those the map holds.
func ReadImport(opt ImportOptions, tg TerragruntOptions) ([]*TGUnit, error) {
	found, err := ReadEstate(opt.Dir, tg)
	if err != nil {
		return nil, err
	}
	base, err := filepath.Abs(opt.Base)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	var rels []string
	for _, u := range found {
		rel := relTo(base, u.Dir)
		if rel == ".." || strings.HasPrefix(rel, "../") {
			return nil, fmt.Errorf("%s is outside the map's base %s: start the map with --base-dir", u.Dir, base)
		}
		have[rel] = true
		rels = append(rels, rel)
	}
	if opt.Prev != nil {
		for _, rel := range opt.Prev.unitPaths() {
			if !have[rel] {
				rels = append(rels, rel)
			}
		}
	}
	sort.Strings(rels)
	return ReadUnits(base, rels, tg)
}

func (m *StructureMap) unitPaths() []string {
	var out []string
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			out = append(out, c.Units...)
		}
	}
	sort.Strings(out)
	return out
}

// Structure writes the default structure of a read estate: a first step.
func Structure(estate string, units []*TGUnit, estateDir string) (*StructureMap, error) {
	m, err := Import(units, ImportOptions{Base: estateDir, Dir: estateDir})
	if err != nil {
		return nil, err
	}
	m.Estate, m.Base = estate, ""
	return m, nil
}

// Import is the map after one step. units are ReadImport's.
func Import(units []*TGUnit, opt ImportOptions) (*StructureMap, error) {
	base, err := filepath.Abs(opt.Base)
	if err != nil {
		return nil, err
	}
	dir, err := filepath.Abs(opt.Dir)
	if err != nil {
		return nil, err
	}
	m := &StructureMap{}
	if opt.Prev != nil {
		b, err := json.Marshal(opt.Prev)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(b, m); err != nil {
			return nil, err
		}
	}
	legacy := opt.Prev != nil && opt.Prev.Base == ""
	m.Findings = nil
	m.base, m.units = base, map[string]*TGUnit{}
	for _, u := range units {
		m.units[u.Rel] = u
	}

	// What a person changed of what gtfo derived, before anything moves.
	edited := map[string]MapComponent{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			if c.ID == "" {
				c.ID = s.Name + "@" + s.Environment + "/" + c.Name
			}
			if c.Derived == derivedOf(c) || c.Derived == "" && !legacy {
				continue
			}
			edited[c.ID] = *c
		}
	}
	m.checkShape()

	held := map[string]bool{}
	for _, u := range m.unitPaths() {
		held[u] = true
		if m.units[u] == nil {
			m.find(u, "unit", "the map holds %s, which has no terragrunt.hcl any more: remove its Component if the unit is gone", u)
		}
	}
	removed := map[string]bool{}
	for _, u := range m.Imported {
		if !held[u] {
			removed[u] = true
			m.find(u, "unit", "%s was imported and no Component holds it: put it back, or delete it from imported to import it again", u)
		}
	}

	if err := m.addUnits(units, dir, removed); err != nil {
		return nil, err
	}
	m.refreshSources()
	m.applyOverrides()
	m.derive()
	for _, s := range m.Stacks {
		if cyc := componentCycle(s); len(cyc) > 0 {
			m.find(s.Name, "cycle", "stack %s has a dependency cycle among %s, and Bundt blocks a cycle: merge or move them", s.Name, strings.Join(cyc, ", "))
		}
	}
	m.keepEdits(edited, legacy)

	seen := map[string]bool{}
	for u := range removed {
		seen[u] = true
	}
	for _, u := range m.unitPaths() {
		seen[u] = true
	}
	m.Imported = sortedKeys(seen)
	sort.SliceStable(m.Stacks, func(i, j int) bool {
		if m.Stacks[i].Name != m.Stacks[j].Name {
			return m.Stacks[i].Name < m.Stacks[j].Name
		}
		return m.Stacks[i].Environment < m.Stacks[j].Environment
	})
	return m, nil
}

func (m *StructureMap) find(source, typ, format string, args ...any) {
	m.Findings = append(m.Findings, StructureFinding{Source: source, Type: typ, Reason: fmt.Sprintf(format, args...)})
}

// checkShape reports what a hand edit can break.
func (m *StructureMap) checkShape() {
	units, stacks, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range m.Stacks {
		if k := s.Name + "@" + s.Environment; stacks[k] {
			m.find(s.Name, "map", "the map has stack %s twice for environment %s", s.Name, s.Environment)
		} else {
			stacks[k] = true
		}
		names := map[string]bool{}
		for _, c := range s.Components {
			if names[c.Name] {
				m.find(s.Name, "map", "stack %s has two Components named %s", s.Name, c.Name)
			}
			names[c.Name] = true
			if ids[c.ID] {
				m.find(s.Name, "map", "two Components have the id %s: delete the id of the copied one", c.ID)
			}
			ids[c.ID] = true
			for _, u := range c.Units {
				if units[u] {
					m.find(u, "map", "two Components hold %s: a state belongs to one", u)
				}
				units[u] = true
			}
		}
	}
}

// group is the stack the default structure of the directory imported gives
// some of its units.
type group struct {
	name, dir, stackFile string
	units                []*TGUnit
}

// addUnits puts the units under dir that the map lacks into stacks, and
// combines the lone stacks dir's structure groups.
func (m *StructureMap) addUnits(units []*TGUnit, dir string, removed map[string]bool) error {
	var scope []*TGUnit
	for _, u := range units {
		if r := relTo(dir, u.Dir); r != ".." && !strings.HasPrefix(r, "../") && !removed[u.Rel] {
			scope = append(scope, u)
		}
	}
	sort.Slice(scope, func(i, j int) bool { return scope[i].Rel < scope[j].Rel })
	stackPath, err := stackFiles(m.base, dir, scope)
	if err != nil {
		return err
	}
	lone := len(scope) == 1 && scope[0].Dir == dir
	dirRel := relTo(m.base, dir)
	groups := map[string]*group{}
	for _, u := range scope {
		rel := logicalPath(u.Rel)
		g := &group{}
		if lone {
			g.dir = rel
		} else if d := stackAbove(rel, stackPath); d != "" {
			g.dir, g.stackFile = d, stackPath[d]
		} else {
			// The first two levels below the directory imported.
			below := logicalPath(relTo(dir, u.Dir))
			parts := strings.Split(below, "/")
			keep := min(len(parts)-1, 2)
			g.dir = join(logicalPath(dirRel), strings.Join(parts[:max(keep, 0)], "/"))
		}
		g.name = pathName(g.dir)
		if g.dir == "." {
			g.name = "root"
			if lone {
				g.name = pathName(filepath.Base(u.Dir))
			}
		}
		if was := groups[g.dir]; was != nil {
			g = was
		} else {
			groups[g.dir] = g
		}
		g.units = append(g.units, u)
	}
	for _, k := range sortedKeys(groups) {
		m.addGroup(groups[k], lone)
	}
	return nil
}

func join(a, b string) string {
	switch {
	case a == "" || a == ".":
		if b == "" {
			return "."
		}
		return b
	case b == "" || b == ".":
		return a
	}
	return a + "/" + b
}

// addGroup places one group's new units, and brings its lone stacks together.
func (m *StructureMap) addGroup(g *group, lone bool) {
	var fresh []*TGUnit
	var existing []*MapComponent
	inStack := map[*MapStack]bool{}
	var grouped, alone []*MapStack
	seen := map[*MapComponent]bool{}
	for _, u := range g.units {
		s, c := m.Component(u.Rel)
		if c == nil {
			fresh = append(fresh, u)
			continue
		}
		if !seen[c] {
			seen[c] = true
			existing = append(existing, c)
		}
		if !inStack[s] {
			inStack[s] = true
			if s.Lone != "" {
				alone = append(alone, s)
			} else {
				grouped = append(grouped, s)
			}
		}
	}
	if len(fresh) == 0 && (len(alone) == 0 || lone) {
		return
	}
	var target *MapStack
	var combine []*MapStack
	switch {
	case lone:
		target = m.newStack(g, fresh)
		target.Lone = target.Name + "@" + target.Environment
	default:
		for _, s := range grouped {
			if s.Name == g.name || slices.Contains(s.Formerly, g.name) {
				target = s
			}
		}
		if target == nil && len(grouped) == 1 {
			target = grouped[0]
		}
		together := len(existing)+len(fresh) > 1
		var renamed []*MapStack
		for _, s := range alone {
			if s.Lone == s.Name+"@"+s.Environment {
				combine = append(combine, s)
			} else {
				renamed = append(renamed, s)
			}
		}
		// A stack the person named is the one the others join.
		switch {
		case target != nil || !together:
		case len(renamed) == 1:
			target = renamed[0]
			target.Lone = ""
		case len(renamed) > 1:
			var names []string
			for _, s := range renamed {
				names = append(names, s.Name)
			}
			m.find(g.dir, "combine", "the stacks %s were each renamed, so they are not combined: move their Components into one with a move override", strings.Join(names, " and "))
		}
		if target == nil {
			if len(fresh) == 0 && (!together || len(combine) < 2) {
				return
			}
			var all []*TGUnit
			for _, u := range g.units {
				if s, c := m.Component(u.Rel); c == nil || containsStack(combine, s) {
					all = append(all, u)
				}
			}
			target = m.newStack(g, all)
		}
	}
	for _, s := range combine {
		if s == target {
			continue
		}
		for _, c := range s.Components {
			if was := c.Name; hasName(target, c.Name) {
				c.Name = unused(namesOf(target), c.Name)
				c.Formerly = append(c.Formerly, was)
				m.find(c.Units[0], "rename", "two imported Components of stack %s are named %s: this one is now %s; a rename override names it otherwise", target.Name, was, c.Name)
			}
			target.Components = append(target.Components, c)
		}
		m.dropStack(s)
	}
	ids := m.ids()
	for _, u := range fresh {
		name := strings.TrimPrefix(strings.TrimPrefix(logicalPath(u.Rel), g.dir), "/")
		if lone || name == "" || name == "." {
			name = filepath.Base(u.Dir)
		}
		name = unused(namesOf(target), pathName(name))
		id := target.Name + "@" + target.Environment + "/" + name
		for i := 2; ids[id]; i++ {
			id = fmt.Sprintf("%s@%s/%s-%d", target.Name, target.Environment, name, i)
		}
		ids[id] = true
		target.Components = append(target.Components, &MapComponent{Name: name, ID: id, Units: []string{u.Rel}})
	}
}

func (m *StructureMap) newStack(g *group, units []*TGUnit) *MapStack {
	env := envOf(g.dir, units)
	name := g.name
	for i := 2; m.stackNamed(name) != nil; i++ {
		name = fitName(g.name, fmt.Sprintf("-%d", i))
	}
	s := &MapStack{Name: name, Environment: env, Stack: g.stackFile}
	m.Stacks = append(m.Stacks, s)
	return s
}

func (m *StructureMap) stackNamed(name string) *MapStack {
	for _, s := range m.Stacks {
		if s.Name == name {
			return s
		}
	}
	return nil
}

func (m *StructureMap) dropStack(s *MapStack) {
	var keep []*MapStack
	for _, x := range m.Stacks {
		if x != s {
			keep = append(keep, x)
		}
	}
	m.Stacks = keep
}

func (m *StructureMap) ids() map[string]bool {
	ids := map[string]bool{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			ids[c.ID] = true
		}
	}
	return ids
}

func namesOf(s *MapStack) map[string]bool {
	n := map[string]bool{}
	for _, c := range s.Components {
		n[c.Name] = true
	}
	return n
}

func hasName(s *MapStack, name string) bool { return namesOf(s)[name] }

func containsStack(l []*MapStack, s *MapStack) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// stackFiles are the terragrunt.stack.hcl files above the units, up to base,
// and under dir, by the logical path of the directory each names.
func stackFiles(base, dir string, units []*TGUnit) (map[string]string, error) {
	out := map[string]string{}
	add := func(p string) {
		rel := relTo(base, filepath.Dir(p))
		file := rel + "/terragrunt.stack.hcl"
		d := logicalPath(rel)
		if was := out[d]; d != "." && (was == "" || len(file) < len(was)) {
			out[d] = file
		}
	}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".terragrunt-cache" || d.Name() == ".terraform" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "terragrunt.stack.hcl" {
			add(p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, u := range units {
		for d := filepath.Dir(u.Dir); d != base && strings.HasPrefix(d, base); d = filepath.Dir(d) {
			p := filepath.Join(d, "terragrunt.stack.hcl")
			if _, err := os.Stat(p); err == nil {
				add(p)
			}
		}
	}
	return out, nil
}

// stackAbove is the nearest directory above a unit that a stack file names.
func stackAbove(rel string, stackFiles map[string]string) string {
	for d := path_dir(rel); d != "." && d != ""; d = path_dir(d) {
		if stackFiles[d] != "" {
			return d
		}
	}
	return ""
}

// envNames are the path segments that name an environment.
var envNames = map[string]bool{}

func init() {
	for _, n := range strings.Fields("dev development test testing qa stage staging uat preprod pre-prod prod production sandbox sbx nonprod non-prod nonproduction non-production") {
		envNames[n] = true
	}
}

// ImportedEnvironment is the environment of a stack whose units and path name
// none.
const ImportedEnvironment = "imported"

// envOf is a stack's environment: what its units say (values.environment, an
// environment or env input or local) when those that say agree, else the
// last segment of its directory, or of the units' common path, that names
// one.
func envOf(dir string, units []*TGUnit) string {
	said := map[string]bool{}
	for _, u := range units {
		if u.Env != "" {
			said[sanitize(u.Env)] = true
		}
	}
	if len(said) == 1 {
		return sortedKeys(said)[0]
	}
	path := dir
	if len(units) > 0 {
		common := strings.Split(logicalPath(units[0].Rel), "/")
		for _, u := range units[1:] {
			p := strings.Split(logicalPath(u.Rel), "/")
			i := 0
			for i < len(common) && i < len(p) && common[i] == p[i] {
				i++
			}
			common = common[:i]
		}
		if c := strings.Join(common, "/"); len(c) > len(path) {
			path = c
		}
	}
	parts := strings.Split(path, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if envNames[strings.ToLower(parts[i])] {
			return sanitize(parts[i])
		}
	}
	return ImportedEnvironment
}

// refreshSources takes each Component's module source from its own unit. A
// Package that was the default for the old source follows the new one; one a
// person or an override named stays.
func (m *StructureMap) refreshSources() {
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			merged := map[string]bool{}
			for _, x := range c.Merged {
				for _, u := range x.Units {
					merged[u] = true
				}
			}
			for _, rel := range c.Units {
				u := m.units[rel]
				if u == nil || merged[rel] {
					continue
				}
				src := sourceOf(u, m.base)
				if c.Package == "" || c.Package == packageOf(c.Source, logicalPath(rel)) {
					c.Package = packageOf(src, logicalPath(rel))
				}
				c.Source = src
				break
			}
		}
	}
}

// derive sets every Component's edges from its units' dependency blocks:
// inside its stack a reference or an order, else pinned-external.
func (m *StructureMap) derive() {
	accepted := func(c *MapComponent, unit string) bool {
		for _, o := range m.Overrides {
			if a := o.Accept; a != nil && a.Unit == unit && (a.Component == "" || a.Component == c.Name) {
				return true
			}
		}
		return false
	}
	compOf := map[string]*MapComponent{}
	stackOf := map[*MapComponent]*MapStack{}
	unitAt := map[string]string{} // directory -> unit
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			stackOf[c] = s
			for _, u := range c.Units {
				compOf[u] = c
			}
		}
	}
	for rel, u := range m.units {
		unitAt[u.Dir] = rel
	}
	reported := map[string]bool{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			var deps []string
			var wires []MapWire
			var ext []MapExternal
			read := false
			for _, rel := range c.Units {
				u := m.units[rel]
				if u == nil {
					continue
				}
				read = true
				seen := map[string]bool{}
				edge := func(depDir, input, output string, order bool) {
					to, ok := unitAt[depDir]
					if !ok {
						to = relTo(m.base, depDir)
					}
					dst := compOf[to]
					switch {
					case dst == c:
					case dst == nil:
						ext = append(ext, MapExternal{Input: input, Unit: to, Output: output, Order: order, Status: WirePinned})
						if k := rel + "\x00" + to; !reported[k] {
							reported[k] = true
							f := StructureFinding{Source: rel, Type: "dependency", Accepted: accepted(c, to)}
							why := "is not imported"
							if _, err := os.Stat(filepath.Join(depDir, "terragrunt.hcl")); err != nil {
								why = "is no unit (it has no terragrunt.hcl)"
							}
							f.Reason = fmt.Sprintf("depends on %s, which %s: import it, or keep the value pinned with the override `- accept: {unit: %s}`", to, why, to)
							if f.Accepted {
								f.Reason = fmt.Sprintf("depends on %s, which %s: accepted, the value stays pinned", to, why)
							}
							m.Findings = append(m.Findings, f)
						}
					case stackOf[dst] != s:
						ext = append(ext, MapExternal{Input: input, Stack: stackOf[dst].Name, Unit: to, Output: output, Order: order, Status: WirePinned})
					case order:
						if !seen["order:"+dst.Name] {
							seen["order:"+dst.Name] = true
							deps = appendUnique(deps, dst.Name)
						}
					default:
						wires = append(wires, MapWire{Input: input, Component: dst.Name, Output: output})
						deps = appendUnique(deps, dst.Name)
					}
				}
				byName := map[string]*TGDependency{}
				for _, d := range u.Dependencies {
					byName[d.Name] = d
				}
				wired := map[string]bool{}
				for _, w := range inputWires(u) {
					if d := byName[w.dep]; d != nil {
						wired[d.Dir] = true
						edge(d.Dir, w.input, w.output, false)
					}
				}
				for _, d := range u.Dependencies {
					if !wired[d.Dir] {
						edge(d.Dir, "", "", true)
					}
				}
				for _, p := range u.DependsOn {
					edge(p, "", "", true)
				}
			}
			if !read {
				continue
			}
			sort.Slice(wires, func(i, j int) bool {
				a, b := wires[i], wires[j]
				return a.Input+"\x00"+a.Component+"\x00"+a.Output < b.Input+"\x00"+b.Component+"\x00"+b.Output
			})
			sort.Slice(ext, func(i, j int) bool {
				a, b := ext[i], ext[j]
				return a.Unit+"\x00"+a.Input+"\x00"+a.Output < b.Unit+"\x00"+b.Input+"\x00"+b.Output
			})
			sort.Strings(deps)
			c.DependsOn, c.Wires, c.External = deps, wires, ext
		}
	}
	for i, o := range m.Overrides {
		a := o.Accept
		if a == nil || compOf[a.Unit] != nil {
			continue
		}
		used := false
		for _, f := range m.Findings {
			used = used || f.Accepted && strings.Contains(f.Reason, "depends on "+a.Unit+",")
		}
		if !used {
			m.find(fmt.Sprintf("overrides[%d]", i), "override", "accept: no Component depends on %s", a.Unit)
		}
	}
}

// derivedOf is the digest of what gtfo derives for a Component.
func derivedOf(c *MapComponent) string {
	b, _ := json.Marshal([]any{c.Source, c.DependsOn, c.Wires, c.External})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:6])
}

// keepEdits puts back what a person changed of what gtfo derives, and says
// so: gtfo cannot take it as an input. An edit that agrees with the units
// now is nothing to report.
func (m *StructureMap) keepEdits(edited map[string]MapComponent, legacy bool) {
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			fresh := derivedOf(c)
			was, ok := edited[c.ID]
			if !ok || derivedOf(&was) == fresh || legacy && was.Derived == "" && derivedOf(&was) == derivedOf(asBefore(c)) {
				c.Derived = fresh
				continue
			}
			c.Source, c.DependsOn, c.Wires, c.External = was.Source, was.DependsOn, was.Wires, was.External
			if c.Derived = was.Derived; c.Derived == "" {
				c.Derived = "edited"
			}
			m.find(c.Units[0], "edit", "the source, dependsOn, wires or external of %s/%s were edited by hand, and gtfo derives them from the units: the edit is kept. Change the unit instead, or delete the Component's derived line to take gtfo's", s.Name, c.Name)
		}
	}
}

// asBefore is a Component as a map written before progressive import had it:
// no edge to a unit that is in no stack.
func asBefore(c *MapComponent) *MapComponent {
	old := *c
	old.External = nil
	for _, e := range c.External {
		if e.Stack != "" {
			old.External = append(old.External, e)
		}
	}
	return &old
}
