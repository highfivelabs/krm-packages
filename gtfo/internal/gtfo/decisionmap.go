// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"crypto/sha256"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

func (d *Decisions) pendingGenerated(dir string) bool {
	for file, f := range d.files {
		if within(relTo(d.Root, dir), file) && slices.Contains(f.Pending["stack"], "generatedUnits") {
			return true
		}
	}
	return false
}

func (m *StructureMap) prepareDecisions(opt ImportOptions, units []*TGUnit, dir string) error {
	m.decisions = opt.Decisions
	if m.decisions == nil || m.decisions.Digest == "" {
		return nil
	}
	if opt.Prev != nil {
		return fmt.Errorf(".gtfo.yaml derives a fresh map; use the source and .gtfo.yaml files without --map")
	}
	m.DecisionDigest = m.decisions.Digest
	m.stackDecisions = map[*MapStack]*ResolvedStack{}
	m.unitDecisions = map[string]DirectoryDecision{}
	m.DecisionBlockers = map[string][]string{}
	scope := m.decisions.At(relTo(m.decisions.Root, dir))
	m.Team, m.Environment = scope.Team, scope.Environment
	for _, u := range units {
		caller := relTo(m.decisions.Root, u.Dir)
		decision := m.decisions.At(caller)
		module := unitModuleDir(u, opt.SourceMap)
		if module != "" && module != u.Dir {
			decision = m.decisions.forCaller(caller, relTo(m.decisions.Root, module))
		}
		if err := validateResolved(caller, decision, true); err != nil {
			return err
		}
		m.unitDecisions[u.Rel] = decision
		var blockers []string
		if key := sourcePinKey(u.Source); decision.SourcePins[key] != "" {
			if module == "" {
				blockers = append(blockers, "pinned source checkout")
			} else if err := verifySourcePin(module, decision.SourcePins[key]); err != nil {
				return fmt.Errorf("%s: %w", u.Rel, err)
			}
		}
		if len(decision.Bindings) != 0 {
			blockers = append(blockers, "bindings")
		}
		if len(decision.Objects) != 0 {
			blockers = append(blockers, "objects")
		}
		if len(decision.Rules) != 0 {
			blockers = append(blockers, "rules")
		}
		if decision.Evidence != (DecisionEvidence{}) || decision.Status == "proved" || decision.Status == "cut-over" {
			blockers = append(blockers, "evidence verification")
		}
		if len(decision.Pending) != 0 {
			blockers = append(blockers, "pending decisions")
		}
		if len(blockers) > 0 {
			m.DecisionBlockers[u.Rel] = blockers
		}
	}
	if len(units) == 0 && m.decisions.pendingGenerated(dir) {
		m.advise(relTo(m.decisions.Root, dir), "generated-units", "the declared stack is waiting for generated Terragrunt units")
	}
	return nil
}

func (m *StructureMap) addDeclaredStacks(units []*TGUnit) []*TGUnit {
	if len(m.unitDecisions) == 0 {
		return units
	}
	var remaining []*TGUnit
	var groups []*group
	byStack := map[*ResolvedStack]*group{}
	for _, u := range units {
		d := m.unitDecisions[u.Rel]
		if d.Stack == nil {
			remaining = append(remaining, u)
			continue
		}
		stack := d.Stack
		if stack.origin != nil {
			stack = stack.origin
		}
		g := byStack[stack]
		if g == nil {
			at := filepath.Join(m.decisions.Root, filepath.FromSlash(stack.Dir))
			dir := logicalPath(relTo(m.base, at))
			if !decisionPath(dir) {
				dir = "."
			}
			env := orDefault(stack.Environment, d.Environment)
			g = &group{
				dir: dir, name: orDefault(stack.Template, decisionName(d.NamePrefix, groupName(stack.Dir))),
				instance: stack.Instance, env: env, labels: stackLabels(stack.Dir),
				stackFile: stackAbove(m.base, u.Rel, map[string]bool{}), decision: stack,
			}
			byStack[stack] = g
			groups = append(groups, g)
		}
		g.units = append(g.units, u)
	}
	for _, g := range groups {
		g.instance = orDefault(g.instance, groupName(path.Base(g.decision.Dir)))
		g.env = orDefault(g.env, envOf(g.decision.Dir, g.units))
		m.addGroup(g, false)
	}
	return remaining
}

func decisionName(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return sanitize(prefix + "-" + name)
}

