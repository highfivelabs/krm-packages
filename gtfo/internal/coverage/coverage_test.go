// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package coverage

import (
	"slices"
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
		{Module: "a", Name: "one", Outcomes: []gtfo.Outcome{gap, {Provider: "aws", Type: "aws_nonesuch", Class: gtfo.ClassTerraformOnly}, skip}},
		{Module: "a", Name: "two", Error: "no"},
		{Module: "g", Name: "one", Outcomes: []gtfo.Outcome{ok, ok}},
	})
	if r.Headline != 25 || r.Clouds["google"] != 100 || r.ExamplesGapFree != 1 || r.ExamplesFailed != 1 || r.All != (Share{Converted: 2, Total: 3}) {
		t.Fatalf("%+v", r)
	}
	// A kind exists for a VPC, so it is gtfo's to carry.
	if len(r.Gtfo) != 1 || r.Gtfo[0].Weight != 3 || len(r.Gtfo[0].Kinds) == 0 || len(r.Extensions) != 0 {
		t.Fatalf("%+v %+v", r.Gtfo, r.Extensions)
	}
	if !strings.Contains(r.Markdown(), "gtfo converts 25.0%") {
		t.Fatal(r.Markdown())
	}
}

// A type with no kind is the extensions'; an azapi resource goes by its ARM
// type.
func TestMeasureBacklogs(t *testing.T) {
	c := Corpus{Modules: []Module{{Module: "a", Cloud: "azure", Downloads: 1}}}
	r := Measure(c, []Example{{Module: "a", Name: "one", Outcomes: []gtfo.Outcome{
		{Provider: "aws", Type: "aws_nonesuch", Class: gtfo.ClassGap},
		{Provider: "azapi", Type: "azapi_resource", ARM: "Microsoft.Network/virtualNetworks", Class: gtfo.ClassGap},
	}}})
	if len(r.Extensions) != 1 || len(r.Gtfo) != 1 || r.Gtfo[0].Type != "azapi_resource Microsoft.Network/virtualNetworks" {
		t.Fatalf("%+v %+v", r.Gtfo, r.Extensions)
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

// The strings are OpenTofu 1.13's for these types; a plan drops them, and
// keeps what a configuration wrote and what refers to a resource.
func TestMockedValuesAreDropped(t *testing.T) {
	for tfType, seen := range map[string]string{"aws_s3_bucket": "fJGD6H8mi9Tig", "aws_iam_role": "zBCL1RRid0rp0Gq"} {
		if !slices.Contains(mockStrings(tfType), seen) {
			t.Errorf("%s: OpenTofu's mock gave %s, which mockStrings does not", tfType, seen)
		}
	}
	state := []byte(`{"format_version":"1.2","values":{"root_module":{"child_modules":[{"resources":[
		{"address":"module.m.aws_s3_bucket.b","type":"aws_s3_bucket","values":{"id":"jAxR3MVOsZ0B1","bucket":"logs-eu","acceleration_status":"fJGD6H8mi9Tig","grant":[{"type":"Group","id":"NrZ1Bo"}]}},
		{"address":"aws_iam_role.r","type":"aws_iam_role","values":{"id":"r1"}},
		{"address":"module.m.aws_s3_bucket_versioning.v","type":"aws_s3_bucket_versioning","values":{"bucket":"jAxR3MVOsZ0B1","versioning_configuration":[{"status":"Enabled"}]}}]}]}}}`)
	got, err := written(state)
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, gone := range []string{"fJGD6H8mi9Tig", "NrZ1Bo"} {
		if strings.Contains(s, gone) {
			t.Errorf("%s stayed: %s", gone, s)
		}
	}
	for _, kept := range []string{`"bucket":"logs-eu"`, `"bucket":"jAxR3MVOsZ0B1"`, `"status":"Enabled"`, `"type":"Group"`, `"name":"planned-1"`} {
		if !strings.Contains(s, kept) {
			t.Errorf("%s is gone: %s", kept, s)
		}
	}
}
