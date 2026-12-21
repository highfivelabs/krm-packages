// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"sigs.k8s.io/yaml"
)

const decisionHeader = "apiVersion: gtfo.highfivelabs.dev/v1\nkind: Decisions\n"

func decisionTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range files {
		file := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestDecisionScopes(t *testing.T) {
	root := decisionTree(t, map[string]string{
		".gtfo.yaml": decisionHeader + `team: systems
sourcePins: {org/modules@main: aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa}
`,
		"live/.gtfo.yaml": `stacks:
- instance: edge
  template: network
  include: [east/**/edge]
- instance: core
  include: [west]
`,
		"live/east/dev/edge/.gtfo.yaml":     "team: platform\n",
		"live/east/dev/edge/app/.gtfo.yaml": "component: gateway\n",
		"live/east/other/main.tf":           "",
		"live/west/app/main.tf":             "",
		"modules/app/.gtfo.yaml":            "package: {name: gateway, chart: app, version: 0.1.0}\n",
	})
	d, err := ReadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	east := d.At("live/east/dev/edge/app")
	west := d.At("live/west/app")
	if east.Stack.Instance != "edge" || east.Team != "platform" || east.Component != "gateway" ||
		west.Stack.Instance != "core" || west.Team != "systems" || len(west.SourcePins) != 1 {
		t.Fatalf("east %+v, west %+v", east, west)
	}
	if d.At("live/east/other").Stack != nil || d.At("modules/app").Package.Chart != "app" {
		t.Fatal("the declarations escaped their scopes")
	}
}

func TestDecisionNarrowing(t *testing.T) {
	root := decisionTree(t, map[string]string{
		".gtfo.yaml":          decisionHeader + "stack: {instance: app, template: platform, include: [live]}\n",
		"live/.gtfo.yaml":     "stack: {include: [east]}\n",
		"live/east/a/main.tf": "",
		"live/west/b/main.tf": "",
	})
	d, err := ReadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	if east := d.At("live/east/a"); east.Stack == nil || east.Stack.Template != "platform" || east.Stack.Instance != "app" {
		t.Fatalf("east %+v", east)
	}
	if d.At("live/west/b").Stack != nil {
		t.Fatal("the narrowed ancestor still claims the excluded branch")
	}
}

func TestDecisionErrors(t *testing.T) {
	for _, tc := range []struct{ name, top, child, want string }{
		{"overlapping includes", "include: [live, live/east]\n", "", "overlap"},
		{"two instances", "stacks: [{instance: one, include: [live]}, {instance: two, include: [live/east]}]\n", "", "two StackInstances"},
		{"overlapping descendant instances", "stack: {instance: one, include: [live]}\n", "stack: {instance: two, include: [east]}\n", "two StackInstances"},
		{"widened", "stack: {instance: one, include: [live/east]}\n", "stack: {include: [east, west]}\n", "widens"},
		{"widened after narrowing", "stack: {instance: one, include: [live/east]}\n", "stack: {}\n", "widens"},
		{"escape", "include: [../outside]\n", "", "relative"},
		{"missing", "include: [typo/*]\n", "", "matches no directories"},
		{"unknown option", "stak: anything\n", "", "not found"},
		{"duplicate key", "team: a\nteam: b\n", "", "already"},
		{"second document", "---\nteam: a\n", "", "one YAML document"},
		{"later version", "apiVersion: gtfo.highfivelabs.dev/v2\nkind: Decisions\nnewField: 1\n", "", `unsupported apiVersion "gtfo.highfivelabs.dev/v2"`},
		{"wrong kind", "apiVersion: gtfo.highfivelabs.dev/v1\nkind: Stack\n", "", `unsupported kind "Stack"`},
		{"no version", "team: a\n", "", "are required at the root"},
		{"child version", "", "apiVersion: gtfo.highfivelabs.dev/v2\n", "unsupported apiVersion"},
		{"overlapping rules", "rules: [{address: a, target: {kind: X}, identity: [id], name: {prefix: a, from: identityHash}}, {address: a, target: {kind: X}, identity: [id], name: {prefix: b, from: identityHash}}]\n", "", "overlapping rules"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			header := decisionHeader
			// These cases write the root's version themselves.
			if tc.name == "later version" || tc.name == "wrong kind" || tc.name == "no version" {
				header = ""
			}
			files := map[string]string{
				".gtfo.yaml":          header + tc.top,
				"live/east/a/main.tf": "",
				"live/west/b/main.tf": "",
			}
			if tc.child != "" {
				files["live/.gtfo.yaml"] = tc.child
			}
			_, err := ReadDecisions(decisionTree(t, files))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
		})
	}
}

