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
	dir = filepath.Clean(dir)
	if strings.HasPrefix(dir, "-") {
		dir = "." + string(filepath.Separator) + dir // not a flag; Join would take the dot off
	}
	in := func(file string) string { return dir + string(filepath.Separator) + filepath.Join("bundt", file) }
	words := []string{"bnt", "plan", "-f"}
	if len(b.Prereqs) > 0 {
		words = append(words, in("prereqs.yaml"))
	}
	words = append(words, in("catalog.yaml"), in("record.yaml"))
	for _, c := range b.Components {
		if c.Graduated == nil {
			words = append(words, "--files", c.Package+"@"+version+"="+dir+string(filepath.Separator)+filepath.Join("packages", c.Package, "manifests"))
		}
	}
	for i, w := range words {
		words[i] = shellWord(w)
	}
	return strings.Join(words, " ")
}
