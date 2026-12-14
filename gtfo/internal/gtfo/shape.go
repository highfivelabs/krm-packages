// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// A shape is the multiset of module sources and the directed, labeled
// dependency graph within a directory. Authored Package identities take
// precedence over module-derived identities.
type shape struct {
	*group
	packages []string
	owners   []string
	mixed    bool
	edges    map[[2]int][]shapeEdge
}

type shapeComponent struct {
	name, pkg string
}

type shapeEdge struct {
	input, output string
	order         bool
}

func packageIdentity(u *TGUnit) string {
	if u.Source == "" {
		return u.Dir
	}
	if isLocalSource(u.Source) {
		return localSource(u.Dir, u.Source)
	}
	src, _, _ := strings.Cut(u.Source, "?")
	return strings.TrimSuffix(src, "//")
}

func (m *StructureMap) makeShape(g *group, edges map[string][]unitEdge) *shape {
	s := &shape{group: g, edges: map[[2]int][]shapeEdge{}}
	index := map[string]int{}
	for i, u := range g.units {
		index[u.Rel] = i
		s.packages = append(s.packages, orDefault(m.unitDecisions[u.Rel].Package.Name, packageIdentity(u)))
	}
	for i, u := range g.units {
		for _, e := range edges[u.Rel] {
			j, in := index[e.to]
			if !in || i == j {
				continue
			}
			k := [2]int{i, j}
			label := shapeEdge{input: e.input, output: e.output, order: e.order}
			if !slices.Contains(s.edges[k], label) {
				s.edges[k] = append(s.edges[k], label)
			}
		}
	}
	return s
}

// matchShape gives each unit in a its counterpart in b. For a near match,
// b has exactly one extra unit and the graph among its remaining units
// must match in both directions. An ambiguous or expensive comparison can
// safely fall back to separate stacks.
func matchShape(a, b *shape, extra int) []int {
	if len(b.units)-len(a.units) != extra {
		return nil
	}
	pool := map[string][]int{}
	for j, pkg := range b.packages {
		pool[pkg] = append(pool[pkg], j)
	}
	for _, pkg := range a.packages {
		if len(pool[pkg]) == 0 {
			return nil
		}
	}
	order := make([]int, len(a.units))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		return len(pool[a.packages[order[i]]]) < len(pool[a.packages[order[j]]])
	})
	used, matched := make([]bool, len(b.units)), make([]int, len(a.units))
	sameEdges := func(i, k, j, l int) bool {
		want, got := a.edges[[2]int{i, k}], b.edges[[2]int{j, l}]
		return len(want) == len(got) && !slices.ContainsFunc(want, func(e shapeEdge) bool {
			return !slices.Contains(got, e)
		})
	}
	budget := 10000
	var search func(int) bool
	search = func(depth int) bool {
		if depth == len(order) {
			return true
		}
		i := order[depth]
		for _, j := range pool[a.packages[i]] {
			budget--
			if budget < 0 {
				return false
			}
			if used[j] || slices.ContainsFunc(order[:depth], func(k int) bool {
				return !sameEdges(i, k, j, matched[k]) || !sameEdges(k, i, matched[k], j)
			}) {
				continue
			}
			matched[i], used[j] = j, true
			if search(depth + 1) {
				return true
			}
			used[j] = false
		}
		return false
	}
	if !search(0) {
		return nil
	}
	return matched
}

func isEnvironment(dir string) bool { return envNames[strings.ToLower(path.Base(dir))] }

func shapePeers(a, b *shape) bool {
	// Environment directories can repeat across accounts and regions.
	return path.Dir(a.dir) == path.Dir(b.dir) || isEnvironment(a.dir) && isEnvironment(b.dir)
}

