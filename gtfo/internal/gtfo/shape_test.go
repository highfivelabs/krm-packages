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

const (
	shapeDB  = `terraform { source = "github.com/example/catalog//db" }`
	shapeWeb = `terraform { source = "github.com/example/catalog//web" }`
)

func readShapeImport(t *testing.T, opt ImportOptions) *StructureMap {
	t.Helper()
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShapeKeepsDifferentTeamsSeparate(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		owners       map[string]string
	}{
		{
			name:   "CODEOWNERS",
			owners: map[string]string{".github/CODEOWNERS": "/payments/ @example/payments\n/search/ @example/search\n"},
		},
		{
			name: "OWNERS",
			owners: map[string]string{
				".github/CODEOWNERS": "* @example/platform\n",
				"payments/OWNERS":    "team: payments\n",
				"search/OWNERS":      "team: search\n",
			},
		},
		{name: "team directories", prefix: "teams/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := writeEstate(t, tc.owners)
			for _, team := range []string{"payments", "search"} {
				dir := tc.prefix + team + "/dev/"
				writeTG(t, root, dir+"db/terragrunt.hcl", shapeDB)
				writeTG(t, root, dir+"web/terragrunt.hcl", shapeWeb)
			}
			m := readShapeImport(t, ImportOptions{Base: root, Dir: root, Repository: root})
			payments, _ := m.Component(tc.prefix + "payments/dev/db")
			search, _ := m.Component(tc.prefix + "search/dev/db")
			if len(m.Stacks) != 2 || payments == nil || search == nil || payments.Name == search.Name ||
				payments.Instance != "" || search.Instance != "" {
				t.Fatalf("want separate singleton stacks, got payments=%+v search=%+v", payments, search)
			}
			for _, team := range []string{"payments", "search"} {
				db, _ := m.Component(tc.prefix + team + "/dev/db")
				web, _ := m.Component(tc.prefix + team + "/dev/web")
				if db != web || len(db.Components) != 2 {
					t.Errorf("%s units do not share a singleton: db=%+v web=%+v", team, db, web)
				}
			}
			if len(m.Findings) != 1 || m.Findings[0].Type != "team-boundary" || !m.Findings[0].Accepted ||
				!strings.Contains(m.Findings[0].Reason, "payments/dev") || !strings.Contains(m.Findings[0].Reason, "search/dev") {
				t.Errorf("want advisory finding naming both directories, got %+v", m.Findings)
			}
		})
	}
}

func TestShapeTemplateKeepsOwnersOfPreviouslyImportedInstances(t *testing.T) {
	root := writeEstate(t, map[string]string{
		"east/qa/db/terragrunt.hcl": shapeDB,
		"west/qa/db/terragrunt.hcl": shapeDB,
		"west/OWNERS":               "team: payments\n",
	})
	opt := ImportOptions{Base: root, Dir: root}
	opt.Prev = readShapeImport(t, opt)
	east, _ := opt.Prev.Component("east/qa/db")
	west, _ := opt.Prev.Component("west/qa/db")
	if east == nil || west == nil || east.Name != west.Name || east.Instance == "" {
		t.Fatalf("expected existing shared template, got east=%+v west=%+v", east, west)
	}

	writeTG(t, root, "east/prod/db/terragrunt.hcl", shapeDB)
	writeTG(t, root, "east/prod/OWNERS", "team: search\n")
	opt.Dir = filepath.Join(root, "east")
	m := readShapeImport(t, opt)
	prod, _ := m.Component("east/prod/db")
	if prod == nil || prod.Name == east.Name || prod.Instance != "" ||
		len(m.Findings) != 1 || m.Findings[0].Type != "team-boundary" {
		t.Fatalf("new instance should stay separate from the previous template: prod=%+v findings=%+v", prod, m.Findings)
	}
}

func TestShapeSharesTemplateForRepeatedMixedTiers(t *testing.T) {
	const vpc = `terraform { source = "github.com/example/catalog//vpc" }`
	const app = `terraform { source = "github.com/example/catalog//app" }
dependency "network" { config_path = "../vpc" }
inputs = { network_id = dependency.network.outputs.id }
`
	root := writeEstate(t, map[string]string{
		"qa/vpc/terragrunt.hcl": vpc, "qa/app/terragrunt.hcl": app,
		"stage/vpc/terragrunt.hcl": vpc, "stage/app/terragrunt.hcl": app,
		"prod/vpc/terragrunt.hcl": vpc, "prod/app/terragrunt.hcl": app,
	})
	opt := ImportOptions{Base: root, Dir: root}
	m := readShapeImport(t, opt)
	if len(m.Stacks) != 3 {
		t.Fatalf("want three StackInstances, got %+v", m.Stacks)
	}
	const template = "app-vpc"
	for _, env := range []string{"qa", "stage", "prod"} {
		vpc, _ := m.Component(env + "/vpc")
		app, _ := m.Component(env + "/app")
		if vpc == nil || vpc != app || vpc.Instance != env || vpc.Environment != env ||
			vpc.Name != template || len(vpc.Components) != 2 {
			t.Errorf("%s should have an instance of %s with both units: vpc=%+v app=%+v", env, template, vpc, app)
		}
	}

	checkFinding := func(m *StructureMap) {
		t.Helper()
		if len(m.Findings) != 1 || m.Findings[0].Type != "mixed-tiers" ||
			m.Findings[0].Source != template || !m.Findings[0].Accepted {
			t.Errorf("want one mixed-tier advisory on %s, got %+v", template, m.Findings)
		}
	}
	checkFinding(m)
	opt.Prev, opt.Dir = m, filepath.Join(root, "qa")
	checkFinding(readShapeImport(t, opt))

	t.Run("different explicit owners", func(t *testing.T) {
		writeTG(t, root, "qa/OWNERS", "team: application\n")
		writeTG(t, root, "stage/OWNERS", "team: application\n")
		writeTG(t, root, "prod/OWNERS", "team: platform\n")
		m := readShapeImport(t, ImportOptions{Base: root, Dir: root})
		qa, _ := m.Component("qa/vpc")
		stage, _ := m.Component("stage/vpc")
		prod, _ := m.Component("prod/vpc")
		if len(m.Stacks) != 3 || qa == nil || stage == nil || prod == nil ||
			qa.Name != template || stage.Name != template || prod.Name != "prod" || prod.Instance != "" {
			t.Fatalf("want qa and stage to share a template and prod to stay separate: qa=%+v stage=%+v prod=%+v", qa, stage, prod)
		}
	})
}

