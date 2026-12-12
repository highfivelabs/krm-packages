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
	"regexp"
	"sort"
	"strings"

	"github.com/zclconf/go-cty/cty"
	"sigs.k8s.io/yaml"
)

// The structure map (import/map.yaml): how a Terragrunt estate becomes
// Bundt documents. The default is one Component per Terragrunt unit, its
// module as one Package, and the wiring layer (a terragrunt.stack.hcl, or
// for plain roots the directory two levels down) as one StackTemplate with
// one StackInstance, for the environment its path names. Never a Component
// or a Package per resource. The default is written out in full, so an
// override is a visible difference, and every later step reads this file
// (BND-469, negotiation points 1, 3, 8 and 9).

// StructureMap is import/map.yaml.
type StructureMap struct {
	Estate string      `json:"estate"`
	Stacks []*MapStack `json:"stacks"`
	// Overrides change the default; each is one line a reviewer sees.
	Overrides []MapOverride `json:"overrides,omitempty"`
	// Answers settle the converter's questions by id.
	Answers map[string]string `json:"answers,omitempty"`
	// Findings are what the structure step could not place; each says what
	// to change in the map.
	Findings []StructureFinding `json:"findings,omitempty"`
}

// MapStack is one StackTemplate and its StackInstance.
type MapStack struct {
	// Name is the StackTemplate's and the StackInstance's name.
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// Stack is the stack file, relative to the estate; empty for a plain
	// root (units with no stack file above them).
	Stack      string          `json:"stack,omitempty"`
	Components []*MapComponent `json:"components"`
}

// MapComponent is one Terragrunt unit (or several, merged).
type MapComponent struct {
	Name string `json:"name"`
	// Units are the Terragrunt units (the Terraform states) it holds, by
	// path relative to the estate. A state belongs to one Component unless
	// it is split by an override; a merge puts several in one.
	Units   []string `json:"units"`
	Package string   `json:"package"`
	// PackageVersion is the catalog chart version a package override pins.
	PackageVersion string `json:"packageVersion,omitempty"`
	// PackageStatus is import-only (the default when empty) or qualified,
	// once a fresh-instance render of the Package passes.
	PackageStatus string `json:"packageStatus,omitempty"`
	// Source is the module the unit runs, as written; its version is
	// provenance, never the Package's version.
	Source string `json:"source,omitempty"`
	// DependsOn are order-only edges inside the StackInstance.
	DependsOn []string `json:"dependsOn,omitempty"`
	// Merged keeps what each merged-in Component ran: the target's Package
	// and Source are its own.
	Merged []MapMerged `json:"merged,omitempty"`
	// Wires are inputs that read another Component's output in the same
	// StackInstance: a reference, not a literal.
	Wires []MapWire `json:"wires,omitempty"`
	// External are the edges that leave the StackInstance. A reference may
	// name only a Component of its own StackTemplate, so these stay literal,
	// marked pinned-external, with the producer to refresh them from.
	External []MapExternal `json:"external,omitempty"`
}

// MapMerged is a Component a merge folded into another.
type MapMerged struct {
	Name           string   `json:"name"`
	Units          []string `json:"units"`
	Package        string   `json:"package"`
	PackageVersion string   `json:"packageVersion,omitempty"`
	Source         string   `json:"source,omitempty"`
}

// MapWire is an input read from another Component's output.
type MapWire struct {
	Input     string `json:"input"`
	Component string `json:"component"`
	Output    string `json:"output"`
}

// MapExternal is an edge that leaves the StackInstance.
type MapExternal struct {
	Input  string `json:"input,omitempty"`
	Stack  string `json:"stack"`
	Unit   string `json:"unit"`
	Output string `json:"output,omitempty"`
	// Order is set when the edge only orders (no input reads it).
	Order  bool   `json:"order,omitempty"`
	Status string `json:"status"` // pinned-external
}

// MapOverride is one change to the default structure. Exactly one field is set.
type MapOverride struct {
	// Package names the Package a Component uses instead of the default.
	Package *PackageOverride `json:"package,omitempty"`
	// Merge puts the states of several Components into the first.
	Merge *MergeOverride `json:"merge,omitempty"`
}

// PackageOverride sets a Component's Package (name, and version when it is
// a catalog chart).
type PackageOverride struct {
	Component string `json:"component"`
	Use       struct {
		Name    string `json:"name"`
		Version string `json:"version,omitempty"`
		Status  string `json:"status,omitempty"`
	} `json:"use"`
}

