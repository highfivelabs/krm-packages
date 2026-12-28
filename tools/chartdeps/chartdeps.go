// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package chartdeps prepares Helm source charts for rendering or packaging.
package chartdeps

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const Library = "hfl-common"

const libraryRepository = "oci://cr.highfivelabs.dev/charts"

var exactVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.-]+)?(\+[A-Za-z0-9.-]+)?$`)

type dependency struct {
	Name       string `yaml:"name"`
	Version    string `yaml:"version"`
	Repository string `yaml:"repository"`
}

type manifest struct {
	Dependencies []dependency `yaml:"dependencies"`
}

func readManifest(path string) (manifest, error) {
	var result manifest
	data, err := os.ReadFile(path)
	if err != nil {
		return result, err
	}
	if err := yaml.Unmarshal(data, &result); err != nil {
		return result, fmt.Errorf("%s: %w", path, err)
	}
	return result, nil
}

// Build uses Chart.lock to materialize missing dependencies, and ones whose
// file:// source has changed since they were packaged. A file://
// chart is prepared before Helm packages it into its parent, so its own
// dependencies are available after packaging as well as in the checkout.
func Build(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	return build(abs, make(map[string]bool))
}

func build(dir string, active map[string]bool) error {
	if active[dir] {
		return fmt.Errorf("%s: cyclic chart dependency", dir)
	}
	chart, err := readManifest(filepath.Join(dir, "Chart.yaml"))
	if err != nil || len(chart.Dependencies) == 0 {
		return err
	}
	lock, err := readManifest(filepath.Join(dir, "Chart.lock"))
	if err != nil {
		return err
	}
	present := len(lock.Dependencies) == len(chart.Dependencies)
	for _, dep := range lock.Dependencies {
		archive := filepath.Join(dir, "charts", dep.Name+"-"+dep.Version+".tgz")
		vendored := filepath.Join(dir, "charts", dep.Name, "Chart.yaml")
		present = present && (fileExists(archive) || (dep.Repository == "" && fileExists(vendored)))
		if local, ok := strings.CutPrefix(dep.Repository, "file://"); present && ok {
			stale, err := newerThan(filepath.Join(dir, local), archive, map[string]bool{dir: true})
			if err != nil {
				return err
			}
			present = !stale
		}
	}
	if present {
		return nil
	}

	active[dir] = true
	defer delete(active, dir)
	for _, dep := range lock.Dependencies {
		if local, ok := strings.CutPrefix(dep.Repository, "file://"); ok {
			if err := build(filepath.Join(dir, local), active); err != nil {
				return err
			}
		}
	}
	out, err := exec.Command("helm", "dependency", "build", "--skip-refresh", dir).CombinedOutput()
	if err != nil {
		return fmt.Errorf("helm dependency build %s: %w: %s", dir, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// CheckLibraryPin checks the catalog's direct library dependency and its
// lock. A loose template would shadow the library's named helpers.
func CheckLibraryPin(dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "templates", "_hfl-common.tpl")); !os.IsNotExist(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("templates/_hfl-common.tpl shadows the chart dependency")
	}
	var pin dependency
	for _, name := range []string{"Chart.yaml", "Chart.lock"} {
		m, err := readManifest(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		var found []dependency
		for _, dep := range m.Dependencies {
			if dep.Name == Library {
				found = append(found, dep)
			}
		}
		if len(found) != 1 || found[0].Repository != libraryRepository || !exactVersion.MatchString(found[0].Version) {
			return fmt.Errorf("%s must pin one %s version from %s", name, Library, libraryRepository)
		}
		if name == "Chart.lock" && found[0] != pin {
			return fmt.Errorf("Chart.lock: %s does not match Chart.yaml", Library)
		}
		pin = found[0]
	}
	return nil
}

// newerThan reports whether the chart in dir, or one it takes by file://, has
// changed since archive was written. What is built into charts/ doesn't count.
func newerThan(dir, archive string, seen map[string]bool) (bool, error) {
	if seen[dir] {
		return false, nil
	}
	seen[dir] = true
	built, err := os.Stat(archive)
	if err != nil {
		return false, err
	}
	newer := false
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path == filepath.Join(dir, "charts") {
			return filepath.SkipDir
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		// A directory's time moves when charts/ is built in it, so only files count.
		if !entry.IsDir() && info.ModTime().After(built.ModTime()) {
			newer = true
			return filepath.SkipAll
		}
		return nil
	})
	if err != nil || newer {
		return newer, err
	}
	chart, err := readManifest(filepath.Join(dir, "Chart.yaml"))
	if err != nil {
		return false, err
	}
	for _, dep := range chart.Dependencies {
		if local, ok := strings.CutPrefix(dep.Repository, "file://"); ok {
			if newer, err = newerThan(filepath.Join(dir, local), archive, seen); err != nil || newer {
				return newer, err
			}
		}
	}
	return false, nil
}
