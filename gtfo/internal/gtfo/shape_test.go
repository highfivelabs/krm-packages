// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

func TestStructureShapeGoldens(t *testing.T) {
	for _, name := range []string{"gruntwork", "mixed", "no-pattern"} {
		t.Run(name, func(t *testing.T) {
			root := filepath.Join("testdata", "structure-shapes", name)
			units, err := ReadEstate(root, TerragruntOptions{})
			if err != nil {
				t.Fatal(err)
			}
			m, err := Structure(name, units, root)
			if err != nil {
				t.Fatal(err)
			}
			// The map also contains digests for detecting edits. The diagram
			// exposes the shape, instance labels and wiring without them.
			diagram, err := BuildDiagram(m, DiagramOptions{})
			if err != nil {
				t.Fatal(err)
			}
			got, err := yaml.Marshal(diagram)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(root + ".golden.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("diagram differs from golden:\n%s", got)
			}
		})
	}
}

func TestShapeRequiresEqualWiringAndSuggestsNearMatch(t *testing.T) {
	const mysql = `terraform { source = "github.com/example/catalog//mysql" }`
	const web = `terraform { source = "github.com/example/catalog//web" }
dependency "mysql" { config_path = "../db" }
inputs = { endpoint = dependency.mysql.outputs.endpoint }
`
	root := writeEstate(t, map[string]string{
		"qa/db/terragrunt.hcl": mysql, "qa/service/terragrunt.hcl": web,
		"stage/db/terragrunt.hcl": mysql, "stage/site/terragrunt.hcl": web,
		"prod/db/terragrunt.hcl": mysql, "prod/service/terragrunt.hcl": web,
		"prod/extra/terragrunt.hcl": `terraform { source = "github.com/example/catalog//extra" }`,
		"test/db/terragrunt.hcl":    mysql, "test/service/terragrunt.hcl": strings.ReplaceAll(web, ".outputs.endpoint", ".outputs.port"),
	})
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("test", units, root)
	if err != nil {
		t.Fatal(err)
	}
	qa, qaWeb := m.Component("qa/service")
	stage, stageWeb := m.Component("stage/site")
	prod, _ := m.Component("prod/service")
	test, _ := m.Component("test/service")
	if qa.Name != stage.Name || qaWeb.Name != stageWeb.Name || qa.Name == prod.Name || qa.Name == test.Name {
		t.Fatalf("unexpected matching: qa=%+v stage=%+v prod=%+v test=%+v", qa, stage, prod, test)
	}
	if len(m.Findings) != 1 || m.Findings[0].Type != "near-match" || !strings.Contains(m.Findings[0].Reason, qa.Name) {
		t.Fatalf("want one finding suggesting %q, got %+v", qa.Name, m.Findings)
	}
}

func TestStructureUsesUnanimousFileOwnership(t *testing.T) {
	root := writeEstate(t, map[string]string{
		".github/CODEOWNERS":   "* @example/platform\n/live/** @example/payments\n",
		"live/prod/db/main.tf": "",
		"live/qa/db/main.tf":   "",
	})
	opt := ImportOptions{Base: root, Dir: root, Repository: root}
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	if m.Team != "payments" {
		t.Fatalf("Team %q, want payments", m.Team)
	}
	writeTG(t, root, "live/qa/OWNERS", "team: search\n")
	m, err = Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	if m.Team != DefaultTeam {
		t.Fatalf("Team %q, want %s when owners differ", m.Team, DefaultTeam)
	}
}

func TestShapeKeepsExistingTemplateWhenAnInstanceGainsAUnit(t *testing.T) {
	const source = `terraform { source = "github.com/example/catalog//db" }`
	root := writeEstate(t, map[string]string{
		"qa/db/terragrunt.hcl":    source,
		"stage/db/terragrunt.hcl": source,
	})
	opt := ImportOptions{Base: root, Dir: root}
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	opt.Prev, err = Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	before, first := opt.Prev.Component("qa/db")
	writeTG(t, root, "qa/dns/terragrunt.hcl", `terraform { source = "github.com/example/catalog//dns" }`)
	units, err = ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	after, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	qa, db := after.Component("qa/db")
	stage, _ := after.Component("stage/db")
	if qa.Name != before.Name || qa.Name != stage.Name || db.ID != first.ID || len(qa.Components) != 1 {
		t.Fatalf("existing template changed: qa=%+v stage=%+v db=%+v", qa, stage, db)
	}
	dns, _ := after.Component("qa/dns")
	if dns == nil || dns.Name == qa.Name || len(after.Findings) != 1 || after.Findings[0].Type != "shape-change" {
		t.Fatalf("new singleton=%+v findings=%+v", dns, after.Findings)
	}
}

func TestShapeKeepsAccountAndRegionForScopedImport(t *testing.T) {
	repo, err := filepath.Abs(filepath.Join("testdata", "structure-shapes", "gruntwork"))
	if err != nil {
		t.Fatal(err)
	}
	region := filepath.Join(repo, "non-prod", "us-east-1")
	opt := ImportOptions{Base: region, Dir: region, Repository: repo}
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Stacks) != 2 {
		t.Fatalf("instances: %+v", m.Stacks)
	}
	for _, stack := range m.Stacks {
		if stack.Labels["account"] != "non-prod" || stack.Labels["region"] != "us-east-1" {
			t.Errorf("instance %s labels: %+v", stack.Instance, stack.Labels)
		}
	}
}

func TestStackLabelsUseAncestorAboveRegionAsAccount(t *testing.T) {
	got := stackLabels("live/account-01/europe-west2/compute/qa")
	if got["region"] != "europe-west2" || got["account"] != "account-01" || got["path-4"] != "compute" {
		t.Fatalf("labels: %v", got)
	}
}