// MergeOverride merges Components of one stack into one.
type MergeOverride struct {
	Into       string   `json:"into"`
	Components []string `json:"components"`
}

// StructureFinding is something the structure could not settle.
type StructureFinding struct {
	Source string `json:"source"`
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

// Structure writes the default structure of a read estate.
func Structure(estate string, units []*TGUnit, estateDir string) (*StructureMap, error) {
	root, err := filepath.Abs(estateDir)
	if err != nil {
		return nil, err
	}
	// The directories holding a terragrunt.stack.hcl, by logical path, and
	// each one's file.
	stackFiles := map[string]bool{}
	stackPath := map[string]string{}
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".terragrunt-cache" || d.Name() == ".terraform" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "terragrunt.stack.hcl" {
			rel, _ := filepath.Rel(root, filepath.Dir(p))
			file := filepath.ToSlash(rel) + "/terragrunt.stack.hcl"
			dir := logicalPath(filepath.ToSlash(rel))
			if was := stackPath[dir]; was == "" || len(file) < len(was) {
				stackFiles[dir], stackPath[dir] = true, file
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	sorted := append([]*TGUnit(nil), units...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Rel < sorted[j].Rel })
	m := &StructureMap{Estate: estate}
	stacks := map[string]*MapStack{}
	stackOf := map[string]*MapStack{} // unit dir -> stack
	compOf := map[string]*MapComponent{}
	unitOf := map[string]*TGUnit{}
	stackNames := map[string]bool{}
	compNames := map[*MapStack]map[string]bool{}
	for _, u := range sorted {
		rel := logicalPath(u.Rel)
		dir, file := stackDir(rel, stackFiles)
		st := stacks[dir]
		if st == nil {
			env, _, _ := strings.Cut(dir, "/")
			st = &MapStack{Name: unused(stackNames, pathName(dir)), Environment: sanitize(env)}
			if file {
				st.Stack = stackPath[dir]
			}
			stacks[dir] = st
			m.Stacks = append(m.Stacks, st)
		}
		name := strings.TrimPrefix(strings.TrimPrefix(rel, dir), "/")
		if name == "" {
			name = filepath.Base(u.Dir)
		}
		name = pathName(name)
		if compNames[st] == nil {
			compNames[st] = map[string]bool{}
		}
		name = unused(compNames[st], name)
		src := sourceOf(u, root)
		c := &MapComponent{Name: name, Units: []string{u.Rel}, Package: packageOf(src, rel), Source: src}
		st.Components = append(st.Components, c)
		stackOf[u.Dir] = st
		compOf[u.Dir] = c
		unitOf[u.Dir] = u
	}

	// Edges: a dependency block or a dependencies path, inside the stack a
	// reference or an order; across stacks, pinned-external.
	for _, u := range sorted {
		st, c := stackOf[u.Dir], compOf[u.Dir]
		wires := inputWires(u)
		seen := map[string]bool{}
		edge := func(depDir, input, output string, order bool) {
			dst, ok := compOf[depDir]
			if !ok {
				m.Findings = append(m.Findings, StructureFinding{Source: u.Rel, Type: "dependency", Reason: fmt.Sprintf("depends on %s, which is no unit of this estate; add it to the estate or pin the value by hand", relTo(root, depDir))})
				return
			}
			if stackOf[depDir] == st {
				if order {
					if !seen["order:"+dst.Name] {
						seen["order:"+dst.Name] = true
						c.DependsOn = appendUnique(c.DependsOn, dst.Name)
					}
					return
				}
				c.Wires = append(c.Wires, MapWire{Input: input, Component: dst.Name, Output: output})
				c.DependsOn = appendUnique(c.DependsOn, dst.Name)
				return
			}
			c.External = append(c.External, MapExternal{Input: input, Stack: stackOf[depDir].Name, Unit: unitOf[depDir].Rel, Output: output, Order: order, Status: "pinned-external"})
		}
		deps := map[string]*TGDependency{}
		for _, d := range u.Dependencies {
			deps[d.Name] = d
		}
		wired := map[string]bool{}
		for _, w := range wires {
			d := deps[w.dep]
			if d == nil {
				continue
			}
			wired[d.Dir] = true
			edge(d.Dir, w.input, w.output, false)
		}
		for _, d := range u.Dependencies {
			if !wired[d.Dir] {
				edge(d.Dir, "", "", true)
			}
		}
		for _, p := range u.DependsOn {
			edge(p, "", "", true)
		}
		sort.Slice(c.Wires, func(i, j int) bool {
			a, b := c.Wires[i], c.Wires[j]
			return a.Input+"\x00"+a.Component+"\x00"+a.Output < b.Input+"\x00"+b.Component+"\x00"+b.Output
		})
		sort.Slice(c.External, func(i, j int) bool {
			a, b := c.External[i], c.External[j]
			return a.Unit+"\x00"+a.Input+"\x00"+a.Output < b.Unit+"\x00"+b.Input+"\x00"+b.Output
		})
		sort.Strings(c.DependsOn)
	}
	sort.Slice(m.Stacks, func(i, j int) bool { return m.Stacks[i].Name < m.Stacks[j].Name })
	return m, nil
}

// unused takes name, or name with the first number that makes it one no
// earlier unit (in path order) took: two paths can sanitize to one name.
func unused(taken map[string]bool, name string) string {
	n := name
	for i := 2; taken[n]; i++ {
		n = fitName(name, fmt.Sprintf("-%d", i))
	}
	taken[n] = true
	return n
}

// stackDir is the directory whose terragrunt.stack.hcl holds a unit (the
// nearest one above it), or for a plain root the first two path segments.
func stackDir(rel string, stackFiles map[string]bool) (string, bool) {
	for d := path_dir(rel); d != "." && d != ""; d = path_dir(d) {
		if stackFiles[d] {
			return d, true
		}
	}
	parts := strings.Split(rel, "/")
	if len(parts) > 2 {
		return strings.Join(parts[:2], "/"), false
	}
	if len(parts) == 2 {
		return parts[0], false
	}
	return "root", false
}

func path_dir(p string) string {
	i := strings.LastIndex(p, "/")
	if i < 0 {
		return ""
	}
	return p[:i]
}

func relTo(root, dir string) string {
	if r, err := filepath.Rel(root, dir); err == nil {
		return filepath.ToSlash(r)
	}
	return dir
}

func appendUnique(l []string, s string) []string {
	for _, x := range l {
		if x == s {
			return l
		}
	}
	return append(l, s)
}

var structTfr = regexp.MustCompile(`^tfr:///([^?]+)(\?.*)?$`)

// logicalPath is a path without the .terragrunt-stack folders Terragrunt
// generates a stack's units into: they name nothing.
func logicalPath(rel string) string {
	var keep []string
	for _, p := range strings.Split(rel, "/") {
		if p != ".terragrunt-stack" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, "/")
}

// pathName is the name a path gives a stack, Component or Package. One cut
// at 63 characters ends in a hash of the whole, so two that share their
// start stay distinct, and neither depends on the other being there.
func pathName(p string) string {
	whole := sanitizeWhole(strings.ReplaceAll(p, "/", "-"))
	if len(whole) <= 63 {
		return whole
	}
	h := sha256.Sum256([]byte(whole))
	return fitName(whole, "-"+hex.EncodeToString(h[:3]))
}

// sourceOf is the unit's module source as written, except that a local
// module written as a path of this machine is written relative to the tree,
// so the map can be committed and shared.
func sourceOf(u *TGUnit, root string) string {
	src := strings.TrimSpace(u.Source)
	path := strings.TrimPrefix(src, "file://")
	if !filepath.IsAbs(path) {
		return src
	}
	path, query, hasQuery := strings.Cut(path, "?")
	sub := ""
	if i := strings.LastIndex(path, "//"); i > 0 {
		path, sub = path[:i], strings.Trim(path[i+2:], "/")
	}
	rel := relTo(root, filepath.Clean(path))
	if rel != ".." && !strings.HasPrefix(rel, "../") {
		rel = "./" + rel
	}
	if sub != "" {
		rel += "//" + sub
	}
	if hasQuery {
		rel += "?" + query
	}
	return rel
}

// packageOf names the Package for a unit: one per module source, never per
// resource and never per version. A local module is named by its path
// under terraform/; a registry module by its namespace, name and provider;
// a git module by its repository and subdirectory. A unit that runs the
// .tf files of its own directory (rel) is its own Package.
func packageOf(src, rel string) string {
	switch {
	case src == "":
		return pathName(rel)
	case structTfr.MatchString(src):
		return pathName(structTfr.FindStringSubmatch(src)[1])
	case strings.HasPrefix(src, "git::") || strings.HasPrefix(src, "git@") || strings.HasPrefix(src, "github.com/") || strings.Contains(src, "://"):
		s, _, _ := strings.Cut(strings.TrimPrefix(src, "git::"), "?")
		if i := strings.Index(s, "://"); i >= 0 {
			s = s[i+3:]
		}
		// A trailing // names no subdirectory.
		base, sub, _ := strings.Cut(strings.TrimRight(s, "/"), "//")
		parts := strings.Split(strings.TrimSuffix(base, ".git"), "/")
		name := parts[len(parts)-1]
		if sub != "" {
			name += "-" + sub
		}
		return pathName(name)
	}
	// local: the path after the last double slash, else the last two segments.
	src, _, _ = strings.Cut(src, "?")
	src = strings.TrimRight(src, "/")
	if i := strings.LastIndex(src, "//"); i >= 0 {
		return pathName(strings.Trim(src[i+2:], "/"))
	}
	parts := strings.Split(strings.Trim(filepath.ToSlash(src), "/"), "/")
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	return pathName(strings.Join(parts, "-"))
}

type inputWire struct{ input, dep, output string }

// inputWires lists the unit's inputs that read a dependency's output: the
// markers the reader left in the evaluated inputs.
func inputWires(u *TGUnit) []inputWire {
	var out []inputWire
	for _, k := range sortedCtyKeys(u.Inputs) {
		seen := map[string]bool{}
		_ = cty.Walk(u.Inputs[k], func(_ cty.Path, v cty.Value) (bool, error) {
			if v.IsNull() || !v.IsKnown() || v.Type() != cty.String || !strings.Contains(v.AsString(), depMark) {
				return true, nil
			}
			s := v.AsString()
			for {
				i := strings.Index(s, depMark)
				if i < 0 {
					break
				}
				j := strings.Index(s[i+1:], depMark)
				if j < 0 {
					break
				}
				parts := strings.SplitN(s[i+1:i+1+j], "\x1f", 2)
				if len(parts) == 2 && !seen[parts[0]+"\x00"+parts[1]] {
					seen[parts[0]+"\x00"+parts[1]] = true
					out = append(out, inputWire{input: k, dep: parts[0], output: parts[1]})
				}
				s = s[i+1+j+1:]
			}
			return true, nil
		})
	}
	return out
}

// Apply applies the map's overrides to its default structure. A package
// override renames a Component's Package; a merge folds Components of one
// stack into the first, keeping every unit (every state stays on the ledger
// under it) and every edge. An override that names nothing in the map is a
// finding, never ignored.
func (m *StructureMap) Apply() {
	find := func(name string) (*MapStack, *MapComponent) {
		for _, s := range m.Stacks {
			for _, c := range s.Components {
				if c.Name == name {
					return s, c
				}
			}
		}
		return nil, nil
	}
	for i, o := range m.Overrides {
		src := fmt.Sprintf("overrides[%d]", i)
		switch {
		case o.Package != nil:
			_, c := find(o.Package.Component)
			if c == nil {
				m.Findings = append(m.Findings, StructureFinding{src, "override", "package: no component " + o.Package.Component})
				continue
			}
			if err := checkPackageStatus(o.Package.Use.Status); err != nil {
				m.Findings = append(m.Findings, StructureFinding{src, "override", "package " + o.Package.Component + ": " + err.Error()})
				continue
			}
			c.Package = o.Package.Use.Name
			c.PackageVersion = o.Package.Use.Version
			c.PackageStatus = o.Package.Use.Status
		case o.Merge != nil:
			st, into := find(o.Merge.Into)
			if into == nil {
				m.Findings = append(m.Findings, StructureFinding{src, "override", "merge: no component " + o.Merge.Into})
				continue
			}
			snap, _ := json.Marshal(m.Stacks)
			for _, n := range o.Merge.Components {
				st2, c := find(n)
				if c == nil || st2 != st || c == into {
					m.Findings = append(m.Findings, StructureFinding{src, "override", fmt.Sprintf("merge: %s is no other component of stack %s", n, st.Name)})
					continue
				}
				m.mergeInto(st, into, c)
			}
			if cyc := componentCycle(st); len(cyc) > 0 {
				var prev []*MapStack
				if json.Unmarshal(snap, &prev) == nil {
					m.Stacks = prev
				}
				m.Findings = append(m.Findings, StructureFinding{src, "override", fmt.Sprintf("merge into %s refused: it makes a dependency cycle among %s in stack %s, and Bundt blocks a cycle; merge the whole cycle or none of it", o.Merge.Into, strings.Join(cyc, ", "), st.Name)})
			}
		default:
			m.Findings = append(m.Findings, StructureFinding{src, "override", "an override sets package or merge; others (split, move) are not applied yet"})
		}
	}
}

func (m *StructureMap) mergeInto(st *MapStack, into, c *MapComponent) {
	into.Merged = append(into.Merged, MapMerged{Name: c.Name, Units: c.Units, Package: c.Package, PackageVersion: c.PackageVersion, Source: c.Source})
	into.Merged = append(into.Merged, c.Merged...)
	into.Units = append(into.Units, c.Units...)
	for _, d := range c.DependsOn {
		if d != into.Name {
			into.DependsOn = appendUnique(into.DependsOn, d)
		}
	}
	into.Wires = append(into.Wires, c.Wires...)
	into.External = append(into.External, c.External...)
	var keep []*MapComponent
	for _, x := range st.Components {
		if x != c {
			keep = append(keep, x)
		}
	}
	st.Components = keep
	// Everything that pointed at the merged Component points at the target;
	// an edge between the two becomes internal.
	for _, s := range m.Stacks {
		for _, x := range s.Components {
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
				if w.Component == x.Name {
					continue
				}
				ws = append(ws, w)
			}
			x.Wires = ws
		}
	}
}

// Component finds the Component that holds a unit's state.
func (m *StructureMap) Component(unit string) (*MapStack, *MapComponent) {
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, u := range c.Units {
				if u == unit {
					return s, c
				}
			}
		}
	}
	return nil, nil
}

