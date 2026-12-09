// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package coverage

import (
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

func TestCeilings(t *testing.T) {
	lock := []byte(`provider "registry.opentofu.org/hashicorp/aws" {
  version     = "6.80.0"
  constraints = ">= 6.0.0"
}

provider "registry.opentofu.org/hashicorp/random" {
  version = "3.9.1"
}

provider "registry.opentofu.org/hashicorp/newthing" {
  version = "0.1.0"
}

provider "registry.opentofu.org/azure/azapi" {
  version = "2.9.0"
}
`)
	over := Ceilings{"aws": "6.75.0", "random": "3.9.1"}.over(locked(lock))
	if len(over) != 2 || over["aws"] != "6.75.0" || over["newthing"] != "" {
		t.Fatalf("over = %v", over)
	}
}

func TestEveryAliasIsMocked(t *testing.T) {
	got := testFile([]string{"aws"}, []byte("provider \"aws\" {\n  region = \"x\"\n}\nprovider \"aws\" {\n  alias = \"east\"\n}\n"))
	if strings.Count(got, `mock_provider "aws"`) != 2 || !strings.Contains(got, `alias = "east"`) || !strings.Contains(got, "command = plan") {
		t.Fatal(got)
	}
	if strings.Contains(got, "apply") {
		t.Fatal("the test must only plan")
	}
}

func TestPlanState(t *testing.T) {
	out := []byte(`{"type":"test_plan","test_plan":{"format_version":"1.2","planned_values":{"root_module":{"child_modules":[{"address":"module.vpc","resources":[` +
		`{"address":"module.vpc.aws_vpc.this","mode":"managed","type":"aws_vpc","name":"this","provider_name":"registry.opentofu.org/hashicorp/aws","values":{"id":"x"}}]}]}}}}` + "\n")
	b, err := planState(out)
	if err != nil {
		t.Fatal(err)
	}
	st, err := gtfo.ParseState(b)
	if err != nil {
		t.Fatal(err)
	}
	got := gtfo.Outcomes(st, gtfo.ConvertState(st, &gtfo.KCC{}, gtfo.Options{}))
	if len(got) != 1 || got[0].Class != gtfo.ClassGap || got[0].Type != "aws_vpc" {
		t.Fatalf("%+v", got)
	}
}

func TestPlanError(t *testing.T) {
	_, err := planState([]byte(`{"type":"diagnostic","diagnostic":{"severity":"error","summary":"Bad","detail":"value"}}` + "\n"))
	if err == nil || err.Error() != "Bad: value" {
		t.Fatal(err)
	}
}

func TestMeasure(t *testing.T) {
	c := Corpus{Modules: []Module{{Module: "a", Cloud: "aws", Downloads: 3}, {Module: "g", Cloud: "google", Downloads: 1}}}
	ok := gtfo.Outcome{Provider: "google", Type: "google_x", Class: gtfo.ClassConverted}
	gap := gtfo.Outcome{Provider: "aws", Type: "aws_vpc", Class: gtfo.ClassGap}
	skip := gtfo.Outcome{Class: gtfo.ClassTerraformOnly}
	r := Measure(c, []Example{
		{Module: "a", Name: "one", Outcomes: []gtfo.Outcome{gap, skip}},
		{Module: "a", Name: "two", Error: "no"},
		{Module: "g", Name: "one", Outcomes: []gtfo.Outcome{ok, ok}},
	})
	if r.Headline != 25 || r.Clouds["google"] != 100 || r.ExamplesGapFree != 1 || r.ExamplesFailed != 1 || r.All != (Share{Converted: 2, Total: 3}) {
		t.Fatalf("%+v", r)
	}
	if len(r.Gaps) != 1 || r.Gaps[0].Weight != 3 {
		t.Fatalf("%+v", r.Gaps)
	}
	if !strings.Contains(r.Markdown(), "25.0% of the cloud resources") {
		t.Fatal(r.Markdown())
	}
}

func TestUndeclaredProvidersAreNamed(t *testing.T) {
	lock := map[string]string{"registry.opentofu.org/azure/azapi": "2.9.0", "registry.opentofu.org/hashicorp/aws": "6.0.0", "registry.opentofu.org/azure/modtm": "0.3.0"}
	got := undeclared(lock, []byte(`modtm = { source = "Azure/modtm" }`))
	if len(got) != 1 || !strings.Contains(got[0], `source = "azure/azapi"`) {
		t.Fatalf("%q", got)
	}
}

func TestRequiredVariablesGetValues(t *testing.T) {
	got := inputs([]byte(`variable "project_id" {
  type = string
}
variable "zones" {
  type = list(string)
}
variable "labels" {
  type    = map(string)
  default = {}
}
`))
	if got != "variables {\n  project_id = \"bench-project\"\n  zones = [\"us-central1-a\"]\n}\n" {
		t.Fatal(got)
	}
}

// HasMapping answers false for azurerm and kubernetes without asking the
// converter: the day it converts one, this fails and HasMapping must learn it.
func TestUnconvertedProvidersStayUnmapped(t *testing.T) {
	for provider, typ := range map[string]string{"azurerm": "azurerm_resource_group", "kubernetes": "kubernetes_namespace"} {
		st := &gtfo.State{Version: 4, Resources: []gtfo.StateResource{{
			Mode: "managed", Type: typ, Name: "this", Provider: `provider["registry.opentofu.org/hashicorp/` + provider + `"]`,
			Instances: []gtfo.StateInstance{{Attributes: map[string]any{"name": "x"}}},
		}}}
		if n := len(gtfo.ConvertState(st, &gtfo.KCC{}, gtfo.Options{}).Objects); n != 0 || gtfo.HasMapping(&gtfo.KCC{}, provider, typ) {
			t.Errorf("%s: %d objects", provider, n)
		}
	}
}
