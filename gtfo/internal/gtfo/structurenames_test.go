// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"sort"
	"strings"
	"testing"
)

// mapOf reads a tree of terragrunt.hcl files with these sources and returns
// its map's Components by their unit, with each one's stack.
func mapOf(t *testing.T, sources map[string]string, stackFiles ...string) (map[string]*MapComponent, map[string]*MapStack, string) {
	t.Helper()
	root := t.TempDir()
	for _, f := range stackFiles {
		writeTG(t, root, f, "")
	}
	for unit, src := range sources {
		writeTG(t, root, unit+"/terragrunt.hcl", "terraform {\n  source = \""+src+"\"\n}\n")
	}
	units, err := ReadEstate(root, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Structure("t", units, root)
	if err != nil {
		t.Fatal(err)
	}
	comps, stacks := map[string]*MapComponent{}, map[string]*MapStack{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			comps[c.Units[0]], stacks[c.Units[0]] = c, s
		}
	}
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	return comps, stacks, strings.ReplaceAll(string(b), root, "<the machine's path>")
}

// A local module written as a path of the cloning machine is written relative
// to the tree, so the map can be committed.
func TestStructureSourcesRelativeToTree(t *testing.T) {
	c, _, enc := mapOf(t, map[string]string{
		"acct/region/a": "${get_terragrunt_dir()}/../../../modules/organizations",
		"acct/region/b": "${get_terragrunt_dir()}/../../../modules//app",
		"acct/region/c": "${get_terragrunt_dir()}/../../../../outside/net",
		"acct/region/d": "../../../modules/organizations",
	})
	if strings.Contains(enc, "<the machine's path>") {
		t.Errorf("the map names the machine's path:\n%s", enc)
	}
	for unit, want := range map[string]string{
		"acct/region/a": "./modules/organizations",
		"acct/region/b": "./modules//app",
		"acct/region/c": "../outside/net",
		"acct/region/d": "../../../modules/organizations",
	} {
		if got := c[unit].Source; got != want {
			t.Errorf("%s: source %q, want %q", unit, got, want)
		}
	}
	for unit, want := range map[string]string{
		"acct/region/a": "modules-organizations",
		"acct/region/b": "app",
		"acct/region/c": "outside-net",
	} {
		if got := c[unit].Package; got != want {
			t.Errorf("%s: package %q, want %q", unit, got, want)
		}
	}
}

// A source that ends //?ref= names its repository, not one shared Package.
func TestStructurePackageOfEmptySubdirectory(t *testing.T) {
	c, _, _ := mapOf(t, map[string]string{
		"a/b/folders": "git::https://example.com/org/terraform-google-folders.git//?ref=v1",
		"a/b/nat":     "git::git@example.com:org/terraform-google-cloud-nat.git//?ref=v2",
		"a/b/ssh":     "git@example.com:org/terraform-google-vpn.git//?ref=v3",
		"a/b/reg":     "tfr:///org/iam/google//?version=1",
		"a/b/short":   "github.com/org/terraform-google-dns//?ref=v1",
	})
	for unit, want := range map[string]string{
		"a/b/folders": "terraform-google-folders",
		"a/b/nat":     "terraform-google-cloud-nat",
		"a/b/ssh":     "terraform-google-vpn",
		"a/b/reg":     "org-iam-google",
		"a/b/short":   "terraform-google-dns",
	} {
		if got := c[unit].Package; got != want {
			t.Errorf("%s: package %q, want %q", unit, got, want)
		}
	}
}