// Encode is the map as YAML.
func (m *StructureMap) Encode() ([]byte, error) { return yaml.Marshal(m) }

// ReadMap reads import/map.yaml.
func ReadMap(path string) (*StructureMap, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m StructureMap
	if err := yaml.UnmarshalStrict(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			if err := checkPackageStatus(c.PackageStatus); err != nil {
				return nil, fmt.Errorf("%s: %s/%s: %w", path, s.Name, c.Name, err)
			}
		}
	}
	for i, o := range m.Overrides {
		if o.Package != nil {
			if err := checkPackageStatus(o.Package.Use.Status); err != nil {
				return nil, fmt.Errorf("%s: overrides[%d]: %w", path, i, err)
			}
		}
	}
	return &m, nil
}

// checkPackageStatus accepts a Package's status: empty, import-only or
// qualified.
func checkPackageStatus(s string) error {
	switch s {
	case "", StatusImportOnly, StatusQualified:
		return nil
	}
	return fmt.Errorf("packageStatus %q is neither %s nor %s", s, StatusImportOnly, StatusQualified)
}

// Counts: components, packages and edges that leave their StackInstance.
func (m *StructureMap) Counts() (components, packages, external int) {
	pk := map[string]bool{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			components++
			pk[c.Package] = true
			for _, e := range c.External {
				if !e.Order {
					external++
				}
			}
		}
	}
	return components, len(pk), external
}

// componentCycle returns the sorted names of one dependency cycle among a
// stack's Components (dependsOn and wires both count), or nil.
func componentCycle(st *MapStack) []string {
	deps := map[string][]string{}
	for _, c := range st.Components {
		deps[c.Name] = append(deps[c.Name], c.DependsOn...)
		for _, w := range c.Wires {
			deps[c.Name] = append(deps[c.Name], w.Component)
		}
	}
	state := map[string]int{}
	var stack, found []string
	var visit func(string) bool
	visit = func(n string) bool {
		state[n] = 1
		stack = append(stack, n)
		for _, d := range deps[n] {
			if _, in := deps[d]; !in {
				continue
			}
			if state[d] == 1 {
				for i, s := range stack {
					if s == d {
						found = append([]string(nil), stack[i:]...)
					}
				}
				return true
			}
			if state[d] == 0 && visit(d) {
				return true
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = 2
		return false
	}
	for _, c := range st.Components {
		if state[c.Name] == 0 && visit(c.Name) {
			sort.Strings(found)
			return found
		}
	}
	return nil
}
