// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// DirectoryDecision is the effective decision at one repository-relative directory.
type DirectoryDecision struct {
	DecisionFile
	Stack *ResolvedStack
}

// ResolvedStack is one boundary with zero or more discovered directories.
type ResolvedStack struct {
	StackDecision
	Dir    string
	index  int            // index in stacks, or -1 for a singular or implicit boundary
	origin *ResolvedStack // original declaration when narrowed below it
}

type decisionDeclaration struct {
	decision *ResolvedStack
	scope    map[string]bool
}

type decisionSource struct {
	DecisionFile
	raw   []byte
	scope map[string]bool
}

type Decisions struct {
	Root  string
	byDir map[string]DirectoryDecision
	files map[string]decisionSource
	// Digest identifies the authoring inputs in generated maps.
	Digest string
}

// At returns an empty decision for paths outside the tree.
func (d *Decisions) At(dir string) DirectoryDecision {
	return d.byDir[dir]
}

// ReadDecisions indexes regular directories and resolves their .gtfo.yaml files
// from the root down. Symlinks are excluded from the authoring tree.
func ReadDecisions(root string) (*Decisions, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	d := &Decisions{Root: root, files: map[string]decisionSource{}, byDir: map[string]DirectoryDecision{}}
	var dirs []string
	configs := map[string]bool{}
	err = filepath.WalkDir(root, func(p string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		dir := relTo(root, p)
		if entry.IsDir() {
			switch entry.Name() {
			case ".git", ".worktrees", ".terraform", ".terragrunt-cache", ".coord":
				if dir != "." {
					return fs.SkipDir
				}
			}
			dirs = append(dirs, dir)
			return nil
		}
		if entry.Name() == legacyFilename {
			return fmt.Errorf("%s: gtfo decisions files are named %s; rename it", dir, decisionFilename)
		}
		if !entry.Type().IsRegular() {
			if entry.Name() == decisionFilename {
				return fmt.Errorf("%s must be a regular file", dir)
			}
			return nil
		}
		if entry.Name() == "terragrunt.hcl" || isRootFile(entry.Name()) {
			configs[path.Dir(dir)] = true
		}
		if entry.Name() != decisionFilename {
			return nil
		}
		dir = path.Dir(dir)
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		f, err := parseDecisionFile(b, dir == ".")
		if err != nil {
			return fmt.Errorf("%s: %w", path.Join(dir, decisionFilename), err)
		}
		d.files[dir] = decisionSource{DecisionFile: f, raw: b}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(d.files) == 0 {
		return d, nil
	}
	if _, ok := d.files["."]; !ok {
		return nil, fmt.Errorf("root .gtfo.yaml must declare apiVersion and kind")
	}
	sortDirs := func(a, b string) int {
		return strings.Count(a, "/") - strings.Count(b, "/")
	}
	files := sortedKeys(d.files)
	slices.SortStableFunc(files, sortDirs)
	hash := sha256.New()
	claims := map[string]*ResolvedStack{}
	var declared []decisionDeclaration
	for _, dir := range files {
		f := d.files[dir]
		fmt.Fprintf(hash, "%q %d\n", path.Join(dir, decisionFilename), len(f.raw))
		hash.Write(f.raw)
		f.scope, err = decisionScope(dirs, dir, f.Include)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path.Join(dir, decisionFilename), err)
		}
		d.files[dir] = f
		for _, at := range sortedKeys(f.scope) {
			value := d.byDir[at]
			applySettings(&value.DecisionFile, f.DecisionFile, at == dir)
			d.byDir[at] = value
		}
		specs := f.Stacks
		if f.Stack != nil {
			specs = []*StackDecision{f.Stack}
		} else if len(specs) == 0 && dir != "." && f.Package == (PackageDecision{}) &&
			f.Component == "" && f.ComponentID == "" && !configs[dir] && claims[dir] == nil {
			// A decision file above roots establishes a boundary by its location.
			for at := range f.scope {
				if configs[at] && at != dir {
					specs = []*StackDecision{{}}
					break
				}
			}
		}
		var current []decisionDeclaration
		for i, spec := range specs {
			resolved, err := resolveDeclaration(dir, spec, f, dirs, declared, claims)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path.Join(dir, decisionFilename), err)
			}
			resolved.decision.index = -1
			if f.Stacks != nil {
				resolved.decision.index = i
			}
			current = append(current, resolved)
		}
		declared = append(declared, current...)
	}
	for _, dir := range dirs {
		v := d.byDir[dir]
		v.Stack = claims[dir]
		if v.Stack != nil {
			if name := v.Stack.Components[dir]; name != "" {
				if v.Component != "" && name != v.Component {
					return nil, fmt.Errorf("%s: component %q conflicts with stack membership name %q", dir, v.Component, name)
				}
				v.Component = name
			}
		}
		if err := validateResolved(dir, v, configs[dir]); err != nil {
			return nil, err
		}
		d.byDir[dir] = v
	}
	d.Digest = hex.EncodeToString(hash.Sum(nil))
	return d, nil
}

