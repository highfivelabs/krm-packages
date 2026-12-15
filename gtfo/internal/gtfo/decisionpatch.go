// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// DecisionPatch proposes only the choices structure supplied itself. Existing
// decisions and their comments stay in the YAML. The patch is never applied.
func (m *StructureMap) DecisionPatch() (string, error) {
	if m.decisions == nil || len(m.Stacks) == 0 {
		return "", nil
	}
	d := m.decisions
	edit := map[string]*yaml.Node{}
	open := func(dir string) *yaml.Node {
		if edit[dir] == nil {
			edit[dir] = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if old := d.files[dir].raw; len(old) > 0 {
				var doc yaml.Node
				// The resolver has already strictly decoded these same bytes.
				if yaml.Unmarshal(old, &doc) == nil && doc.Content[0].Kind == yaml.MappingNode {
					edit[dir] = doc.Content[0]
				}
			}
		}
		return edit[dir]
	}
	if !d.HasFiles() {
		version, err := generatorVersion()
		if err != nil {
			return "", err
		}
		root := open(".")
		addDecisionKey(root, "formatVersion", decisionFormat)
		addDecisionKey(root, "gtfoVersion", version)
		addDecisionKey(root, "status", "draft")
	}
	// Older unversioned builds proposed this placeholder. Replace it when
	// proposing a patch so applying the patch gives check a usable pin.
	for dir, file := range d.files {
		if file.GTFOVersion == legacyDevelopmentVersion {
			version, err := generatorVersion()
			if err != nil {
				return "", err
			}
			decisionKey(open(dir), "gtfoVersion").SetString(version)
		}
	}
	if d.At(".").Team == "" {
		addDecisionKey(open("."), "team", m.Team)
	}

	for _, s := range m.Stacks {
		explicit := m.stackDecisions[s]
		gap := StackDecision{Template: s.Name, Instance: s.instanceName(), Environment: s.Environment}
		if explicit != nil {
			file := d.files[explicit.Dir]
			var spec *StackDecision
			switch {
			case explicit.index >= 0:
				spec = file.Stacks[explicit.index]
			case file.Stack != nil:
				spec = file.Stack
			default:
				spec = &StackDecision{}
			}
			if spec.Template == "" || spec.Instance == "" || spec.Environment == "" {
				node := open(explicit.Dir)
				if explicit.index >= 0 {
					node = decisionKey(node, "stacks").Content[explicit.index]
				} else {
					addDecisionKey(node, "stack", StackDecision{})
					node = decisionKey(node, "stack")
				}
				addDecisionKey(node, "template", gap.Template)
				addDecisionKey(node, "instance", gap.Instance)
				addDecisionKey(node, "environment", gap.Environment)
			}
		} else {
			dir := proposalDirectory(d.Root, m.base, s)
			gap.Components = map[string]string{}
			for _, c := range s.Components {
				for _, u := range c.Units {
					gap.Components[relTo(filepath.Join(d.Root, dir), filepath.Join(m.base, u))] = c.Name
				}
			}
			node := open(dir)
			stack := decisionKey(node, "stack")
			if stack != nil {
				// An inferred sibling needs a separate entry with its own subset.
				removeDecisionKey(node, "stack")
				addDecisionKey(node, "stacks", []StackDecision{})
				decisionKey(node, "stacks").Content = append(decisionKey(node, "stacks").Content, stack)
			}
			addDecisionKey(node, "stacks", []StackDecision{})
			var entry yaml.Node
			_ = entry.Encode(gap)
			list := decisionKey(node, "stacks")
			list.Content = append(list.Content, &entry)
		}
		for _, c := range s.Components {
			if len(c.Units) != 1 || m.units[c.Units[0]] == nil {
				continue
			}
			rel := c.Units[0]
			u := m.units[rel]
			at := relTo(d.Root, u.Dir)
			if explicit != nil && m.unitDecisions[rel].Component == "" {
				addDecisionKey(open(at), "component", c.Name)
			}
		}
	}
	// A local module can supply one shared Package name. If the legacy
	// map assigned it different names, keep each inferred choice at its caller.
	modulePackages := map[string]map[string]bool{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			if len(c.Units) == 1 {
				if u := m.units[c.Units[0]]; u != nil && (u.Source == "" || isLocalSource(u.Source)) {
					dir := unitModuleDir(u, nil)
					if modulePackages[dir] == nil {
						modulePackages[dir] = map[string]bool{}
					}
					modulePackages[dir][c.Package] = true
				}
			}
		}
	}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			if len(c.Units) != 1 || c.Package == "" || m.unitDecisions[c.Units[0]].Package.Name != "" {
				continue
			}
			u := m.units[c.Units[0]]
			if u == nil {
				continue
			}
			dir := u.Dir
			if mod := unitModuleDir(u, nil); len(modulePackages[mod]) == 1 {
				if at := relTo(d.Root, mod); decisionPath(at) {
					dir = mod
				}
			}
			node := open(relTo(d.Root, dir))
			addDecisionKey(node, "package", PackageDecision{})
			addDecisionKey(decisionKey(node, "package"), "name", c.Package)
		}
	}

	var patch strings.Builder
	for _, dir := range sortedKeys(edit) {
		var b bytes.Buffer
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(edit[dir]); err != nil {
			return "", err
		}
		if err := enc.Close(); err != nil {
			return "", err
		}
		decisionDiff(&patch, path.Join(dir, decisionFilename), d.files[dir].raw, b.Bytes())
	}
	return patch.String(), nil
}