func (m *StructureMap) shapeGroups(units []*TGUnit, scope, labelBase, repository string) []*group {
	direct, candidates := map[string]*group{}, map[string]*group{}
	unitAt := map[string]bool{}
	edges := map[string][]unitEdge{}
	for _, u := range units {
		rel := logicalPath(u.Rel)
		unitAt[rel] = true
		edges[u.Rel] = m.unitEdges(u)
		dir := path.Dir(rel)
		if rel == scope {
			dir = scope
		}
		if direct[dir] == nil {
			direct[dir] = &group{dir: dir, name: groupName(dir)}
		}
		direct[dir].units = append(direct[dir].units, u)
		// A named environment can be a unit itself. Otherwise compare
		// enclosing directories, so roles sharing a module in one stack
		// do not become independent instances just because of that module.
		start := dir
		if isEnvironment(rel) {
			start = rel
		}
		for d := start; d != scope && d != "."; d = path.Dir(d) {
			if candidates[d] == nil {
				candidates[d] = &group{dir: d, name: groupName(d)}
			}
			candidates[d].units = append(candidates[d].units, u)
		}
	}
	var owners map[string][]string
	if len(candidates) > 1 {
		owners = m.shapeUnitOwners(repository)
	}
	var peers []*shape
	for _, dir := range sortedKeys(candidates) {
		g := candidates[dir]
		if len(g.units) == 1 && direct[dir] == nil && !isEnvironment(dir) {
			continue
		}
		s := m.makeShape(g, edges)
		s.mixed = mixedTiers(m.groupKinds(g))
		for _, u := range g.units {
			for _, owner := range owners[u.Rel] {
				s.owners = appendUnique(s.owners, owner)
			}
		}
		sort.Strings(s.owners)
		peers = append(peers, s)
	}
	sort.SliceStable(peers, func(i, j int) bool {
		a, b := peers[i], peers[j]
		if isEnvironment(a.dir) != isEnvironment(b.dir) {
			return isEnvironment(a.dir)
		}
		if len(a.units) != len(b.units) {
			return len(a.units) > len(b.units)
		}
		return strings.Count(a.dir, "/") > strings.Count(b.dir, "/")
	})
	used := map[string]bool{}
	available := func(s *shape) bool {
		return !slices.ContainsFunc(s.units, func(u *TGUnit) bool { return used[u.Rel] })
	}
	take := func(g *group) {
		for _, u := range g.units {
			used[u.Rel] = true
		}
	}
	takenNames := map[string]bool{}
	for _, s := range m.Stacks {
		takenNames[s.Name] = true
	}
	// A pair can also match at an enclosing directory. Report its
	// ownership conflict once.
	reported := map[[2]string]bool{}
	compatible := func(a, b *shape) bool {
		if len(a.owners) <= 1 && len(b.owners) <= 1 &&
			(len(a.owners) == 0 || len(b.owners) == 0 || a.owners[0] == b.owners[0]) {
			return true
		}
		key := [2]string{a.units[0].Rel, b.units[0].Rel}
		if key[0] > key[1] {
			key[0], key[1] = key[1], key[0]
		}
		if !reported[key] {
			reported[key] = true
			teams := slices.Clone(a.owners)
			for _, owner := range b.owners {
				teams = appendUnique(teams, owner)
			}
			sort.Strings(teams)
			m.advise(b.dir, "team-boundary", "%s and %s span multiple explicit Teams (%s): kept separate from a shared template",
				a.dir, b.dir, strings.Join(teams, ", "))
		}
		return false
	}
	var groups []*group
	for i, a := range peers {
		if !available(a) {
			continue
		}
		matches := map[*shape][]int{}
		owner := a
		for _, b := range peers[i+1:] {
			if !available(b) || !shapePeers(a, b) || overlaps(a, b) {
				continue
			}
			if match := matchShape(a, b, 0); match != nil && compatible(owner, b) {
				matches[b] = match
				if len(owner.owners) == 0 && len(b.owners) > 0 {
					owner = b
				}
			}
		}
		if len(matches) == 0 {
			continue
		}
		name, names := m.templateFor(a, matches, peers, takenNames)
		setInstance(a, name, names, a.units, m.Environment, labelBase)
		take(a.group)
		groups = append(groups, a.group)
		for _, b := range peers[i+1:] {
			match := matches[b]
			if match == nil || !available(b) {
				continue
			}
			ordered := make([]*TGUnit, len(match))
			for i, j := range match {
				ordered[i] = b.units[j]
			}
			setInstance(b, name, names, ordered, m.Environment, labelBase)
			take(b.group)
			groups = append(groups, b.group)
		}
		// A possible lifecycle split needs review before suggesting a near match.
		if a.mixed {
			continue
		}
		for _, b := range peers {
			if !b.mixed && available(b) && shapePeers(a, b) && matchShape(a, b, 1) != nil && compatible(owner, b) {
				m.advise(b.dir, "near-match", "one extra unit compared with template %s: review the extra unit before sharing the template", name)
				take(b.group)
				groups = append(groups, m.singleton(b.group))
			}
		}
	}
	for _, dir := range sortedKeys(direct) {
		g := direct[dir]
		g.units = slices.DeleteFunc(g.units, func(u *TGUnit) bool { return used[u.Rel] })
		if len(g.units) == 0 {
			continue
		}
		units := g.units
		g.units = nil
		for _, u := range units {
			rel := logicalPath(u.Rel)
			if rel != dir && !unitAt[dir] && !mixedTiers(m.unitKinds[u.Rel]) {
				g.units = append(g.units, u)
				continue
			}
			groups = append(groups, m.singleton(&group{dir: rel, name: groupName(rel), units: []*TGUnit{u}}))
		}
		if len(g.units) > 0 {
			groups = append(groups, m.singleton(g))
		}
	}
	return groups
}