func validateResolved(dir string, d DirectoryDecision, unit bool) error {
	targets := map[DecisionTarget]bool{}
	for _, addr := range sortedKeys(d.Objects) {
		for _, target := range d.Objects[addr] {
			if targets[target] {
				return fmt.Errorf("%s: duplicate resolved object target %+v", dir, target)
			}
			targets[target] = true
		}
	}
	switch d.Status {
	case "proved", "cut-over":
		if d.Evidence.Manifest == "" || d.Evidence.Digest == "" || d.Evidence.Receipt == "" || len(d.Pending) != 0 {
			return fmt.Errorf("%s: %s requires pinned evidence, a receipt and no pending decisions", dir, d.Status)
		}
		if d.Status == "cut-over" && unit && len(d.StateOwners) == 0 {
			return fmt.Errorf("%s: cut-over requires stateOwners", dir)
		}
	}
	return nil
}

func applySettings(dst *DecisionFile, src DecisionFile, local bool) {
	dst.Status = orDefault(src.Status, dst.Status)
	dst.Team = orDefault(src.Team, dst.Team)
	dst.Environment = orDefault(src.Environment, dst.Environment)
	dst.NamePrefix = orDefault(src.NamePrefix, dst.NamePrefix)
	if src.Owners != nil {
		dst.Owners = src.Owners
	}
	dst.Evidence.Manifest = orDefault(src.Evidence.Manifest, dst.Evidence.Manifest)
	dst.Evidence.Digest = orDefault(src.Evidence.Digest, dst.Evidence.Digest)
	dst.Evidence.Receipt = orDefault(src.Evidence.Receipt, dst.Evidence.Receipt)
	dst.Bindings = mergeDecisions(dst.Bindings, src.Bindings)
	dst.SourcePins = mergeDecisions(dst.SourcePins, src.SourcePins)
	dst.Pending = mergeDecisions(dst.Pending, src.Pending)
	dst.Package.Name = orDefault(src.Package.Name, dst.Package.Name)
	dst.Package.Chart = orDefault(src.Package.Chart, dst.Package.Chart)
	dst.Package.Version = orDefault(src.Package.Version, dst.Package.Version)
	if local {
		dst.Component, dst.ComponentID = src.Component, src.ComponentID
		dst.StateOwners, dst.Objects, dst.Rules = src.StateOwners, src.Objects, src.Rules
	}
}

func mergeDecisions[V any](a, b map[string]V) map[string]V {
	if len(b) == 0 {
		return a
	}
	out := make(map[string]V, len(a)+len(b))
	maps.Copy(out, a)
	maps.Copy(out, b)
	return out
}

