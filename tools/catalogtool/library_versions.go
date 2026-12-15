// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"path"
	"strings"

	"golang.org/x/mod/semver"
	"gopkg.in/yaml.v3"
)

// libraryVersions compares the checked-out merge result with its base.
// Paths come from Git so additions, deletions and moves count as changes.
func libraryVersions(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: catalogtool library-versions BASE HEAD")
	}
	root, err := repoRoot()
	if err != nil {
		return err
	}
	return checkLibraryVersions(root, args[0], args[1])
}

func checkLibraryVersions(root, base, head string) error {
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return nil, fmt.Errorf("git %s: %s", args[0], bytes.TrimSpace(exit.Stderr))
			}
		}
		return out, err
	}
	paths, err := git("diff", "--no-renames", "--name-only", "-z", base, head, "--", "lib/")
	if err != nil {
		return err
	}

	chartVersion := func(ref, chart string) (string, error) {
		file := chart + "/Chart.yaml"
		entry, err := git("ls-tree", ref, "--", file)
		if err != nil || len(entry) == 0 {
			return "", err
		}
		out, err := git("show", ref+":"+file)
		if err != nil {
			return "", err
		}
		var meta struct {
			Type    string `yaml:"type"`
			Version string `yaml:"version"`
		}
		if err := yaml.Unmarshal(out, &meta); err != nil {
			return "", fmt.Errorf("%s: %w", file, err)
		}
		version := "v" + meta.Version
		if meta.Type != "library" || !semver.IsValid(version) ||
			semver.Canonical(version) != strings.TrimSuffix(version, semver.Build(version)) {
			return "", fmt.Errorf("%s requires type: library and a semantic version in X.Y.Z form", file)
		}
		return version, nil
	}

	seen := map[string]bool{}
	var failed []error
	for _, file := range strings.Split(string(paths), "\x00") {
		name, _, isChartFile := strings.Cut(strings.TrimPrefix(file, "lib/"), "/")
		chart := path.Join("lib", name)
		if !isChartFile || seen[chart] {
			continue
		}
		seen[chart] = true
		// A library deleted whole has nothing left to publish.
		if left, err := git("ls-tree", head, "--", chart); err != nil {
			failed = append(failed, err)
			continue
		} else if len(left) == 0 {
			continue
		}
		old, err := chartVersion(base, chart)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		next, err := chartVersion(head, chart)
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if old != "" && (next == "" || semver.Compare(next, old) <= 0) {
			failed = append(failed, fmt.Errorf("%s changed: bump Chart.yaml above %s", chart, strings.TrimPrefix(old, "v")))
		}
	}
	return errors.Join(failed...)
}