// shapeUnitOwners includes the owners of already mapped instances. A
// progressive import can reuse a template whose other instances are out of
// scope for this step, so their ownership is part of the comparison.
func (m *StructureMap) shapeUnitOwners(repository string) map[string][]string {
	root := m.base
	if filepath.IsAbs(repository) {
		root = repository
	}
	rules := readCodeOwners(root)
	owners := map[string][]string{}
	for rel, u := range m.units {
		if chosen := m.unitDecisions[rel].Owners; chosen != nil {
			owners[rel] = chosen
			continue
		}
		owner := orDefault(m.unitDecisions[rel].Team, fileOwner(root, u.Dir, rules))
		if owner == "" {
			owner = importTeam(relTo(root, u.Dir), repository, nil)
		}
		if owner != "" {
			owners[rel] = []string{owner}
		}
	}
	templateOwners := map[string][]string{}
	for _, s := range m.Stacks {
		if s.Instance == "" {
			continue
		}
		for _, c := range s.Components {
			for _, rel := range c.Units {
				for _, owner := range owners[rel] {
					templateOwners[s.Name] = appendUnique(templateOwners[s.Name], owner)
				}
			}
		}
	}
	for _, s := range m.Stacks {
		if s.Instance == "" {
			continue
		}
		for _, c := range s.Components {
			for _, rel := range c.Units {
				owners[rel] = templateOwners[s.Name]
			}
		}
	}
	return owners
}

func overlaps(a, b *shape) bool {
	return strings.HasPrefix(a.dir, b.dir+"/") || strings.HasPrefix(b.dir, a.dir+"/")
}

func (m *StructureMap) templateFor(a *shape, matches map[*shape][]int, peers []*shape, taken map[string]bool) (string, []shapeComponent) {
	// Reuse the names of a previously mapped instance when extending its
	// template. Existing Components and hand edits stay in their stacks.
	for _, b := range peers {
		match := matches[b]
		if b != a && match == nil {
			continue
		}
		names := make([]shapeComponent, len(a.units))
		var template *MapStack
		for i := range names {
			j := i
			if match != nil {
				j = match[i]
			}
			s, c := m.Component(b.units[j].Rel)
			if s == nil || s.Instance == "" || len(s.Components) != len(names) || (template != nil && template != s) {
				template = nil
				break
			}
			template, names[i] = s, shapeComponent{name: c.Name, pkg: c.Package}
		}
		if template != nil {
			return template.Name, names
		}
	}
	names := make([]shapeComponent, len(a.units))
	var packages []string
	components := map[string]bool{}
	for i, u := range a.units {
		d := m.unitDecisions[u.Rel]
		names[i] = shapeComponent{
			name: orDefault(d.Component, unused(components, groupComponentName(a.dir, u))),
			pkg:  orDefault(d.Package.Name, packageOf(sourceOf(u, m.base), logicalPath(u.Rel))),
		}
		name := moduleName(orDefault(u.Source, u.Dir))
		if structTfr.MatchString(u.Source) {
			name = packageOf(u.Source, u.Rel)
		}
		packages = appendUnique(packages, orDefault(d.Package.Name, name))
	}
	sort.Strings(packages)
	return unused(taken, pathName(strings.Join(packages, "-"))), names
}

