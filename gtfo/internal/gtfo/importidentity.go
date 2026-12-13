// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"path"
	"path/filepath"
	"strings"
)

const DefaultTeam = "default"

// ImportIdentity names the scope chosen when the first units are imported.
type ImportIdentity struct {
	Team               string `json:"team,omitempty"`
	Environment        string `json:"environment,omitempty"`
	TeamStandIn        bool   `json:"teamStandIn,omitempty"`
	EnvironmentStandIn bool   `json:"environmentStandIn,omitempty"`
}

// Namespace is the Kubernetes namespace of the imported Team and Environment.
func (m ImportIdentity) Namespace() string {
	return m.Team + "-" + m.Environment
}

// Resolve fills the Team and Environment from the first import.
func (m *ImportIdentity) Resolve(dir, repo string, units []*TGUnit) {
	m.resolve(dir, dir, repo, units)
}

func (m *ImportIdentity) resolve(dir, base, repo string, units []*TGUnit) {
	root := base
	if filepath.IsAbs(repo) {
		root = repo
	}
	scopePath := func(p string) string {
		return path.Join(filepath.Base(root), relTo(root, p))
	}
	var scope []*TGUnit
	for _, u := range units {
		rel := relTo(dir, u.Dir)
		if rel == ".." || strings.HasPrefix(rel, "../") {
			continue
		}
		// Include the base directory itself in the environment evidence.
		copy := *u
		copy.Rel = scopePath(u.Dir)
		scope = append(scope, &copy)
	}
	if m.Team == "" {
		m.Team = ownersTeam(root, scope)
		if m.Team == "" {
			m.Team = importTeam(scopePath(dir), repo, scope)
		}
		m.TeamStandIn = m.Team == ""
		if m.TeamStandIn {
			m.Team = DefaultTeam
		}
	}
	if m.Team != DefaultTeam {
		m.TeamStandIn = false
	}
	if m.Environment == "" {
		m.Environment = envOf(scopePath(dir), scope)
		m.EnvironmentStandIn = m.Environment == ImportedEnvironment
		for _, u := range scope {
			if u.Env != "" && sanitize(u.Env) == m.Environment {
				m.EnvironmentStandIn = false
			}
		}
	}
	if m.Environment != ImportedEnvironment {
		m.EnvironmentStandIn = false
	}
}

// A directory names a Team explicitly with teams/<name> or team-<name>.
// A repository can also declare it with a conventional infrastructure name.
func importTeam(dir, repo string, units []*TGUnit) string {
	dir = filepath.ToSlash(dir)
	teamOf := func(path string) string {
		parts := strings.Split(path, "/")
		team := ""
		for i, part := range parts {
			part = strings.ToLower(part)
			switch {
			case i > 0 && strings.EqualFold(parts[i-1], "teams") && part != "":
				team = sanitize(part)
			case strings.HasPrefix(part, "team-") && len(part) > len("team-"):
				team = sanitize(strings.TrimPrefix(part, "team-"))
			}
		}
		return team
	}
	if team := teamOf(dir); team != "" {
		return team
	}
	if len(units) > 0 {
		team := teamOf(units[0].Rel)
		for _, u := range units[1:] {
			if teamOf(u.Rel) != team {
				team = ""
				break
			}
		}
		if team != "" {
			return team
		}
	}
	if repo == "" {
		return ""
	}
	name := strings.ToLower(filepath.Base(repo))
	for _, marker := range []string{"infra", "infrastructure", "terraform", "terragrunt", "opentofu", "tofu"} {
		if team, ok := strings.CutSuffix(name, "-"+marker); ok && team != "" {
			return sanitize(team)
		}
		if team, ok := strings.CutPrefix(name, marker+"-"); ok && team != "" {
			return sanitize(team)
		}
	}
	return teamOf(name)
}
