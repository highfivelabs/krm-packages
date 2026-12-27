// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"path/filepath"
	"regexp"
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
			return "${" + strconv.Quote(v) + "}"
		}
	}
	return v
}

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
	words := []string{"bnt", "plan", "-f", filepath.Join(dir, "bundt", "catalog.yaml"), filepath.Join(dir, "bundt", "record.yaml")}
	for _, c := range b.Components {
		if c.Graduated == nil {
			words = append(words, "--files", c.Package+"@"+version+"="+filepath.Join(dir, "packages", c.Package, "manifests"))
		}
	}
	for i, w := range words {
		words[i] = shellWord(w)
	}
	return strings.Join(words, " ")
}