// Names cut at 63 characters stay distinct, and each depends on its own path
// alone.
func TestStructureCutNames(t *testing.T) {
	long := "development-platform-dp-dev-01/europe-west2/compute/linux-server-"
	mod := "git::https://example.com/org/terragrunt-infrastructure-modules-example.git//modules/asg-alb-"
	one := map[string]string{"live/p/" + long + "bbb": mod + "service-b"}
	both := map[string]string{"live/p/" + long + "aaa": mod + "service-a"}
	for k, v := range one {
		both[k] = v
	}
	alone, _, _ := mapOf(t, one)
	two, _, _ := mapOf(t, both)
	var names, pkgs []string
	for unit, c := range two {
		names, pkgs = append(names, c.Name), append(pkgs, c.Package)
		if len(c.Name) > 63 || len(c.Package) > 63 {
			t.Errorf("%s: %q and %q are longer than 63", unit, c.Name, c.Package)
		}
		if was := alone[unit]; was != nil && (was.Name != c.Name || was.Package != c.Package) {
			t.Errorf("%s: another unit changed %q, %q into %q, %q", unit, was.Name, was.Package, c.Name, c.Package)
		}
	}
	sort.Strings(names)
	sort.Strings(pkgs)
	if names[0] == names[1] || pkgs[0] == pkgs[1] {
		t.Errorf("two units share a name: %q, %q", names, pkgs)
	}
}

// Terragrunt's generated .terragrunt-stack folder names nothing.
func TestStructureGeneratedStackFolder(t *testing.T) {
	src := "git::https://example.com/org/catalog.git//units/db?ref=v1"
	c, s, _ := mapOf(t, map[string]string{
		"prod/svc/.terragrunt-stack/db":             src,
		"prod/svc/.terragrunt-stack/roles/task":     src,
		"qa/.terragrunt-stack/db":                   src,
		"stage/app/.terragrunt-stack/data/database": src,
	}, "prod/svc/terragrunt.stack.hcl")
	for unit, want := range map[string][2]string{
		"prod/svc/.terragrunt-stack/db":             {"prod-svc", "db"},
		"prod/svc/.terragrunt-stack/roles/task":     {"prod-svc", "roles-task"},
		"qa/.terragrunt-stack/db":                   {"db", "db"},
		"stage/app/.terragrunt-stack/data/database": {"db", "db"},
	} {
		if got := [2]string{s[unit].Name, c[unit].Name}; got != want {
			t.Errorf("%s: stack and Component %q, want %q", unit, got, want)
		}
	}
	if got := s["prod/svc/.terragrunt-stack/db"].Stack; got != "prod/svc/terragrunt.stack.hcl" {
		t.Errorf("stack file %q", got)
	}
}

func TestStructureEmptyRootStackKeepsRepeatedEnvironments(t *testing.T) {
	const db = "github.com/example/catalog//db"
	const web = "github.com/example/catalog//web"
	_, stacks, _ := mapOf(t, map[string]string{
		"qa/db": db, "qa/web": web,
		"stage/db": db, "stage/web": web,
		"prod/db": db, "prod/web": web,
	}, "terragrunt.stack.hcl")

	for _, env := range []string{"qa", "stage", "prod"} {
		s := stacks[env+"/db"]
		if s == nil || s != stacks[env+"/web"] || s.Stack != "" || s.Name != "db-web" ||
			s.Instance != env || s.Environment != env || len(s.Components) != 2 {
			t.Errorf("%s should be an instance of db-web with two plain units: %+v", env, s)
		}
	}
}

func TestStructureUsesNearestGenerationDirectory(t *testing.T) {
	const source = "github.com/example/catalog//db"
	_, stacks, _ := mapOf(t, map[string]string{
		".terragrunt-stack/db":                          source,
		".terragrunt-stack/app/web":                     source,
		".terragrunt-stack/app/.terragrunt-stack/cache": source,
		"app/plain": source,
	}, "terragrunt.stack.hcl", ".terragrunt-stack/app/terragrunt.stack.hcl")

	for unit, want := range map[string]string{
		".terragrunt-stack/db":                          "terragrunt.stack.hcl",
		".terragrunt-stack/app/web":                     "terragrunt.stack.hcl",
		".terragrunt-stack/app/.terragrunt-stack/cache": ".terragrunt-stack/app/terragrunt.stack.hcl",
		"app/plain": "",
	} {
		if s := stacks[unit]; s == nil || s.Stack != want {
			t.Errorf("%s: want stack file %q, got %+v", unit, want, s)
		}
	}
}
