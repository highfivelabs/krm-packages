// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"regexp"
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
	path *regexp.Regexp
	team string
}

func codeOwner(root, dir string, rules []ownerRule) string {
	files := rootFiles(dir)
	config := filepath.Join(dir, "terragrunt.hcl")
	if _, err := os.Stat(config); err == nil {
		files = append(files, config)
	}
	team := ""
	for i, file := range files {
		owner := ""
		rel := relTo(root, file)
		for j := len(rules) - 1; j >= 0; j-- {
			if rules[j].path.MatchString(rel) {
				owner = rules[j].team
				break
			}
		}
		if owner == "" || i > 0 && owner != team {
			return ""
		}
		team = owner
	}
	return team
}

func readCodeOwners(root string) []ownerRule {
	for _, file := range []string{".github/CODEOWNERS", "CODEOWNERS", "docs/CODEOWNERS"} {
		raw, err := os.ReadFile(filepath.Join(root, file))
		if err != nil {
			continue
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
			rules = append(rules, ownerRule{pattern, team})
		}
		return rules
	}
	return nil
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