func setInstance(s *shape, name string, names []shapeComponent, ordered []*TGUnit, fallbackEnv, labelBase string) {
	s.name, s.instance = name, pathName(path.Base(s.dir))
	s.env = envOf(s.dir, s.units)
	if isEnvironment(s.dir) {
		s.env = sanitize(path.Base(s.dir))
	}
	if s.env == ImportedEnvironment {
		s.env = fallbackEnv
	}
	s.labels = stackLabels(path.Join(labelBase, s.dir))
	s.components = map[string]shapeComponent{}
	for i, u := range ordered {
		s.components[u.Rel] = names[i]
	}
}

func stackLabels(dir string) map[string]string {
	above := path.Dir(dir)
	if above == "." {
		return nil
	}
	parts := strings.Split(above, "/")
	region := -1
	for i, name := range slices.Backward(parts) {
		if regionShapeRE.MatchString(name) {
			region = i
			break
		}
	}
	account := len(parts) - 1
	if region >= 0 {
		account = region - 1
	}
	labels := map[string]string{}
	for i, name := range parts {
		key := fmt.Sprintf("path-%d", i+1)
		switch i {
		case region:
			key = "region"
		case account:
			key = "account"
		}
		labels[key] = pathName(name)
	}
	return labels
}

func (m *StructureMap) singleton(g *group) *group {
	if env := envOf(g.dir, nil); m.Environment == ImportedEnvironment && env != ImportedEnvironment {
		g.env = env
	}
	return g
}

func (m *StructureMap) reportMixedSingleton(g *group) {
	if !mixedTiers(m.groupKinds(g)) {
		return
	}
	stack, _ := m.Component(g.units[0].Rel)
	if stack == nil || stack.Instance != "" {
		return
	}
	for _, u := range g.units[1:] {
		if other, _ := m.Component(u.Rel); other != stack {
			return
		}
	}
	m.advise(g.dir, "mixed-tiers", "network foundation and application resources appear in this directory: kept one StackInstance; review lifecycle tiers before splitting")
}

func (m *StructureMap) reportMixedTemplates() {
	reported := map[string]bool{}
	for _, stack := range m.Stacks {
		if stack.Instance == "" || reported[stack.Name] {
			continue
		}
		var kinds []string
		for _, component := range stack.Components {
			for _, rel := range component.Units {
				kinds = m.appendUnitKinds(kinds, rel)
			}
		}
		if mixedTiers(kinds) {
			m.advise(stack.Name, "mixed-tiers", "network foundation and application resources share this StackTemplate; review lifecycle tiers before splitting")
			reported[stack.Name] = true
		}
	}
}

func (m *StructureMap) groupKinds(g *group) []string {
	var kinds []string
	for _, u := range g.units {
		kinds = m.appendUnitKinds(kinds, u.Rel)
	}
	return kinds
}

func (m *StructureMap) appendUnitKinds(kinds []string, rel string) []string {
	kinds = append(kinds, m.unitKinds[rel]...)
	if u := m.units[rel]; u != nil && u.Source != "" {
		kinds = append(kinds, moduleName(u.Source))
	}
	return kinds
}

// Names are enough to flag a possible mix, but only authoritative lifecycle
// tier data can justify splitting a root.
func mixedTiers(kinds []string) bool {
	var network, app bool
	for _, k := range kinds {
		app = app || strings.HasSuffix(k, "-app")
		switch k {
		case "vpc", "google_compute_network", "aws_vpc", "azurerm_virtual_network":
			network = true
		case "app", "google_cloud_run_service", "google_cloud_run_v2_service", "aws_lambda_function",
			"azurerm_linux_web_app", "azurerm_windows_web_app", "kubernetes_deployment", "kubernetes_deployment_v1":
			app = true
		}
	}
	return network && app
}
