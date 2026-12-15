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
	"errors"
	"fmt"
	"os"
	"path"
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
	Base, Dir  string
	Repository string
	SourceMap  map[string]string
	Decisions  *Decisions
	// Prev is the map of the steps before, nil for the first.
	Prev *StructureMap
}

// ReadUnits reads the units at these paths under base, each path relative to
// base. A directory whose root configuration has been removed is left out.
func ReadUnits(base string, rels []string, opt TerragruntOptions) ([]*TGUnit, error) {
	base, err := filepath.Abs(base)
	if err != nil {
		return nil, err
	}
	r := &tgReader{opt: opt, cache: map[string]cty.Value{}}
	var out []*TGUnit
	for _, rel := range rels {
		dir := filepath.Join(base, filepath.FromSlash(rel))
		c := filepath.Join(dir, "terragrunt.hcl")
		if _, err := os.Stat(c); os.IsNotExist(err) {
			if len(rootFiles(dir)) > 0 {
				out = append(out, plainUnit(base, dir))
			}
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

func plainUnit(base, dir string) *TGUnit {
	rel := relTo(base, dir)
	return &TGUnit{Dir: dir, Rel: rel, Label: sanitize(rel)}
}

// ReadImport reads a step's units: those under Dir and those the map holds.
func ReadImport(opt ImportOptions, tg TerragruntOptions) ([]*TGUnit, error) {
	found, err := ReadEstate(opt.Dir, tg)
	if err != nil && !(errors.Is(err, ErrNoImportRoots) && opt.Decisions != nil && opt.Decisions.pendingGenerated(opt.Dir)) {
		return nil, err
	}
	base, err := filepath.Abs(opt.Base)
	if err != nil {
		return nil, err
	}
	if slices.Contains(strings.Split(relTo(orDefault(opt.Repository, base), opt.Dir), "/"), "modules") {
		return nil, fmt.Errorf("%s is in a modules library: import a root that uses the module", opt.Dir)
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

	if err := m.prepareDecisions(opt, units, dir); err != nil {
		return nil, err
	}
	m.ImportIdentity.resolve(dir, base, opt.Repository, units)
	m.stateReads, m.stateOwners, err = m.readStateLinks(opt.SourceMap)
	if err != nil {
		return nil, err
	}

	// What a person changed of what gtfo derived, before anything moves.
	edited := map[string]MapComponent{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			if c.ID == "" {
				c.ID = s.instanceKey() + "/" + c.Name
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
			m.find(u, "unit", "the map holds %s, which has no root configuration any more: remove its Component if the unit is gone", u)
		}
	}
	removed := map[string]bool{}
	for _, u := range m.Imported {
		if !held[u] {
			removed[u] = true
			m.find(u, "unit", "%s was imported and no Component holds it: put it back, or delete it from imported to import it again", u)
		}
	}

	m.addUnits(units, dir, opt.Repository, removed)
	m.refreshSources()
	if err := m.applyDecisions(); err != nil {
		return nil, err
	}
	m.applyOverrides()
	m.reportMixedTemplates()
	m.derive()
	for _, s := range m.Stacks {
		if cyc := componentCycle(s); len(cyc) > 0 {
			m.find(s.Name, "cycle", "stack %s has a dependency cycle among %s, and Bundt blocks a cycle: merge or move them", s.Name, strings.Join(cyc, ", "))
		}
	}
	m.keepEdits(edited, legacy)
	m.reportPinnedWires(opt.Prev)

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
		return m.Stacks[i].instanceKey() < m.Stacks[j].instanceKey()
	})
	return m, nil
}

func (m *StructureMap) find(source, typ, format string, args ...any) {
	m.addFinding(source, typ, false, fmt.Sprintf(format, args...))
}

func (m *StructureMap) advise(source, typ, format string, args ...any) {
	m.addFinding(source, typ, true, fmt.Sprintf(format, args...))
}

func (m *StructureMap) addFinding(source, typ string, accepted bool, reason string) {
	f := StructureFinding{Source: source, Type: typ, Reason: reason, Accepted: accepted}
	switch typ {
	case "dependency", "wiring", RemoteStateMechanism:
		f.Guide = migrationGuide + "#data-sources"
	case "combine", "cycle", "mixed-tiers", "near-match", "shape-change", "team-boundary":
		f.Guide = migrationGuide + "#how-gtfo-groups-your-resources"
	}
	m.Findings = append(m.Findings, f)
}

// checkShape reports what a hand edit can break.
func (m *StructureMap) checkShape() {
	units, stacks, ids := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range m.Stacks {
		if k := s.instanceScope(); stacks[k] {
			m.find(s.Name, "map", "the map has StackInstance %s twice for environment %s", s.instanceName(), s.Environment)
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

// group is the default StackInstance for a set of units.
type group struct {
	name, dir, stackFile string
	units                []*TGUnit
	instance, env        string
	labels               map[string]string
	components           map[string]shapeComponent
	decision             *ResolvedStack
}

// addUnits puts new units into stacks and combines lone stacks where the
// selected estate groups them.
func (m *StructureMap) addUnits(units []*TGUnit, dir, repository string, removed map[string]bool) {
	var scope []*TGUnit
	for _, u := range units {
		if r := relTo(dir, u.Dir); r != ".." && !strings.HasPrefix(r, "../") && !removed[u.Rel] {
			scope = append(scope, u)
		}
	}
	sort.Slice(scope, func(i, j int) bool { return scope[i].Rel < scope[j].Rel })
	scope = m.addDeclaredStacks(scope)
	stackFiles := map[string]bool{}
	var plain []*TGUnit
	authored := map[string]*group{}
	for _, u := range scope {
		file := stackAbove(m.base, u.Rel, stackFiles)
		if file == "" {
			plain = append(plain, u)
			continue
		}
		if authored[file] == nil {
			d := orDefault(logicalPath(path.Dir(file)), ".")
			authored[file] = &group{dir: d, name: groupName(d), stackFile: file}
		}
		authored[file].units = append(authored[file].units, u)
	}
	for _, file := range sortedKeys(authored) {
		m.addGroup(authored[file], false)
	}
	if len(scope) == 1 && len(plain) == 1 && plain[0].Dir == dir {
		u := plain[0]
		rel := logicalPath(u.Rel)
		name := pathName(rel)
		if rel == "." {
			name = pathName(filepath.Base(u.Dir))
		}
		m.addGroup(&group{dir: rel, name: name, units: plain}, true)
		return
	}
	labelBase := "."
	if filepath.IsAbs(repository) {
		if rel := relTo(repository, m.base); rel != ".." && !strings.HasPrefix(rel, "../") {
			labelBase = logicalPath(rel)
		}
	}
	for _, g := range m.shapeGroups(plain, logicalPath(relTo(m.base, dir)), labelBase, repository) {
		m.addGroup(g, false)
		m.reportMixedSingleton(g)
	}
}

func groupName(dir string) string {
	if dir == "." {
		return "root"
	}
	return pathName(dir)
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
			} else if s.Instance == "" || g.instance != "" {
				grouped = append(grouped, s)
			} else if len(g.units) > len(s.Components) {
				m.advise(g.dir, "shape-change", "this directory no longer matches template %s: newly imported units stay separate; review the instance before changing the template", s.Name)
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
		target = m.newStack(g, m.Environment)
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
		together := g.instance != "" || len(existing)+len(fresh) > 1
		var renamed []*MapStack
		for _, s := range alone {
			if loneName(s) == s.Name {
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
			if len(fresh) == 0 && (!together || g.instance == "" && len(combine) < 2) {
				return
			}
			var keepEnvironment string
			for _, stack := range combine {
				_, initial, _ := strings.Cut(stack.Lone, "@")
				if initial == "" || stack.Environment == initial {
					continue
				}
				if keepEnvironment != "" && keepEnvironment != stack.Environment {
					m.find(g.dir, "combine", "the lone stacks name different environments: give them the same environment or move their Components explicitly")
					combine = nil
					keepEnvironment = ""
					break
				}
				keepEnvironment = stack.Environment
			}
			if len(combine) == 0 && len(fresh) == 0 {
				return
			}
			target = m.newStack(g, orDefault(keepEnvironment, orDefault(g.env, m.Environment)))
		}
	}
	for _, s := range combine {
		if s == target {
			continue
		}
		_, initial, _ := strings.Cut(s.Lone, "@")
		if initial != "" && s.Environment != initial && s.Environment != target.Environment {
			m.find(g.dir, "combine", "stack %s has an edited environment %s, different from %s: give the stacks the same environment or move its Components explicitly", s.Name, s.Environment, target.Environment)
			continue
		}
		for _, c := range s.Components {
			if len(c.Units) == 1 {
				unit := c.Units[0]
				slot := g.components[unit]
				if slot.name != "" && c.Name == groupComponentName(logicalPath(unit), m.units[unit]) && c.Name != slot.name {
					c.Formerly = appendUnique(c.Formerly, c.Name)
					c.Name = slot.name
				}
				if slot.pkg != "" && c.Package == packageOf(c.Source, logicalPath(unit)) {
					c.Package = slot.pkg
				}
			}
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
	reserved := namesOf(target)
	for _, u := range fresh {
		if name := m.unitDecisions[u.Rel].Component; name != "" {
			reserved[name] = true
		}
	}
	for _, u := range fresh {
		fallback := groupComponentName(g.dir, u)
		d := m.unitDecisions[u.Rel]
		name := orDefault(d.Component, unused(reserved, orDefault(g.components[u.Rel].name, decisionName(d.NamePrefix, fallback))))
		reserved[name] = true
		id := target.instanceKey() + "/" + name
		for i := 2; ids[id]; i++ {
			id = fmt.Sprintf("%s/%s-%d", target.instanceKey(), name, i)
		}
		ids[id] = true
		target.Components = append(target.Components, &MapComponent{
			Name: name, ID: id, Units: []string{u.Rel},
			Source: sourceOf(u, m.base), Package: g.components[u.Rel].pkg,
		})
	}
}

func loneName(s *MapStack) string {
	name, _, _ := strings.Cut(s.Lone, "@")
	return name
}

func groupComponentName(dir string, u *TGUnit) string {
	name := strings.TrimPrefix(logicalPath(u.Rel), dir+"/")
	if dir == "." {
		name = logicalPath(u.Rel)
	}
	if name == "." || logicalPath(u.Rel) == dir {
		name = filepath.Base(u.Dir)
	}
	return pathName(name)
}

func (m *StructureMap) newStack(g *group, env string) *MapStack {
	name := g.name
	if g.decision != nil {
		s := &MapStack{Name: name, Instance: g.instance, Environment: env, Labels: g.labels, Stack: g.stackFile, Team: g.decision.Team}
		m.Stacks = append(m.Stacks, s)
		m.stackDecisions[s] = g.decision
		return s
	}
	if g.instance == "" {
		for i := 2; m.stackNamed(name) != nil; i++ {
			name = fitName(g.name, fmt.Sprintf("-%d", i))
		}
	}
	instance := g.instance
	if instance != "" {
		taken := map[string]bool{}
		for _, s := range m.Stacks {
			if s.Environment == env {
				taken[s.instanceName()] = true
			}
		}
		if taken[instance] {
			instance = unused(taken, pathName(g.dir))
		}
	}
	s := &MapStack{Name: name, Instance: instance, Environment: env, Labels: g.labels, Stack: g.stackFile}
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
			for _, merged := range c.Merged {
				if merged.ID != "" {
					ids[merged.ID] = true
				}
			}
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

// stackAbove finds the nearest stack file whose generated directory contains
// the unit. Use the physical path so a stack cannot claim a plain sibling.
func stackAbove(base, rel string, stackFiles map[string]bool) string {
	for d := path.Dir(rel); d != "."; d = path.Dir(d) {
		if path.Base(d) != ".terragrunt-stack" {
			continue
		}
		file := path.Join(path.Dir(d), "terragrunt.stack.hcl")
		exists, checked := stackFiles[file]
		if !checked {
			info, err := os.Stat(filepath.Join(base, filepath.FromSlash(file)))
			exists = err == nil && !info.IsDir()
			stackFiles[file] = exists
		}
		if exists {
			return file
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

// derive sets every Component's edges from its units.
func (m *StructureMap) derive() {
	compOf := map[string]*MapComponent{}
	stackOf := map[*MapComponent]*MapStack{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			stackOf[c] = s
			for _, u := range c.Units {
				compOf[u] = c
			}
		}
	}
	reported, accepted := map[[2]string]bool{}, map[int]bool{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			deps, orders := map[string]bool{}, map[string]string{}
			wires, ext := map[MapWire]string{}, map[MapExternal]string{}
			read := false
			for _, rel := range c.Units {
				u := m.units[rel]
				if u == nil {
					continue
				}
				read = true
				edge := func(to, input, output, mechanism string, order bool) {
					dst := compOf[to]
					switch {
					case dst == c:
					case dst == nil || stackOf[dst] != s:
						e := MapExternal{Input: input, Unit: to, Output: output, Order: order, Status: WirePinned}
						if dst != nil {
							e.Stack = stackOf[dst].Reference()
						}
						ext[e] = mergeMechanism(ext[e], mechanism)
					case order:
						orders[dst.Name] = mergeMechanism(orders[dst.Name], mechanism)
						deps[dst.Name] = true
					default:
						w := MapWire{Input: input, Component: dst.Name, Output: output}
						wires[w] = mergeMechanism(wires[w], mechanism)
						deps[dst.Name] = true
					}
				}
				dependency := func(to, input, output, mechanism string, order bool) {
					edge(to, input, output, mechanism, order)
					k := [2]string{rel, to}
					if compOf[to] != nil || reported[k] {
						return
					}
					reported[k] = true
					ok := false
					for i, o := range m.Overrides {
						if a := o.Accept; a != nil && a.Unit == to && (a.Component == "" || a.Component == c.Name) {
							ok, accepted[i] = true, true
						}
					}
					if ok {
						m.advise(rel, "dependency", "depends on %s, which is not imported: accepted, the value stays pinned", to)
					} else {
						m.find(rel, "dependency", "depends on %s, which is not imported: import it, or keep the value pinned with the override `- accept: {unit: %s}`", to, to)
					}
				}
				for _, e := range m.unitEdges(u) {
					switch {
					case e.remoteAddress == "":
						dependency(e.to, e.input, e.output, e.mechanism, e.order)
					case compOf[e.to] != nil:
						edge(e.to, e.input, e.output, e.mechanism, e.order)
					default:
						k := [2]string{rel, e.remoteAddress}
						if !reported[k] {
							reported[k] = true
							m.advise(rel, RemoteStateMechanism, "%s has no unique imported backend match: the value stays pinned", e.remoteAddress)
						}
						edge(e.remoteAddress, e.input, e.output, e.mechanism, e.order)
					}
				}
			}
			if !read {
				continue
			}
			c.DependsOn, c.Orders, c.Wires, c.External = nil, nil, nil, nil
			if len(deps) > 0 {
				c.DependsOn = sortedKeys(deps)
			}
			for _, name := range sortedKeys(orders) {
				c.Orders = append(c.Orders, MapOrder{Component: name, Mechanism: orders[name]})
			}
			for w, mechanism := range wires {
				w.Mechanism = mechanism
				c.Wires = append(c.Wires, w)
			}
			for e, mechanism := range ext {
				e.Mechanism = mechanism
				c.External = append(c.External, e)
			}
			sort.Slice(c.Wires, func(i, j int) bool {
				a, b := c.Wires[i], c.Wires[j]
				return a.Input+"\x00"+a.Component+"\x00"+a.Output < b.Input+"\x00"+b.Component+"\x00"+b.Output
			})
			sort.Slice(c.External, func(i, j int) bool {
				a, b := c.External[i], c.External[j]
				return a.Unit+"\x00"+a.Input+"\x00"+a.Output < b.Unit+"\x00"+b.Input+"\x00"+b.Output
			})
		}
	}
	for i, o := range m.Overrides {
		if a := o.Accept; a != nil && compOf[a.Unit] == nil && !accepted[i] {
			m.find(fmt.Sprintf("overrides[%d]", i), "override", "accept: no Component depends on %s", a.Unit)
		}
	}
}

type unitEdge struct {
	to, input, output, mechanism, remoteAddress string
	order                                       bool
}

// unitEdges is the dependency evidence used for grouping and for deriving
// the map's wires. Its destinations are unit paths relative to the base.
func (m *StructureMap) unitEdges(u *TGUnit) []unitEdge {
	byName := map[string]*TGDependency{}
	for _, d := range u.Dependencies {
		byName[d.Name] = d
	}
	var edges []unitEdge
	wired := map[string]bool{}
	for _, w := range inputWires(u) {
		if d := byName[w.dep]; d != nil {
			wired[d.Dir] = true
			edges = append(edges, unitEdge{to: relTo(m.base, d.Dir), input: w.input, output: w.output, mechanism: "dependency"})
		}
	}
	for _, d := range u.Dependencies {
		if !wired[d.Dir] {
			edges = append(edges, unitEdge{to: relTo(m.base, d.Dir), mechanism: "dependency", order: true})
		}
	}
	for _, p := range u.DependsOn {
		edges = append(edges, unitEdge{to: relTo(m.base, p), mechanism: "dependencies", order: true})
	}
	for _, r := range m.stateReads[u.Rel] {
		edges = append(edges, unitEdge{to: m.stateOwners[r.location], input: orDefault(r.input, r.address),
			output: r.output, mechanism: RemoteStateMechanism, remoteAddress: r.address})
	}
	return edges
}

func mergeMechanism(a, b string) string {
	if a == "" {
		return b
	}
	names := appendUnique(strings.Split(a, ","), b)
	sort.Strings(names)
	return strings.Join(names, ",")
}

// reportPinnedWires reports a transition once, when the map changes.
func (m *StructureMap) reportPinnedWires(prev *StructureMap) {
	if prev == nil {
		return
	}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, e := range c.External {
				if e.Order {
					continue
				}
				_, producer := prev.Component(e.Unit)
				if producer == nil {
					continue
				}
				for _, unit := range c.Units {
					_, old := prev.Component(unit)
					if old == nil {
						continue
					}
					if slices.ContainsFunc(old.Wires, func(w MapWire) bool {
						return w.Component == producer.Name && w.Input == e.Input && w.Output == e.Output
					}) {
						m.find(unit, "wiring", "%s/%s input %s from %s is now pinned-external", s.Name, c.Name, e.Input, e.Unit)
						break
					}
				}
			}
		}
	}
}

// derivedOf is the digest of what gtfo derives for a Component.
func derivedOf(c *MapComponent) string {
	fields := []any{c.Source, c.DependsOn, c.Wires, c.External}
	if len(c.Orders) > 0 {
		fields = append(fields, c.Orders)
	}
	b, _ := json.Marshal(fields)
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
			c.Source, c.DependsOn, c.Orders, c.Wires, c.External = was.Source, was.DependsOn, was.Orders, was.Wires, was.External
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
	old.Orders = nil
	old.Wires = slices.DeleteFunc(slices.Clone(c.Wires), func(w MapWire) bool { return w.Mechanism == RemoteStateMechanism })
	for i := range old.Wires {
		old.Wires[i].Mechanism = ""
	}
	for _, e := range c.External {
		if e.Stack != "" && e.Mechanism != RemoteStateMechanism {
			e.Mechanism = ""
			old.External = append(old.External, e)
		}
	}
	return &old
}
