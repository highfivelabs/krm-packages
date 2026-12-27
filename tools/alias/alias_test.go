// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package alias checks that two copies of a chart in one release, which a
// wrapper chart makes by aliasing it, render distinct objects (kcc.release),
// or that the chart refuses to be aliased.
package alias

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"

	"github.com/highfivelabs/catalog/tools/chartdeps"
)

var source = regexp.MustCompile(`(?m)^# Source: wrapper/charts/([ab])/`)

type object struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Metadata   struct {
		Name      string `json:"name"`
		Namespace string `json:"namespace"`
	} `json:"metadata"`
}

func TestAliasedCopies(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	charts, err := filepath.Glob("../../charts/gcp/*")
	if err != nil || len(charts) == 0 {
		t.Fatalf("no charts: %v", err)
	}
	for _, chart := range charts {
		name := filepath.Base(chart)
		t.Run(name, func(t *testing.T) {
			// Not parallel: project-wrapper builds the project chart too.
			// A fresh checkout has no hfl-common under the chart yet.
			if err := chartdeps.Build(chart); err != nil {
				t.Fatal(err)
			}
			values, err := filepath.Glob(chart + "/tests/*.values.yaml")
			if err != nil || len(values) == 0 {
				t.Fatalf("no values cases: %v", err)
			}
			for _, v := range values {
				if strings.HasSuffix(v, "name-prefix.yaml") {
					continue
				}
				check(t, chart, name, v)
			}
		})
	}
}

func check(t *testing.T, chart, name, values string) {
	t.Helper()
	dir := t.TempDir()
	abs, err := filepath.Abs(chart)
	if err != nil {
		t.Fatal(err)
	}
	version := struct {
		Version string `json:"version"`
	}{}
	read(t, filepath.Join(abs, "Chart.yaml"), &version)
	var v map[string]any
	read(t, values, &v)
	dep := func(alias string) map[string]any {
		return map[string]any{"name": name, "version": version.Version, "alias": alias}
	}
	write(t, filepath.Join(dir, "wrapper", "Chart.yaml"), map[string]any{
		"apiVersion": "v2", "name": "wrapper", "version": "0.1.0",
		"dependencies": []any{dep("a"), dep("b")},
	})
	write(t, filepath.Join(dir, "values.yaml"), map[string]any{"a": v, "b": v})
	if err := os.MkdirAll(filepath.Join(dir, "wrapper", "charts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(abs, filepath.Join(dir, "wrapper", "charts", name)); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("helm", "template", "r", filepath.Join(dir, "wrapper"), "-f", filepath.Join(dir, "values.yaml")).CombinedOutput()
	if name == "project-wrapper" {
		if err == nil || !strings.Contains(string(out), "its project subchart cannot see the alias") {
			t.Errorf("%s: an aliased project-wrapper is not refused: %s", values, out)
		}
		return
	}
	if err != nil {
		t.Errorf("%s: helm template: %v\n%s", values, err, out)
		return
	}
	seen := map[object]string{}
	copies := map[string]int{}
	for _, doc := range strings.Split(string(out), "\n---") {
		m := source.FindStringSubmatch(doc)
		if m == nil {
			continue
		}
		var o object
		if err := yaml.Unmarshal([]byte(doc), &o); err != nil {
			t.Fatalf("%s: %v\n%s", values, err, doc)
		}
		if o.Kind == "" {
			continue
		}
		copies[m[1]]++
		if other, ok := seen[o]; ok {
			t.Errorf("%s: %s %q is rendered by copy %s and copy %s", values, o.Kind, o.Metadata.Name, other, m[1])
		}
		seen[o] = m[1]
	}
	if copies["a"] != copies["b"] {
		t.Errorf("%s: copy a renders %d objects and copy b %d", values, copies["a"], copies["b"])
	}
}

func read(t *testing.T, path string, into any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(b, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

func write(t *testing.T, path string, v any) {
	t.Helper()
	b, err := yaml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}
