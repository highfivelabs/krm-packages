// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeTG(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A generated unit (terragrunt stack generate) reads values.* from the
// terragrunt.values.hcl beside it: in inputs and in a dependency's
// config_path. BND-469 slice 1.
func TestTerragruntReadsValues(t *testing.T) {
	root := t.TempDir()
	writeTG(t, root, "projects/p/terragrunt.hcl", `
terraform { source = "./m" }
inputs = { project_id = "p1" }
`)
	writeTG(t, root, "networks/n/terragrunt.hcl", `
terraform { source = "./m" }
dependency "project" { config_path = values.project }
inputs = {
  project_id = dependency.project.outputs.project_id
  name       = values.name
  subnets    = values.subnets
}
`)
	writeTG(t, root, "networks/n/terragrunt.values.hcl", `
project = "../../projects/p"
name    = "us"
subnets = { a = { region = "r1" } }
`)
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var n *TGUnit
	for _, u := range units {
		if u.Rel == "networks/n" {
			n = u
		}
	}
	if n == nil {
		t.Fatal("unit networks/n not read")
	}
	for _, f := range n.Findings {
		if f.Class == "unevaluated" {
			t.Errorf("unevaluated finding: %s", f.Reason)
		}
	}
	if len(n.Dependencies) != 1 || filepath.Base(n.Dependencies[0].Dir) != "p" {
		t.Fatalf("dependencies %+v, want one on projects/p", n.Dependencies)
	}
	if _, ok := n.Inputs["name"]; !ok {
		t.Errorf("input name from values.name not read: %v", n.Inputs)
	}
	if _, ok := n.Inputs["subnets"]; !ok {
		t.Errorf("input subnets from values.subnets not read: %v", n.Inputs)
	}
}

// On tf-infra's real tree (a sibling checkout; skipped without it) no
// values.* finding remains.
func TestTerragruntValuesOnTfInfra(t *testing.T) {
	dir := tfInfraDir(t)
	units, err := ReadEstate(dir, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	deps := 0
	for _, u := range units {
		deps += len(u.Dependencies)
		for _, f := range u.Findings {
			// An expression that indexes a dependency's output by a value is a
			// different limit (the output is Terraform's to know); the others
			// read values.* alone and must evaluate.
			if f.Class == "unevaluated" && strings.Contains(f.Reason, "values") && !strings.Contains(f.Reason, "dependency's output") {
				t.Errorf("%s: %s", u.Rel, f.Reason)
			}
		}
	}
	if deps < 25 {
		t.Errorf("%d dependencies read on tf-infra, want at least 25", deps)
	}
}

// tfInfraDir finds tf-infra's terragrunt tree in a checkout beside this
// repository (a worktree sits deeper, so each ancestor is tried).
func tfInfraDir(t *testing.T) string {
	t.Helper()
	wd, _ := os.Getwd()
	for d := wd; d != filepath.Dir(d); d = filepath.Dir(d) {
		p := filepath.Join(d, "tf-infra", "terragrunt")
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	t.Skip("no tf-infra checkout beside this repository")
	return ""
}
