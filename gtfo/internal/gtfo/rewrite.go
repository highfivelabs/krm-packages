// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// What a rerun into the same directory removes: the files an earlier run
// wrote per component that this one did not, so a dropped object is not
// imported, and nothing gtfo did not write.

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// writtenRecord lists, in the output directory, the per-component files the
// last run wrote.
const writtenRecord = ".gtfo-files"

// componentFiles are the files Write writes per component, under its
// directory.
func componentFiles(b *Bundle) []string {
	var out []string
	for _, c := range b.Components {
		for i, o := range c.Objects {
			out = append(out, "packages/"+c.Package+"/manifests/"+manifestName(i, o))
		}
	}
	if b.Graduation != nil {
		for _, call := range b.Graduation.Order {
			d := "graduation/" + b.Graduation.Calls[call].Component + "/"
			out = append(out, d+"values.yaml", d+"render.yaml", d+"state.yaml", d+"differences.txt")
		}
	}
	sort.Strings(out)
	return out
}

func manifestName(i int, o *Object) string {
	return fmt.Sprintf("%03d-%s-%s.yaml", i, strings.ToLower(o.Kind), o.Name())
}

var manifestFile = regexp.MustCompile(`^packages/[^/]+/manifests/[0-9]{3,}-[^/]+\.yaml$`)

// writtenBefore are the per-component files an earlier run left in dir: the
// ones it recorded, or, for an output written before there was a record, the
// files named as gtfo names manifests in a directory holding its report.
func writtenBefore(dir string) ([]string, error) {
	b, err := os.ReadFile(filepath.Join(dir, writtenRecord))
	if err == nil {
		return strings.Fields(string(b)), nil
	}
	if !os.IsNotExist(err) {
		return nil, err
	}
	report, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || !strings.HasPrefix(string(report), "# gtfo conversion") {
		return nil, nil
	}
	paths, err := filepath.Glob(filepath.Join(dir, "packages", "*", "manifests", "*.yaml"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range paths {
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return nil, err
		}
		if rel = filepath.ToSlash(rel); manifestFile.MatchString(rel) {
			out = append(out, rel)
		}
	}
	return out, nil
}

// removeStale removes the files of before that are not in now, and the
// directories that leaves empty, records now, and returns what it removed.
func removeStale(dir string, before, now []string) ([]string, error) {
	var removed []string
	for _, rel := range before {
		p := filepath.FromSlash(rel)
		if slices.Contains(now, rel) || !filepath.IsLocal(p) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, p)); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		removed = append(removed, rel)
		// Remove fails on a directory that still holds something.
		for d := filepath.Dir(p); d != "."; d = filepath.Dir(d) {
			if os.Remove(filepath.Join(dir, d)) != nil {
				break
			}
		}
	}
	return removed, os.WriteFile(filepath.Join(dir, writtenRecord), []byte(strings.Join(now, "\n")+"\n"), 0o644)
}