func resolveDeclaration(dir string, s *StackDecision, f decisionSource, dirs []string, parents []decisionDeclaration, claims map[string]*ResolvedStack) (decisionDeclaration, error) {
	value := *s
	value.Components = map[string]string{}
	scope := f.scope
	var err error
	switch {
	case s.Include != nil:
		scope, err = decisionScope(dirs, dir, s.Include)
		if err != nil {
			return decisionDeclaration{}, err
		}
	case s.Components != nil:
		scope = map[string]bool{}
	}
	for _, p := range sortedKeys(s.Components) {
		at := path.Join(dir, p)
		if !decisionPath(p) || s.Components[p] == "" {
			return decisionDeclaration{}, fmt.Errorf("invalid component path or name %q", p)
		}
		matches := []string{at}
		if !slices.Contains(dirs, at) {
			matches = nil
			for _, candidate := range dirs {
				if logicalPath(candidate) == at {
					matches = append(matches, candidate)
				}
			}
			if len(matches) > 1 {
				return decisionDeclaration{}, fmt.Errorf("component path %q matches several generated directories", p)
			}
			if len(matches) == 0 && !slices.Contains(f.Pending["stack"], "generatedUnits") {
				return decisionDeclaration{}, fmt.Errorf("component path %q is not a directory", p)
			}
		}
		for _, matched := range matches {
			if s.Include == nil {
				scope[matched] = true
			} else if !scope[matched] {
				return decisionDeclaration{}, fmt.Errorf("component %q widens the StackInstance include", p)
			}
			value.Components[matched] = s.Components[p]
		}
	}
	// All StackInstances from the same ancestor file form the limit at that
	// level. Apply each level so a descendant cannot undo a narrowing.
	limits := map[string]map[string]bool{}
	for _, p := range parents {
		if within(p.decision.Dir, dir) && p.decision.Dir != dir &&
			(s.Instance == "" || p.decision.Instance == s.Instance || p.decision.Instance == "" && scopeOverlap(p.scope, scope)) {
			if limits[p.decision.Dir] == nil {
				limits[p.decision.Dir] = map[string]bool{}
			}
			maps.Copy(limits[p.decision.Dir], p.scope)
		}
	}
	for _, at := range sortedKeys(scope) {
		if !f.scope[at] && slices.Contains(dirs, at) {
			return decisionDeclaration{}, fmt.Errorf("StackInstance widens the file scope at %s", at)
		}
		for _, ancestor := range sortedKeys(limits) {
			if !limits[ancestor][at] {
				return decisionDeclaration{}, fmt.Errorf("StackInstance widens the boundary at %s to %s", ancestor, at)
			}
		}
	}
	var parent *ResolvedStack
	for _, at := range sortedKeys(scope) {
		old := claims[at]
		if old == nil {
			continue
		}
		if old.Dir == dir || s.Instance != "" && old.Instance != "" && old.Instance != s.Instance ||
			s.Template != "" && old.Template != "" && old.Template != s.Template ||
			s.Environment != "" && old.Environment != "" && old.Environment != s.Environment ||
			parent != nil && old != parent {
			return decisionDeclaration{}, fmt.Errorf("%s is claimed by two StackInstances (%s in %s and %s in %s)", at,
				orDefault(old.Instance, orDefault(old.Template, groupName(old.Dir))), path.Join(old.Dir, decisionFilename),
				orDefault(s.Instance, orDefault(s.Template, groupName(dir))), path.Join(dir, decisionFilename))
		}
		parent = old
	}
	if parent != nil {
		value.Instance = orDefault(value.Instance, parent.Instance)
		value.Template = orDefault(value.Template, parent.Template)
		value.Environment = orDefault(value.Environment, parent.Environment)
		value.Team = orDefault(value.Team, parent.Team)
		for at, old := range claims {
			if old != parent || !within(dir, at) {
				continue
			}
			delete(claims, at)
			if scope[at] && value.Components[at] == "" && parent.Components[at] != "" {
				value.Components[at] = parent.Components[at]
			}
		}
	}
	stack := &ResolvedStack{StackDecision: value, Dir: dir}
	if parent != nil && value.Instance == parent.Instance {
		stack.origin = parent
		if parent.origin != nil {
			stack.origin = parent.origin
		}
	}
	for at := range scope {
		claims[at] = stack
	}
	return decisionDeclaration{decision: stack, scope: scope}, nil
}

func scopeOverlap(a, b map[string]bool) bool {
	for at := range a {
		if b[at] {
			return true
		}
	}
	return false
}

