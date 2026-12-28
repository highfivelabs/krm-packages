// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// literal copies an object for a Package's files, where Bundt evaluates
// ${...}: a string that holds one is written as an expression that gives the
// string itself, so that a cloud resource keeps the text it has.
func literal(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			out[k] = literal(x)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = literal(x)
		}
		return out
	case string:
		if strings.Contains(v, "${") {
			var out strings.Builder
			for runes := range slices.Chunk([]rune(v), literalRunes) {
				out.WriteString("${" + strconv.Quote(string(runes)) + "}")
			}
			return out.String()
		}
	}
	return v
}

// literalRunes is how much of a text one expression gives. CEL reads at most
// 100,000 characters, and a quoted one takes up to ten.
const literalRunes = 8000

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord quotes a word where a shell would read it as anything else.
func shellWord(s string) string {
	if plainWord.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// PlanCommand is the command that plans what Write wrote under dir, with the
// files of the Packages Bundt keeps. Nothing changes until that plan is
// approved.
func PlanCommand(dir string, b *Bundle, version string) string {
	in := func(file string) string { return folder(dir) + filepath.Join("bundt", file) }
	words := []string{"bnt", "plan", "-f", in("catalog.yaml"), in("record.yaml")}
	for _, c := range b.Components {
		if c.Graduated == nil {
			words = append(words, "--files", c.Package+"@"+version+"="+folder(dir)+filepath.Join("packages", c.Package, "manifests"))
		}
	}
	return shellLine(words)
}

// PrereqsCommand is the command that plans the Team, the Cluster and the
// Environment. It comes first and alone: a Component goes only to a Cluster that
// has joined and runs its provider.
func PrereqsCommand(dir string) string {
	return shellLine([]string{"bnt", "plan", "-f", folder(dir) + filepath.Join("bundt", "prereqs.yaml")})
}

func shellLine(words []string) string {
	out := make([]string, len(words))
	for i, w := range words {
		out[i] = shellWord(w)
	}
	return strings.Join(out, " ")
}

// folder is a folder as the start of a path that no command takes for a flag;
// Join would take the dot off again.
func folder(dir string) string {
	dir = filepath.Clean(dir)
	if strings.HasPrefix(dir, "-") {
		dir = "." + string(filepath.Separator) + dir
	}
	return dir + string(filepath.Separator)
}

// Literal is an object as a file that Bundt evaluates holds it (literal).
func Literal(o map[string]any) map[string]any { return literal(o).(map[string]any) }

// ShellLine is a command as a shell reads it.
func ShellLine(words ...string) string { return shellLine(words) }

// Folder is a folder as the start of a path in a command.
func Folder(dir string) string { return folder(dir) }

// ProviderOf is the Bundt provider that serves an apiVersion, "" for none.
func ProviderOf(apiVersion string) string { return providerOf(apiVersion) }
