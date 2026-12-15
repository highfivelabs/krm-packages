// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package chartdeps

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildPackagesNestedFileDependencies(t *testing.T) {
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	root := t.TempDir()
	library := filepath.Join(root, "lib")
	child := filepath.Join(root, "child")
	wrapper := filepath.Join(root, "wrapper")
	writeChart(t, library, "name: lib\ntype: library\n")
	writeChart(t, child, "name: child\ndependencies:\n- {name: lib, version: 1.0.0, repository: file://../lib}\n")
	writeChart(t, wrapper, "name: wrapper\ndependencies:\n- {name: child, version: 1.0.0, repository: file://../child}\n")
	for _, dir := range []string{child, wrapper} {
		if out, err := exec.Command("helm", "dependency", "update", "--skip-refresh", dir).CombinedOutput(); err != nil {
			t.Fatalf("fixture lock: %v\n%s", err, out)
		}
		if err := os.RemoveAll(filepath.Join(dir, "charts")); err != nil {
			t.Fatal(err)
		}
	}
	if err := Build(wrapper); err != nil {
		t.Fatal(err)
	}
	pkg := filepath.Join(wrapper, "charts", "child-1.0.0.tgz")
	if out, err := exec.Command("tar", "-tzf", pkg).CombinedOutput(); err != nil || !strings.Contains(string(out), "child/charts/lib/Chart.yaml") {
		t.Fatalf("nested library was not packaged: %v\n%s", err, out)
	}
}

func TestBuildRequiresLockBeforeFetching(t *testing.T) {
	dir := t.TempDir()
	writeChart(t, dir, "name: app\ndependencies:\n- {name: lib, version: 1.0.0, repository: oci://example.invalid/charts}\n")
	if err := Build(dir); err == nil || !strings.Contains(err.Error(), "Chart.lock") {
		t.Fatalf("wanted a missing Chart.lock error, got %v", err)
	}
}

func writeChart(t *testing.T, dir, metadata string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Chart.yaml"), []byte("apiVersion: v2\nversion: 1.0.0\n"+metadata), 0o644); err != nil {
		t.Fatal(err)
	}
}
