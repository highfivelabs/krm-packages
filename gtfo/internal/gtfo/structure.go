// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/zclconf/go-cty/cty"
	"sigs.k8s.io/yaml"
)

// The structure map (import/map.yaml): how a Terragrunt estate becomes
// Bundt documents. The default is one Component per Terragrunt unit, its
// module as one Package, one StackInstance per authored stack or inferred
// directory, and a shared StackTemplate when Packages and wiring repeat.
// Never a Component
// or a Package per resource. The default is written out in full, so an
// override is a visible difference, and every later step reads this file
// (BND-469, negotiation points 1, 3, 8 and 9).

// StructureMap is import/map.yaml.
type StructureMap struct {
	Estate string `json:"estate"`
	ImportIdentity
	// Base is the directory every unit path is relative to, itself relative
	// to the map's directory. It does not move as an import grows.
	Base string `json:"base,omitempty"`
	// DecisionDigest marks a generated map and records its local authoring inputs.
	DecisionDigest   string              `json:"decisionDigest,omitempty"`
	DecisionBlockers map[string][]string `json:"decisionBlockers,omitempty"`
	Stacks           []*MapStack         `json:"stacks"`
	// TFCutover maps a unit path to the confirmed inventory state names
	// for the resources it contributes to its Component.
	TFCutover map[string][]string `json:"tfCutover,omitempty"`
	// Overrides change the default; each is one line a reviewer sees.
	Overrides []MapOverride `json:"overrides,omitempty"`
	// Answers settle the converter's questions by id.
	Answers map[string]string `json:"answers,omitempty"`
	// Findings are what the structure step could not place; each says what
	// to change in the map.
	Findings []StructureFinding `json:"findings,omitempty"`
	// Imported are the units gtfo has put in the map: one of them that no
	// Component holds was removed by a person, and stays removed.
	Imported []string `json:"imported,omitempty"`
	// Applied are the overrides the last run applied, so that one removed
	// since is reported: removing an override does not undo it.
	Applied []string `json:"applied,omitempty"`

	// units are the units read, by path: what the edges are derived from.
	units          map[string]*TGUnit
	base           string // the absolute Base
	stateReads     map[string][]remoteRead
	stateOwners    map[string]string
	unitKinds      map[string][]string
	decisions      *Decisions
	unitDecisions  map[string]DirectoryDecision
	stackDecisions map[*MapStack]*ResolvedStack
}

