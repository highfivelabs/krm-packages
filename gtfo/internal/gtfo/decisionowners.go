// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"path/filepath"
	"slices"
)

// CodeOwnerFindings checks the effective CODEOWNERS sets for a declared
// StackInstance's .gtfo.yaml files and the configuration files of its units.
func (m *StructureMap) CodeOwnerFindings(repo string) []string {
	if len(m.stackDecisions) == 0 {
		return nil
	}
	root := orDefault(repo, m.decisions.Root)
	file, rules, err := loadCodeOwners(root)
	if err != nil {
		return []string{fmt.Sprintf("cannot read %s: %v", file, err)}
	}
	if file == "" {
		return nil
	}
	var findings []string
	decisionPath := func(stack *ResolvedStack) string {
		return relTo(root, filepath.Join(m.decisions.Root, filepath.FromSlash(stack.Dir), decisionFilename))
	}
	for _, stack := range m.Stacks {
		declaration := m.stackDecisions[stack]
		if declaration == nil {
			continue
		}
		declaredAt := decisionPath(declaration)
		owners := matchingOwnerRule(declaredAt, rules).owners
		prefix := fmt.Sprintf("%s: StackInstance %s from %s", file, stack.Reference(), declaredAt)
		if len(owners) == 0 {
			findings = append(findings, prefix+" has no owners for its declaration")
		}
		files := map[string]bool{}
		for _, component := range stack.Components {
			for _, unit := range component.Units {
				if member := m.unitDecisions[unit].Stack; member != nil && member != declaration {
					files[decisionPath(member)] = true
				}
				for _, config := range codeOwnerFiles(m.units[unit].Dir) {
					files[relTo(root, config)] = true
				}
			}
		}
		for _, member := range sortedKeys(files) {
			memberOwners := matchingOwnerRule(member, rules).owners
			switch {
			case len(memberOwners) == 0:
				findings = append(findings, fmt.Sprintf("%s has no owners for %s", prefix, member))
			case len(owners) > 0 && !slices.Equal(owners, memberOwners):
				findings = append(findings, fmt.Sprintf("%s has different owners for %s", prefix, member))
			}
		}
	}
	return findings
}