func TestGeneratedPathKeepsAuthoredComponentName(t *testing.T) {
	root := decisionTree(t, map[string]string{
		".gtfo.yaml":          decisionHeader,
		"live/dev/.gtfo.yaml": "stack: {template: storage, components: {db: store}}\n",
		"live/dev/.terragrunt-stack/db/terragrunt.hcl": "",
	})
	d, err := ReadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	unit := d.At("live/dev/.terragrunt-stack/db")
	if unit.Component != "store" || unit.Stack == nil || unit.Stack.Template != "storage" {
		t.Fatalf("generated unit: %+v", unit)
	}
}

func TestDecisionModuleAndCallerSettings(t *testing.T) {
	root := decisionTree(t, map[string]string{
		".gtfo.yaml":                 decisionHeader + "bindings: {name: {value: defaultName}}\n",
		"modules/net/.gtfo.yaml":     "package: {name: network, chart: vpc, version: 1.2.3}\nbindings: {name: {value: networkName}}\n",
		"live/dev/.gtfo.yaml":        "environment: dev\n",
		"live/dev/net/main.tf":       "",
		"live/dev/custom/.gtfo.yaml": "bindings: {name: {value: customName}}\npackage: {version: 1.2.4}\n",
		"live/dev/custom/main.tf":    "",
	})
	d, err := ReadDecisions(root)
	if err != nil {
		t.Fatal(err)
	}
	net := d.forCaller("live/dev/net", "modules/net")
	custom := d.forCaller("live/dev/custom", "modules/net")
	if net.Stack == nil || net.Stack.Dir != "live/dev" || net.Bindings["name"].Value != "networkName" ||
		custom.Package != (PackageDecision{Name: "network", Chart: "vpc", Version: "1.2.4"}) ||
		custom.Bindings["name"].Value != "customName" {
		t.Fatalf("net %+v, custom %+v", net, custom)
	}
}

func TestSurveyDecisionSchema(t *testing.T) {
	schema, err := jsonschema.NewCompiler().Compile("../../schema/gtfo.v1.json")
	if err != nil {
		t.Fatal(err)
	}
	root := "../../../testdata/gtfo-files"
	n := 0
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Name() != ".gtfo.yaml" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel := relTo(root, p)
		t.Run(rel, func(t *testing.T) {
			if _, err := parseDecisionFile(b, strings.Count(rel, "/") == 1); err != nil {
				t.Fatal(err)
			}
			var example any
			if err := yaml.UnmarshalStrict(b, &example); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(example); err != nil {
				t.Fatal(err)
			}
		})
		n++
		return nil
	})
	if err != nil || n == 0 {
		t.Fatalf("survey examples: %d, %v", n, err)
	}
}

func TestReadDecisionsRejectsLegacyName(t *testing.T) {
	for _, name := range []string{".gtfo", "live/.gtfo"} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			path := filepath.Join(repo, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := ReadDecisions(DecisionRoot(repo, filepath.Join(repo, "live")))
			if err == nil || !strings.Contains(err.Error(), ".gtfo: gtfo decisions files are named .gtfo.yaml; rename it") {
				t.Fatalf("ReadDecisions: %v", err)
			}
		})
	}
}