func (m *StructureMap) applyDecisions() error {
	if m.DecisionDigest == "" {
		return nil
	}
	for _, s := range m.Stacks {
		teams, environments := map[string]bool{}, map[string]bool{}
		for _, c := range s.Components {
			d := m.unitDecisions[c.Units[0]]
			if d.Team != "" {
				teams[d.Team] = true
			}
			if d.Environment != "" {
				environments[d.Environment] = true
			}
		}
		if s.Team == "" && len(teams) == 1 {
			team := sortedKeys(teams)[0]
			if team != m.Team {
				s.Team = team
			}
		}
		if m.stackDecisions[s] == nil && len(environments) == 1 {
			s.Environment = sortedKeys(environments)[0]
		}
		if s.Team == "" && len(teams) > 1 {
			return fmt.Errorf("StackInstance %s spans .gtfo.yaml Teams %s", s.Reference(), strings.Join(sortedKeys(teams), ", "))
		}
		for _, c := range s.Components {
			unit := c.Units[0]
			d := m.unitDecisions[unit]
			c.Package = orDefault(d.Package.Name, c.Package)
			c.Chart, c.PackageVersion = d.Package.Chart, d.Package.Version
			c.SourcePin = d.SourcePins[sourcePinKey(m.units[unit].Source)]
			if d.ComponentID != "" {
				c.ID = d.ComponentID
			} else {
				identity := sha256.Sum256([]byte(relTo(m.decisions.Root, m.units[unit].Dir)))
				c.ID = fmt.Sprintf("unit-%x", identity[:12])
			}
			// Fail instead of using a chart reference as a filesystem path.
			for _, name := range []string{s.Name, s.instanceName(), s.Team, s.Environment, c.Name, c.Package, c.Chart} {
				if name != "" && name != sanitize(name) {
					return fmt.Errorf("%s: invalid Bundt or chart name %q", unit, name)
				}
			}
		}
	}
	before := len(m.Findings)
	m.checkShape()
	if len(m.Findings) > before {
		return fmt.Errorf("resolved .gtfo.yaml structure: %s", m.Findings[before].Reason)
	}
	return nil
}

// HasFiles identifies source-derived mode. An empty tree keeps the existing
// progressive map workflow and serializes the same bytes.
func (d *Decisions) HasFiles() bool { return d.Digest != "" }

// DecisionRoot prefers a repository-level .gtfo.yaml over the selected import
// base. A legacy .gtfo counts too, so ReadDecisions can reject it.
func DecisionRoot(repo, base string) string {
	if repo != "" {
		for _, name := range []string{decisionFilename, legacyFilename} {
			// A .gtfo directory is not a decisions file.
			if info, err := os.Lstat(filepath.Join(repo, name)); !os.IsNotExist(err) && (err != nil || !info.IsDir()) {
				return repo
			}
		}
	}
	return base
}

// CheckSourcePins ensures a later command did not substitute a different
// checkout for a module pinned by the decisions that generated the map.
func (m *StructureMap) CheckSourcePins(units []*TGUnit, sources map[string]string) error {
	for _, u := range units {
		_, c := m.Component(u.Rel)
		if c != nil && c.SourcePin != "" {
			if dir := unitModuleDir(u, sources); dir != "" {
				if err := verifySourcePin(dir, c.SourcePin); err != nil {
					return fmt.Errorf("%s: %w", u.Rel, err)
				}
			}
		}
	}
	return nil
}

func verifySourcePin(dir, pin string) error {
	commit, err := exec.Command("git", "-C", dir, "rev-parse", "--verify", "HEAD").Output()
	if err != nil || strings.TrimSpace(string(commit)) != pin {
		return fmt.Errorf("mapped module checkout must be at pinned commit %s", pin)
	}
	// A detached HEAD alone does not make a working tree immutable.
	status, err := exec.Command("git", "-C", dir, "status", "--porcelain", "--untracked-files=all", "--", ".").Output()
	if err != nil || len(status) > 0 {
		return fmt.Errorf("pinned module checkout at %s must be clean", pin)
	}
	return nil
}

func sourcePinKey(source string) string {
	base, query, _ := strings.Cut(strings.TrimPrefix(source, "git::"), "?")
	opts, _ := url.ParseQuery(query)
	if strings.HasPrefix(base, "tfr:///") {
		return strings.TrimPrefix(base, "tfr:///") + "@" + opts.Get("version")
	}
	for _, prefix := range []string{"https://github.com/", "ssh://git@github.com/", "git@github.com:", "github.com/"} {
		if name, ok := strings.CutPrefix(base, prefix); ok {
			repo, _, _ := strings.Cut(name, "//")
			return strings.ToLower(strings.TrimSuffix(repo, ".git")) + "@" + orDefault(opts.Get("ref"), "HEAD")
		}
	}
	return ""
}

// DecisionProvenance returns the apiVersion of the .gtfo.yaml files, "" without
// any, and the evidence digests applying to this import. No evidence files
// are read.
func (m *StructureMap) DecisionProvenance() (apiVersion string, evidence map[string]string) {
	if m.DecisionDigest == "" {
		return "", nil
	}
	root := m.decisions.At(".")
	evidence = map[string]string{}
	if root.Evidence.Digest != "" {
		evidence["."] = root.Evidence.Digest
	}
	for unit, decision := range m.unitDecisions {
		if decision.Evidence.Digest != "" {
			evidence[unit] = decision.Evidence.Digest
		}
	}
	return decisionAPIVersion, evidence
}
