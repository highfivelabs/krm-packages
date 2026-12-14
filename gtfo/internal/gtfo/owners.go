// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"sigs.k8s.io/yaml"
)

// ownersTeam supplies one import Team only when an owners file names the
// same explicit team for every selected unit.
func ownersTeam(root string, units []*TGUnit) string {
	if len(units) == 0 {
		return ""
	}
	rules := readCodeOwners(root)
	team := ""
	for i, u := range units {
		owner := fileOwner(root, u.Dir, rules)
		if owner == "" || i > 0 && owner != team {
			return ""
		}
		team = owner
	}
	return team
}

func fileOwner(root, dir string, rules []ownerRule) string {
	if owner := directoryOwner(root, dir); owner != "" {
		return owner
	}
	if len(rules) > 0 {
		return codeOwner(root, dir, rules)
	}
	return ""
}

func directoryOwner(root, dir string) string {
	if rel := relTo(root, dir); rel == ".." || strings.HasPrefix(rel, "../") {
		return ""
	}
	for d := dir; ; d = filepath.Dir(d) {
		raw, err := os.ReadFile(filepath.Join(d, "OWNERS"))
		var owners struct {
			Team string `json:"team"`
		}
		if err == nil && yaml.Unmarshal(raw, &owners) == nil {
			if team := explicitTeam(owners.Team); team != "" {
				return team
			}
		}
		if d == root || d == filepath.Dir(d) {
			return ""
		}
	}
}

type ownerRule struct {
	path   *regexp.Regexp
	team   string
	owners []string
}

func codeOwnerFiles(dir string) []string {
	files := rootFiles(dir)
	config := filepath.Join(dir, "terragrunt.hcl")
	if stat, err := os.Stat(config); err == nil && stat.Mode().IsRegular() {
		files = append(files, config)
	}
	return files
}

func codeOwner(root, dir string, rules []ownerRule) string {
	team := ""
	for i, file := range codeOwnerFiles(dir) {
		owner := matchingOwnerRule(relTo(root, file), rules).team
		if owner == "" || i > 0 && owner != team {
			return ""
		}
		team = owner
	}
	return team
}

func matchingOwnerRule(file string, rules []ownerRule) ownerRule {
	for i := len(rules) - 1; i >= 0; i-- {
		if rules[i].path.MatchString(file) {
			return rules[i]
		}
	}
	return ownerRule{}
}

func readCodeOwners(root string) []ownerRule {
	_, rules, _ := loadCodeOwners(root)
	return rules
}

func loadCodeOwners(root string) (string, []ownerRule, error) {
	for _, file := range []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"} {
		location := filepath.Join(root, file)
		info, err := os.Lstat(location)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return file, nil, err
		}
		if !info.Mode().IsRegular() {
			return file, nil, fmt.Errorf("expected a regular file")
		}
		raw, err := os.ReadFile(location)
		if err != nil {
			return file, nil, err
		}
		var rules []ownerRule
		for line := range strings.SplitSeq(string(raw), "\n") {
			fields := strings.Fields(strings.SplitN(line, "#", 2)[0])
			if len(fields) == 0 {
				continue
			}
			pattern := ownerPattern(fields[0])
			if pattern == nil {
				continue
			}
			team := ""
			if len(fields) == 2 && strings.HasPrefix(fields[1], "@") && strings.Contains(fields[1], "/") {
				team = explicitTeam(fields[1])
			}
			owners := make([]string, 0, len(fields)-1)
			for _, owner := range fields[1:] {
				owners = append(owners, strings.ToLower(owner))
			}
			slices.Sort(owners)
			rules = append(rules, ownerRule{pattern, team, slices.Compact(owners)})
		}
		return file, rules, nil
	}
	return "", nil, nil
}

var teamSlug = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9-]*$`)

func explicitTeam(value string) string {
	if org, team, ok := strings.Cut(strings.TrimPrefix(value, "@"), "/"); ok && teamSlug.MatchString(org) {
		value = team
	}
	if !teamSlug.MatchString(value) {
		return ""
	}
	return pathName(value)
}

// Match configuration files covered by a CODEOWNERS rule, including
// directories and GitHub's anchored and recursive wildcard patterns.
func ownerPattern(glob string) *regexp.Regexp {
	if strings.ContainsAny(glob, "![]\\") {
		return nil
	}
	prefix := "^"
	pattern := strings.TrimSuffix(strings.TrimPrefix(glob, "/"), "/")
	if !strings.HasPrefix(glob, "/") && !strings.Contains(pattern, "/") {
		prefix = "(^|/)"
	}
	suffix := "(/|$)"
	if last := pattern[strings.LastIndex(pattern, "/")+1:]; strings.ContainsAny(last, "*?") && !strings.HasSuffix(glob, "/") {
		suffix = "$"
	}
	var re strings.Builder
	for pattern != "" {
		switch {
		case strings.HasPrefix(pattern, "**/"):
			re.WriteString("(.*/)?")
			pattern = pattern[3:]
		case strings.HasPrefix(pattern, "**"):
			re.WriteString(".*")
			pattern = pattern[2:]
		case pattern[0] == '*':
			re.WriteString("[^/]*")
			pattern = pattern[1:]
		case pattern[0] == '?':
			re.WriteString("[^/]")
			pattern = pattern[1:]
		default:
			re.WriteString(regexp.QuoteMeta(pattern[:1]))
			pattern = pattern[1:]
		}
	}
	out, _ := regexp.Compile(prefix + re.String() + suffix)
	return out
}