func within(root, dir string) bool {
	return root == "." || dir == root || strings.HasPrefix(dir, root+"/")
}

// An include matches directory roots. Each matched root contributes its full
// subtree. A ** segment matches zero or more complete path segments.
func decisionScope(dirs []string, dir string, includes []string) (map[string]bool, error) {
	scope := map[string]bool{}
	if includes == nil {
		for _, at := range dirs {
			if within(dir, at) {
				scope[at] = true
			}
		}
		return scope, nil
	}
	if len(includes) == 0 {
		return nil, fmt.Errorf("include must have at least one relative path or glob")
	}
	for _, pattern := range includes {
		if !decisionPath(pattern) {
			return nil, fmt.Errorf("include %q must be a relative path or glob", pattern)
		}
		parts := strings.Split(pattern, "/")
		for _, part := range parts {
			if _, err := path.Match(part, ""); err != nil {
				return nil, fmt.Errorf("include %q: %w", pattern, err)
			}
		}
		match := map[string]bool{}
		for _, at := range dirs {
			if !within(dir, at) {
				continue
			}
			rel := strings.TrimPrefix(strings.TrimPrefix(at, dir), "/")
			if dir == "." {
				rel = at
			}
			if rel == "" || rel == "." {
				rel = "."
			}
			if matchDecisionGlob(parts, strings.Split(rel, "/")) {
				match[at] = true
			}
			if at != dir && match[path.Dir(at)] {
				match[at] = true
			}
		}
		if len(match) == 0 {
			return nil, fmt.Errorf("include %q matches no directories", pattern)
		}
		for _, at := range sortedKeys(match) {
			if scope[at] {
				return nil, fmt.Errorf("include %q overlaps an earlier include at %s", pattern, at)
			}
			scope[at] = true
		}
	}
	return scope, nil
}

func matchDecisionGlob(pattern, segments []string) bool {
	// reachable[i] means the prefix of i segments matched the pattern so far.
	reachable := make([]bool, len(segments)+1)
	reachable[0] = true
	for _, part := range pattern {
		if part == "**" {
			for i := 1; i < len(reachable); i++ {
				reachable[i] = reachable[i] || reachable[i-1]
			}
			continue
		}
		for i := len(segments); i > 0; i-- {
			matched, _ := path.Match(part, segments[i-1])
			reachable[i] = reachable[i-1] && matched
		}
		reachable[0] = false
	}
	return reachable[len(segments)]
}

// forCaller layers module choices over their common ancestors and then
// applies settings from the caller's branch of the tree. The caller alone
// supplies its Component identity and original inventory owners.
func (d *Decisions) forCaller(caller, module string) DirectoryDecision {
	unit := d.At(caller)
	if !decisionPath(module) {
		return unit
	}
	mod := d.At(module)
	unit.Package = mod.Package
	unit.Bindings = mod.Bindings
	unit.Objects = mod.Objects
	unit.Rules = mod.Rules

	overrides := []string{caller}
	for dir := path.Dir(caller); !within(dir, module); dir = path.Dir(dir) {
		overrides = append(overrides, dir)
	}
	for i := len(overrides) - 1; i >= 0; i-- {
		at := overrides[i]
		f := d.files[at]
		if !f.scope[caller] {
			continue
		}
		unit.Package.Name = orDefault(f.Package.Name, unit.Package.Name)
		unit.Package.Chart = orDefault(f.Package.Chart, unit.Package.Chart)
		unit.Package.Version = orDefault(f.Package.Version, unit.Package.Version)
		unit.Bindings = mergeDecisions(unit.Bindings, f.Bindings)
		if at == caller {
			unit.Objects = mergeDecisions(unit.Objects, f.Objects)
			rules := map[string]DecisionRule{}
			for _, rule := range slices.Concat(unit.Rules, f.Rules) {
				rules[rule.Address+"#"+rule.Block] = rule
			}
			unit.Rules = nil
			for _, key := range sortedKeys(rules) {
				unit.Rules = append(unit.Rules, rules[key])
			}
		}
	}
	return unit
}