func proposalDirectory(root, base string, s *MapStack) string {
	if s.Stack != "" {
		return relTo(root, filepath.Join(base, path.Dir(s.Stack)))
	}
	var dirs []string
	for _, c := range s.Components {
		for _, u := range c.Units {
			dir := relTo(root, filepath.Join(base, u))
			dirs = append(dirs, path.Dir(dir))
		}
	}
	dir := dirs[0]
	for _, next := range dirs[1:] {
		for !within(dir, next) {
			dir = path.Dir(dir)
		}
	}
	return dir
}

func decisionKey(node *yaml.Node, key string) *yaml.Node {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func addDecisionKey(node *yaml.Node, key string, value any) {
	if existing := decisionKey(node, key); existing != nil && existing.Tag != "!!null" && !(existing.Tag == "!!str" && existing.Value == "") {
		return
	}
	removeDecisionKey(node, key)
	var v yaml.Node
	_ = v.Encode(value)
	node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, &v)
}

func removeDecisionKey(node *yaml.Node, key string) {
	for i := 0; i < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			node.Content = slices.Delete(node.Content, i, i+2)
			return
		}
	}
}

// decisionDiff emits a single unified hunk, including unchanged context so git
// can apply the patch without special options.
func decisionDiff(out *strings.Builder, file string, before, after []byte) {
	if bytes.Equal(before, after) {
		return
	}
	old, next := decisionLines(before), decisionLines(after)
	prefix := 0
	for prefix < len(old) && prefix < len(next) && old[prefix] == next[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(old)-prefix && suffix < len(next)-prefix && old[len(old)-1-suffix] == next[len(next)-1-suffix] {
		suffix++
	}
	a, b := decisionDiffPath("a/"+file), decisionDiffPath("b/"+file)
	fmt.Fprintf(out, "diff --git %s %s\n", a, b)
	if before == nil {
		fmt.Fprintln(out, "new file mode 100644")
		a = "/dev/null"
	}
	start := max(0, prefix-3)
	trailing := min(3, suffix)
	oldCount, newCount := len(old)-start-suffix+trailing, len(next)-start-suffix+trailing
	oldStart, newStart := start+1, start+1
	if oldCount == 0 {
		oldStart--
	}
	if newCount == 0 {
		newStart--
	}
	fmt.Fprintf(out, "--- %s\n+++ %s\n@@ -%d,%d +%d,%d @@\n", a, b, oldStart, oldCount, newStart, newCount)
	write := func(prefix string, lines []string) {
		for _, line := range lines {
			fmt.Fprint(out, prefix, line)
			if !strings.HasSuffix(line, "\n") {
				fmt.Fprintln(out, "\n\\ No newline at end of file")
			}
		}
	}
	write(" ", old[start:prefix])
	write("-", old[prefix:len(old)-suffix])
	write("+", next[prefix:len(next)-suffix])
	write(" ", old[len(old)-suffix:len(old)-suffix+trailing])
}

func decisionLines(b []byte) []string {
	var lines []string
	for line := range strings.Lines(string(b)) {
		lines = append(lines, line)
	}
	return lines
}

func decisionDiffPath(p string) string {
	if strings.ContainsAny(p, " \"\\\t\n\r") {
		return fmt.Sprintf("%q", p)
	}
	return p
}
