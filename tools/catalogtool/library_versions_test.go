// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckLibraryVersions(t *testing.T) {
	const chart = "lib/x/Chart.yaml"
	meta := func(v string) string { return "type: library\nversion: " + v + "\n" }
	for name, c := range map[string]struct {
		change map[string]string // path to content; "" deletes
		want   string            // "" passes
	}{
		"unbumped":         {map[string]string{"lib/x/templates/a.tpl": "b"}, "bump Chart.yaml above 1.0.0"},
		"docs unbumped":    {map[string]string{"lib/x/README.md": "b"}, "bump"},
		"bumped":           {map[string]string{"lib/x/templates/a.tpl": "b", chart: meta("1.0.1")}, ""},
		"lowered":          {map[string]string{chart: meta("0.9.0")}, "bump"},
		"not semver":       {map[string]string{chart: meta("1.1")}, "semantic version"},
		"chart file gone":  {map[string]string{chart: ""}, "bump"},
		"library deleted":  {map[string]string{chart: "", "lib/x/templates/a.tpl": ""}, ""},
		"new library":      {map[string]string{"lib/y/Chart.yaml": meta("0.1.0")}, ""},
		"shared templates": {map[string]string{"lib/_shared.tpl": "b"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=Fixture", "-c", "user.email=fixture@example.test", "-c", "commit.gpgsign=false"}, args...)...)
				cmd.Dir = dir
				cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			commit := func(files map[string]string) {
				t.Helper()
				for path, content := range files {
					full := filepath.Join(dir, path)
					if content == "" {
						if err := os.Remove(full); err != nil {
							t.Fatal(err)
						}
						continue
					}
					if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				git("add", "-A")
				git("commit", "-qm", "Change")
			}
			git("init", "-q")
			commit(map[string]string{chart: meta("1.0.0"), "lib/x/templates/a.tpl": "a"})
			commit(c.change)
			err := checkLibraryVersions(dir, "HEAD^1", "HEAD")
			if (c.want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}
