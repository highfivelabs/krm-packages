// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
	bundle "github.com/highfivelabs/krm-packages/contracts/importbundle/v1"
)

func TestBundleFromDecisionsAndState(t *testing.T) {
	tr := devTree(t)
	tr.write(".gtfo.yaml", decisionHeader)
	tr.write("bundle-source/.gtfo.yaml", "stack: {template: shop, instance: dev-shop, environment: dev, team: platform}\n")
	tr.write("bundle-source/main.tf", `resource "google_storage_bucket" "b" {
  name = "demo-logs"
  project = "demo-p"
  location = "US"
}
`)
	tr.write("states/state.json", `{"version":4,"terraform_version":"1.9.0","resources":[{"mode":"managed","type":"google_storage_bucket","name":"b","provider":"provider[\"registry.terraform.io/hashicorp/google\"]","instances":[{"attributes":{"name":"demo-logs","project":"demo-p","location":"US"}}]}]}`)
	const kcc = "../../internal/gtfo/testdata/kcc"
	run := func(out string, withState bool) *bundle.Manifest {
		t.Helper()
		args := []string{"--estate", filepath.Join(tr.dir, "bundle-source"), "--base-dir", tr.dir, "--out", out, "--kcc", kcc}
		if withState {
			args = append(args, "--diagram", "--state", "bundle-source="+filepath.Join(tr.dir, "states/state.json"))
		}
		if err := runBundle(args, io.Discard); (withState && err != nil) || (!withState && !errors.Is(err, errBlocked)) {
			t.Fatal(err)
		}
		m, err := bundle.Validate(out)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	draft := run(filepath.Join(t.TempDir(), "draft"), false)
	if draft.Status != bundle.BundleStatus_BUNDLE_STATUS_DRAFT || draft.Provenance.GetDecisions().GetApiVersion() != bundle.APIVersion {
		t.Fatalf("unexpected draft bundle: %v", draft)
	}
	build, err := gtfo.RunningVersion()
	if err != nil {
		t.Fatal(err)
	}
	first, second := filepath.Join(t.TempDir(), "bundle"), filepath.Join(t.TempDir(), "bundle")
	proved := run(first, true)
	run(second, true)
	if err := runBundle([]string{"--estate", tr.dir, "--out", first}, io.Discard); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("existing output should be preserved: %v", err)
	}
	read := func(dir string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, bundle.ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	statement, err := os.ReadFile(first + provenanceSuffix)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"gtfo": "` + build + `"`, fmt.Sprintf("%x", sha256.Sum256(read(first)))} {
		if !bytes.Contains(statement, []byte(want)) {
			t.Fatalf("provenance lacks %q:\n%s", want, statement)
		}
	}
	kinds := map[bundle.ArtifactKind]bool{}
	for _, f := range proved.Artifacts {
		for _, kind := range f.Kinds {
			kinds[kind] = true
		}
	}
	for _, kind := range []bundle.ArtifactKind{
		bundle.ArtifactKind_ARTIFACT_KIND_MAP, bundle.ArtifactKind_ARTIFACT_KIND_LEDGER, bundle.ArtifactKind_ARTIFACT_KIND_WIRING, bundle.ArtifactKind_ARTIFACT_KIND_DIAGRAM,
		bundle.ArtifactKind_ARTIFACT_KIND_CHART_SPEC, bundle.ArtifactKind_ARTIFACT_KIND_HELM_CHART, bundle.ArtifactKind_ARTIFACT_KIND_PACKAGE,
		bundle.ArtifactKind_ARTIFACT_KIND_STACK_TEMPLATE, bundle.ArtifactKind_ARTIFACT_KIND_STACK_INSTANCE, bundle.ArtifactKind_ARTIFACT_KIND_PROOF,
	} {
		if !kinds[kind] {
			t.Errorf("bundle lacks %s", kind)
		}
	}
	if proved.Status != bundle.BundleStatus_BUNDLE_STATUS_READY_FOR_PLANNING || !bytes.Equal(read(first), read(second)) {
		t.Fatalf("expected deterministic bundle ready for planning: %v", proved)
	}
}

func TestSurveyBundles(t *testing.T) {
	const dir = "testdata/bundles"
	estates := map[string]int{
		"terragrunt-infrastructure-live-example":        6,
		"terragrunt-infrastructure-live-stacks-example": 0,
		"terragrunt-reference-architecture":             16,
		"terragrunt-gcp-projects":                       2,
		"terragrunt-gcp-org-automation":                 87,
		"terraform-terragrunt-azure-example":            3,
	}
	for estate, wantUnits := range estates {
		t.Run(estate, func(t *testing.T) {
			root := filepath.Join(dir, estate)
			m, err := bundle.Validate(root)
			if err != nil {
				t.Fatal(err)
			}
			p := m.GetProvenance()
			if m.Status != bundle.BundleStatus_BUNDLE_STATUS_DRAFT || p.GetDecisions().GetApiVersion() != bundle.APIVersion ||
				!strings.HasSuffix(p.GetRepository(), "/"+estate) || len(p.GetRevision()) != 40 {
				t.Fatalf("expected draft with pinned survey and decision provenance: %v", m)
			}
			s, err := gtfo.ReadMap(filepath.Join(root, "map.yaml"))
			if err != nil {
				t.Fatal(err)
			}
			var units int
			for _, stack := range s.Stacks {
				for _, component := range stack.Components {
					units += len(component.Units)
				}
			}
			if units != wantUnits || s.Base != "" || p.Decisions.Digest != "sha256:"+s.DecisionDigest {
				t.Fatalf("map has %d units, base %q and decision digest %s", units, s.Base, s.DecisionDigest)
			}
			if wantUnits == 0 && !slices.ContainsFunc(s.Findings, func(f gtfo.StructureFinding) bool { return f.Type == "generated-units" }) {
				t.Fatal("bundle should report the authored stack's missing generated units")
			}
		})
	}
}

func TestBundleRecordsOnlyTheDeclaredEvidenceDigest(t *testing.T) {
	tr := devTree(t)
	digest := "sha256:" + strings.Repeat("ab", 32)
	tr.write(".gtfo.yaml", decisionHeader)
	tr.write("live/dev/vpc/.gtfo.yaml", "evidence: {manifest: private-evidence.json, digest: "+digest+"}\n")
	out := filepath.Join(t.TempDir(), "bundle")
	if err := runBundle([]string{"--estate", tr.dir, "--out", out}, io.Discard); !errors.Is(err, errBlocked) {
		t.Fatalf("expected draft with unverified evidence: %v", err)
	}
	m, err := bundle.Validate(out)
	if err != nil {
		t.Fatal(err)
	}
	evidence := m.Provenance.Evidence
	if len(evidence) != 1 || evidence[0].Scope != "live/dev/vpc" || evidence[0].Digest != digest {
		t.Fatalf("unexpected evidence provenance: %v", evidence)
	}
}