func TestReadImportRejectsScopedModuleLibrary(t *testing.T) {
	root := writeEstate(t, map[string]string{
		"modules/db/main.tf": `resource "example_db" "test" {}`,
	})
	dir := filepath.Join(root, "modules", "db")
	if _, err := ReadImport(ImportOptions{Base: dir, Dir: dir, Repository: root}, TerragruntOptions{}); err == nil ||
		!strings.Contains(err.Error(), "is in a modules library: import a root that uses the module") {
		t.Fatalf("want module library rejection, got %v", err)
	}
}

func TestShapeExtendsOlderTemplateWithItsNames(t *testing.T) {
	root := writeEstate(t, map[string]string{
		"qa/db/terragrunt.hcl": shapeDB, "qa/web/terragrunt.hcl": shapeWeb,
		"stage/db/terragrunt.hcl": shapeDB, "stage/web/terragrunt.hcl": shapeWeb,
	})
	opt := ImportOptions{Base: root, Dir: root}
	opt.Prev = readShapeImport(t, opt)
	for _, s := range opt.Prev.Stacks {
		s.Name = "service-template"
	}
	for _, env := range []string{"qa", "stage"} {
		_, db := opt.Prev.Component(env + "/db")
		_, web := opt.Prev.Component(env + "/web")
		db.Name, db.Package = "datastore", "sql-package"
		web.Name, web.Package = "frontend", "http-package"
	}

	// Prod sorts first and has the inverse unit order of the older
	// instances, so both names must follow the matched modules.
	writeTG(t, root, "prod/a-web/terragrunt.hcl", shapeWeb)
	writeTG(t, root, "prod/z-db/terragrunt.hcl", shapeDB)
	m := readShapeImport(t, opt)
	if len(m.Stacks) != 3 {
		t.Fatalf("want three instances, got %d", len(m.Stacks))
	}
	for _, tc := range []struct{ unit, name, pkg string }{
		{"prod/z-db", "datastore", "sql-package"},
		{"prod/a-web", "frontend", "http-package"},
	} {
		s, c := m.Component(tc.unit)
		if s == nil || s.Name != "service-template" || s.Instance != "prod" || c.Name != tc.name || c.Package != tc.pkg {
			t.Errorf("%s did not inherit template names: stack=%+v component=%+v", tc.unit, s, c)
		}
	}
}

func TestImportRestoresMissingLegacyComponentIDs(t *testing.T) {
	root := writeEstate(t, map[string]string{
		"qa/db/terragrunt.hcl":    shapeDB,
		"stage/db/terragrunt.hcl": shapeDB,
	})
	opt := ImportOptions{Base: root, Dir: root}
	opt.Prev = readShapeImport(t, opt)
	opt.Prev.Base = ""
	for _, s := range opt.Prev.Stacks {
		s.Components[0].ID = ""
	}
	m := readShapeImport(t, opt)
	for _, env := range []string{"qa", "stage"} {
		_, c := m.Component(env + "/db")
		want := "db@" + env + ":" + env + "/db"
		if c == nil || c.ID != want {
			t.Errorf("%s: want restored ID %q, got %+v", env, want, c)
		}
	}
	if len(m.Findings) != 0 {
		t.Errorf("restoring IDs should avoid duplicate ID findings: %+v", m.Findings)
	}
}

func TestShapeUsesDirectoryEnvironmentForInstance(t *testing.T) {
	const config = shapeDB + "\ninputs = { environment = \"shared\" }\n"
	root := writeEstate(t, map[string]string{
		"qa/db/terragrunt.hcl":   config,
		"prod/db/terragrunt.hcl": config,
	})
	m := readShapeImport(t, ImportOptions{Base: root, Dir: root})
	if m.Environment != "shared" {
		t.Fatalf("expected the units to supply a default Environment, got %q", m.Environment)
	}
	for _, env := range []string{"qa", "prod"} {
		s, _ := m.Component(env + "/db")
		if s == nil || s.Instance != env || s.Environment != env {
			t.Errorf("directory %s should name its own Environment, got %+v", env, s)
		}
	}
}

func TestGruntworkResolvesExposedModuleSources(t *testing.T) {
	root := filepath.Join("testdata", "structure-shapes", "gruntwork")
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(units) != 6 {
		t.Fatalf("want six live units, got %d", len(units))
	}
	modules := map[string]string{"mysql": "mysql", "webserver-cluster": "asg-alb-service"}
	for _, u := range units {
		module := modules[filepath.Base(u.Dir)]
		want := "git::git@github.com:gruntwork-io/terragrunt-infrastructure-modules-example.git//modules/" + module + "?ref=v0.8.0"
		if module == "" || u.Source != want || len(u.Findings) != 0 {
			t.Errorf("%s: resolved source %q, want %q, findings %+v", u.Rel, u.Source, want, u.Findings)
		}
	}
}
