// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRemoteStateWiring(t *testing.T) {
	base := writeEstate(t, map[string]string{
		"vpc/terragrunt.hcl": `remote_state {
  backend = "s3"
  config = { bucket = "test-state", key = "vpc.tfstate", region = "us-east-1" }
}`,
		"dns/main.tf.json": `{"terraform":{"backend":{"gcs":{"bucket":"test-state","prefix":"dns"}}}}`,
		"app/main.tf": `data "terraform_remote_state" "vpc" {
  backend = "s3"
  config = { bucket = "test-state", key = "vpc.tfstate" }
}
data "terraform_remote_state" "dns" {
  backend = "gcs"
  config = { bucket = "test-state", prefix = "dns/" }
}
data "terraform_remote_state" "outside" {
  backend = "s3"
  config = { bucket = "test-state", key = "outside.tfstate" }
}
module "service" {
  source = "example/service/google"
  network = data.terraform_remote_state.vpc.outputs.name
  zone = data.terraform_remote_state.dns.outputs.zone
  external = data.terraform_remote_state.outside.outputs.id
}
`,
	})
	opt := ImportOptions{Base: base, Dir: base}
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	_, app := m.Component("app")
	if app == nil || len(app.Wires) != 2 || len(app.External) != 1 {
		t.Fatalf("app: %+v, findings: %+v", app, m.Findings)
	}
	if w := app.Wires[0]; w.Input != "module.service.network" || w.Component != "vpc" || w.Output != "name" || w.Mechanism != "terraform_remote_state" {
		t.Errorf("vpc wire: %+v", w)
	}
	if w := app.Wires[1]; w.Component != "dns" || w.Output != "zone" || w.Mechanism != "terraform_remote_state" {
		t.Errorf("dns wire: %+v", w)
	}
	if e := app.External[0]; e.Input != "module.service.external" || e.Status != "pinned-external" || e.Mechanism != "terraform_remote_state" {
		t.Errorf("outside edge: %+v", e)
	}
	if len(m.Findings) != 1 || !m.Findings[0].Accepted || !strings.Contains(m.Findings[0].Reason, "outside") {
		t.Fatalf("findings: %+v", m.Findings)
	}
	const guide = "https://github.com/highfivelabs/krm-packages/blob/main/gtfo/docs/what-changes-when-you-move-from-terraform.md#data-sources"
	got, err := json.Marshal(m.Findings[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), `"guide":"`+guide+`"`) {
		t.Errorf("remote state finding has no guide link: %s", got)
	}
	encoded, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "guide:") {
		t.Errorf("the saved map contains a display-only guide link: %s", encoded)
	}
	if m.Findings[0].Guide != guide {
		t.Errorf("encoding the map changed the displayed finding: %+v", m.Findings[0])
	}
}

func TestRemoteStateAmbiguousOrUnknownBackendStaysPinned(t *testing.T) {
	const backend = `terraform {
  backend "gcs" {
    bucket = "test-state"
    prefix = "shared"
  }
}`
	base := writeEstate(t, map[string]string{
		"a/main.tofu": backend,
		"b/main.tf":   backend,
		"c/main.tf": `data "terraform_remote_state" "ambiguous" {
  backend = "gcs"
  config = { bucket = "test-state", prefix = "shared" }
}
data "terraform_remote_state" "unknown" {
  backend = "gcs"
  config = { bucket = "test-state", prefix = var.prefix }
}
data "terraform_remote_state" "different_workspace" {
  backend = "gcs"
  workspace = "another"
  config = { bucket = "test-state", prefix = "shared" }
}
`,
	})
	opt := ImportOptions{Base: base, Dir: base}
	units, err := ReadImport(opt, TerragruntOptions{})
	if err != nil {
		t.Fatal(err)
	}
	m, err := Import(units, opt)
	if err != nil {
		t.Fatal(err)
	}
	_, c := m.Component("c")
	if c == nil || len(c.Wires) != 0 || len(c.External) != 3 || len(m.Findings) != 3 {
		t.Fatalf("consumer: %+v, findings: %+v", c, m.Findings)
	}
	for _, f := range m.Findings {
		if !f.Accepted {
			t.Errorf("unexpected blocking finding: %+v", f)
		}
	}
}