// MapStack is a StackInstance and the name of its StackTemplate.
type MapStack struct {
	// Name names the StackTemplate. Instance defaults to Name on older maps
	// and on stacks with one instance.
	Name        string            `json:"name"`
	Instance    string            `json:"instance,omitempty"`
	Environment string            `json:"environment"`
	Team        string            `json:"team,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	// Stack is the stack file, relative to the estate, for generated units.
	Stack string `json:"stack,omitempty"`
	// Lone marks the stack of one unit imported on its own, which an import
	// of its parent directory combines with its neighbors. It holds the name
	// gtfo gave, with its original environment after @. A renamed stack is
	// the person's own.
	Lone string `json:"lone,omitempty"`
	// Formerly are the names a rename override took away.
	Formerly   []string        `json:"formerly,omitempty"`
	Components []*MapComponent `json:"components"`
}

func (s *MapStack) instanceName() string {
	return orDefault(s.Instance, s.Name)
}

// instanceScope identifies one StackInstance in its Environment.
func (s *MapStack) instanceScope() string {
	return s.instanceName() + "@" + s.Environment
}

// instanceKey keeps the IDs used by older maps and distinguishes instances
// of the same template even when they share an Environment.
func (s *MapStack) instanceKey() string {
	key := s.Name + "@" + s.Environment
	if s.Instance != "" {
		key += ":" + s.Instance
	}
	return key
}

// Reference is used to address a stack in an override or a report.
func (s *MapStack) Reference() string {
	if s.Instance == "" {
		return s.Name
	}
	return s.instanceScope()
}

// MapComponent is one Terragrunt unit (or several, merged).
type MapComponent struct {
	Name string `json:"name"`
	// ID is given at first import and never changes, however the Component
	// is renamed or moved.
	ID       string   `json:"id,omitempty"`
	Formerly []string `json:"formerly,omitempty"`
	// Units are the Terragrunt units (the Terraform states) it holds, by
	// path relative to the estate. A state belongs to one Component unless
	// it is split by an override; a merge puts several in one.
	Units   []string `json:"units"`
	Package string   `json:"package"`
	Chart   string   `json:"chart,omitempty"`
	// PackageVersion is the catalog chart version a package override pins.
	PackageVersion string `json:"packageVersion,omitempty"`
	// PackageStatus is import-only (the default when empty) or qualified,
	// once a fresh-instance render of the Package passes.
	PackageStatus string `json:"packageStatus,omitempty"`
	// Source is the module the unit runs, as written; its version is
	// provenance, never the Package's version.
	Source    string `json:"source,omitempty"`
	SourcePin string `json:"sourcePin,omitempty"`
	// DependsOn are order-only edges inside the StackInstance: the order of
	// a Terragrunt dependencies block or a depends_on, which no value
	// reference of the Component gives (BND-528). An edge to a Component
	// this one also wires from is left out, as its reference orders it; an
	// edge implied only through another Component stays.
	DependsOn []string `json:"dependsOn,omitempty"`
	// Orders records the mechanisms behind order-only edges.
	Orders []MapOrder `json:"orders,omitempty"`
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
	// Derived is a digest of what gtfo derived (source, dependsOn, wires,
	// external), telling a hand edit of them from a change of the units.
	Derived string `json:"derived,omitempty"`
}

// MapMerged is a Component a merge folded into another.
type MapMerged struct {
	ID             string   `json:"id,omitempty"`
	Formerly       []string `json:"formerly,omitempty"`
	PackageStatus  string   `json:"packageStatus,omitempty"`
	Name           string   `json:"name"`
	Units          []string `json:"units"`
	Package        string   `json:"package"`
	PackageVersion string   `json:"packageVersion,omitempty"`
	Source         string   `json:"source,omitempty"`
}

// MapOrder records how one Component orders itself after another.
type MapOrder struct {
	Component string `json:"component"`
	Mechanism string `json:"mechanism"`
}

// MapWire records a read of another Component's output.
type MapWire struct {
	Mechanism string `json:"mechanism,omitempty"`
	Input     string `json:"input"`
	Component string `json:"component"`
	Output    string `json:"output"`
}

// MapExternal is an edge that leaves the StackInstance. Stack is empty when
// the producer is not imported.
type MapExternal struct {
	Mechanism string `json:"mechanism,omitempty"`
	Input     string `json:"input,omitempty"`
	Stack     string `json:"stack"`
	Unit      string `json:"unit"`
	Output    string `json:"output,omitempty"`
	// Order is set when the edge only orders (no input reads it).
	Order  bool   `json:"order,omitempty"`
	Status string `json:"status"` // pinned-external
}

// MapOverride is one change to the structure. Exactly one field is set.
type MapOverride struct {
	// Package names the Package a Component uses instead of the default.
	Package *PackageOverride `json:"package,omitempty"`
	// Merge puts the states of several Components into the first.
	Merge *MergeOverride `json:"merge,omitempty"`
	// Split takes units of a Component out into a new one.
	Split *SplitOverride `json:"split,omitempty"`
	// Move puts a Component in another stack.
	Move *MoveOverride `json:"move,omitempty"`
	// Rename renames a Component, a stack or a Package.
	Rename *RenameOverride `json:"rename,omitempty"`
	// Accept accepts a dependency on a unit that is not imported: the value
	// stays pinned.
	Accept *AcceptOverride `json:"accept,omitempty"`
}

// SplitOverride moves Units of Component into a new Component.
type SplitOverride struct {
	Component string   `json:"component"`
	Units     []string `json:"units"`
	Into      string   `json:"into"`
}

// MoveOverride moves a Component to the stack To, made if there is none.
type MoveOverride struct {
	Component string `json:"component"`
	To        string `json:"to"`
}

// RenameOverride renames one of Component, Stack or Package.
type RenameOverride struct {
	Component string `json:"component,omitempty"`
	Stack     string `json:"stack,omitempty"`
	Package   string `json:"package,omitempty"`
	To        string `json:"to"`
}

// AcceptOverride accepts the dependencies on Unit, of every Component or of
// one.
type AcceptOverride struct {
	Unit      string `json:"unit"`
	Component string `json:"component,omitempty"`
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
	// Accepted findings are listed and do not fail the run.
	Accepted bool   `json:"accepted,omitempty"`
	Guide    string `json:"guide,omitempty"`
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

// Encode is the map as YAML. Display-only links stay out of the file so
// existing versions that read the map with strict decoding can still open it.
func (m *StructureMap) Encode() ([]byte, error) {
	saved := *m
	saved.Findings = slices.Clone(m.Findings)
	for i := range saved.Findings {
		saved.Findings[i].Guide = ""
	}
	b, err := yaml.Marshal(&saved)
	if err == nil && m.DecisionDigest != "" {
		b = append([]byte("# Generated by gtfo from source and .gtfo.yaml files.\n"), b...)
	}
	return b, err
}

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
	if err := m.validateCutover(); err != nil {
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

func (m *StructureMap) validateCutover() error {
	if len(m.TFCutover) == 0 {
		return nil
	}
	units := map[string][]string{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, unit := range c.Units {
				units[unit] = append(units[unit], c.Name)
			}
		}
	}
	for _, unit := range sortedKeys(m.TFCutover) {
		key := fmt.Sprintf("tfCutover[%q]", unit)
		switch len(units[unit]) {
		case 0:
			return fmt.Errorf("%s: unknown unit", key)
		case 1:
		default:
			return fmt.Errorf("%s: more than one Component holds this unit", key)
		}
		if name := units[unit][0]; !validCutoverToken(name) {
			return fmt.Errorf("%s: invalid Component name %q", key, name)
		}
		if len(m.TFCutover[unit]) == 0 {
			return fmt.Errorf("%s: give at least one inventory state name", key)
		}
		seen := map[string]bool{}
		for _, state := range m.TFCutover[unit] {
			if !validCutoverToken(state) {
				return fmt.Errorf("%s: invalid state name %q", key, state)
			}
			if seen[state] {
				return fmt.Errorf("%s: duplicate state name %q", key, state)
			}
			seen[state] = true
		}
	}
	return nil
}

// These separators have meaning in hfl.dev/tf-cutover and cannot be
// escaped. Preserve the rest of the name exactly as inventory records it.
func validCutoverToken(s string) bool {
	return s != "" && strings.TrimSpace(s) == s &&
		!strings.ContainsAny(s, ",=+") && !strings.ContainsFunc(s, unicode.IsControl)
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

// pruneWired drops the order-only edges that a direct wire of the Component
// already gives (BND-528 Q5). A transitive edge stays.
func (c *MapComponent) pruneWired() {
	wired := map[string]bool{}
	for _, w := range c.Wires {
		wired[w.Component] = true
	}
	c.DependsOn = slices.DeleteFunc(c.DependsOn, func(d string) bool { return wired[d] })
	c.Orders = slices.DeleteFunc(c.Orders, func(o MapOrder) bool { return wired[o.Component] })
	if len(c.DependsOn) == 0 {
		c.DependsOn = nil
	}
	if len(c.Orders) == 0 {
		c.Orders = nil
	}
}
