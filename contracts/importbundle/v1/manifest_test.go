// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package importbundlev1

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConformance(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		edit       func(*Manifest)
		files      func(string) error
	}{
		{name: "portable", files: func(dir string) error { return os.Mkdir(filepath.Join(dir, "empty"), 0o700) }},
		{name: "unknown version", want: "apiVersion", edit: func(m *Manifest) { m.ApiVersion = "gtfo.highfivelabs.dev/v2" }},
		{name: "unknown manifest kind", want: "unsupported kind", edit: func(m *Manifest) { m.Kind = "Stack" }},
		{name: "missing provenance", want: "provenance", edit: func(m *Manifest) { m.Provenance = nil }},
		{name: "malformed decision digest", want: "decision", edit: func(m *Manifest) { m.Provenance.Decisions.Digest = "x" }},
		{name: "unknown artifact kind", want: "kind", edit: func(m *Manifest) { m.Artifacts[0].Kinds[0] = ArtifactKind(100) }},
		{name: "missing ledger role", want: "LEDGER", edit: func(m *Manifest) { m.Artifacts[0].Kinds[0] = ArtifactKind_ARTIFACT_KIND_REPORT }},
		{name: "duplicate", want: "duplicate", edit: func(m *Manifest) { m.Artifacts = append(m.Artifacts, m.Artifacts[0]) }},
		{name: "parent traversal", want: "path", edit: func(m *Manifest) { m.Artifacts[0].Path = "../ledger.json" }},
		{name: "absolute path", want: "path", edit: func(m *Manifest) { m.Artifacts[0].Path = "/ledger.json" }},
		{name: "backslash", want: "path", edit: func(m *Manifest) { m.Artifacts[0].Path = "sub\\ledger.json" }},
		{name: "missing file", want: "missing", files: func(dir string) error { return os.Remove(filepath.Join(dir, "map.yaml")) }},
		{name: "unlisted file", want: "unlisted", files: func(dir string) error { return os.WriteFile(filepath.Join(dir, "extra"), nil, 0o600) }},
		{name: "modified bytes", want: "digest", files: func(dir string) error { return os.WriteFile(filepath.Join(dir, "map.yaml"), []byte("edited"), 0o600) }},
		{name: "symlink", want: "regular file", files: func(dir string) error {
			if err := os.Remove(filepath.Join(dir, "map.yaml")); err != nil {
				return err
			}
			return os.Symlink("ledger.json", filepath.Join(dir, "map.yaml"))
		}},
		{name: "planning without stacks", want: "STACK_TEMPLATE", edit: func(m *Manifest) { m.Status = BundleStatus_BUNDLE_STATUS_READY_FOR_PLANNING }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, file := range []string{"ledger.json", "map.yaml", "wiring.json"} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			m := &Manifest{
				ApiVersion: APIVersion, Kind: Kind, Status: BundleStatus_BUNDLE_STATUS_DRAFT,
				Provenance: &Provenance{SourceKind: "terraform", Decisions: &Decisions{ApiVersion: APIVersion, Digest: "sha256:" + strings.Repeat("ab", 32)}},
				Artifacts: []*Artifact{
					{Path: "ledger.json", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_LEDGER}},
					{Path: "map.yaml", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_MAP}},
					{Path: "wiring.json", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_WIRING}},
				},
			}
			if tc.edit != nil {
				tc.edit(m)
			}
			err := Seal(dir, m)
			if err == nil && tc.files != nil {
				if err := tc.files(dir); err != nil {
					t.Fatal(err)
				}
			}
			if err == nil {
				_, err = Validate(dir)
			}
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRejectUnknownManifestField(t *testing.T) {
	_, err := parseManifest([]byte(`{"apiVersion":"gtfo.highfivelabs.dev/v1","kind":"ImportBundle","unknown":true}`))
	if err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("accepted an unknown manifest field: %v", err)
	}
}

func TestRejectLaterManifestByItsVersion(t *testing.T) {
	_, err := parseManifest([]byte(`{"apiVersion":"gtfo.highfivelabs.dev/v2","kind":"ImportBundle","newField":1}`))
	if err == nil || !strings.Contains(err.Error(), `unsupported apiVersion "gtfo.highfivelabs.dev/v2"`) {
		t.Fatalf("want the version refused first, got %v", err)
	}
}

func TestRejectInvalidChartSpec(t *testing.T) {
	dir := t.TempDir()
	m := &Manifest{
		ApiVersion: APIVersion, Kind: Kind, Status: BundleStatus_BUNDLE_STATUS_DRAFT,
		Provenance: &Provenance{SourceKind: "terraform"},
		Artifacts: []*Artifact{
			{Path: "ledger.json", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_LEDGER}},
			{Path: "map.yaml", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_MAP}},
			{Path: "wiring.json", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_WIRING}},
			{Path: "chart-spec.json", Kinds: []ArtifactKind{ArtifactKind_ARTIFACT_KIND_CHART_SPEC}},
		},
	}
	for _, a := range m.Artifacts {
		if err := os.WriteFile(filepath.Join(dir, a.Path), []byte(`{"unknownField":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := Seal(dir, m); err == nil || !strings.Contains(err.Error(), "invalid ChartSpec") {
		t.Fatalf("expected ChartSpec schema validation, got %v", err)
	}
}
