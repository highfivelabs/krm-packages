// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package importbundlev1

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	chartspec "github.com/highfivelabs/krm-packages/contracts/chartspec/v1alpha1"
	"google.golang.org/protobuf/encoding/protojson"
)

const (
	ManifestName = "manifest.json"
	APIVersion   = "gtfo.highfivelabs.dev/v1"
	Kind         = "ImportBundle"
)

var (
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	pathPattern   = regexp.MustCompile(`^[A-Za-z0-9._/-]+$`)
)

// Validate checks the v1 manifest, exact file inventory and content digests.
func Validate(dir string) (*Manifest, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(ManifestName)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", ManifestName)
	}
	data, err := fs.ReadFile(root.FS(), ManifestName)
	if err != nil {
		return nil, err
	}
	m, err := parseManifest(data)
	if err != nil {
		return nil, err
	}
	if err := checkFiles(root.FS(), m, false); err != nil {
		return nil, err
	}
	return m, nil
}

func parseManifest(data []byte) (*Manifest, error) {
	// Read the version before the other fields: a later version may have
	// fields this reader does not know. protojson reports bad JSON.
	var head struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
	}
	if json.Unmarshal(data, &head) == nil {
		if err := checkVersion(head.APIVersion, head.Kind); err != nil {
			return nil, err
		}
	}
	m := &Manifest{}
	if err := protojson.Unmarshal(data, m); err != nil {
		return nil, fmt.Errorf("decode %s: %w", ManifestName, err)
	}
	return m, nil
}

func checkVersion(apiVersion, kind string) error {
	if apiVersion != APIVersion {
		return fmt.Errorf("unsupported apiVersion %q: this reader knows %s", apiVersion, APIVersion)
	}
	if kind != Kind {
		return fmt.Errorf("unsupported kind %q: expected %s", kind, Kind)
	}
	return nil
}

// Seal sorts the file inventory and records its digests before writing a
// new manifest. The caller supplies the roles for each file it emitted.
func Seal(dir string, m *Manifest) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := checkFiles(root.FS(), m, true); err != nil {
		return err
	}
	slices.SortFunc(m.Artifacts, func(a, b *Artifact) int {
		return strings.Compare(a.Path, b.Path)
	})
	data, err := protojson.Marshal(m)
	if err != nil {
		return err
	}
	// ProtoJSON permits variable insignificant whitespace.
	var formatted bytes.Buffer
	if err := json.Indent(&formatted, data, "", "  "); err != nil {
		return err
	}
	formatted.WriteByte('\n')
	file, err := root.OpenFile(ManifestName, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = formatted.WriteTo(file)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = root.Remove(ManifestName)
	}
	return err
}

func checkFiles(tree fs.FS, m *Manifest, sealing bool) error {
	want, err := inventory(m, sealing)
	if err != nil {
		return err
	}
	err = fs.WalkDir(tree, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s must be a regular file", name)
		}
		if name == ManifestName && !sealing {
			return nil
		}
		artifact := want[name]
		if artifact == nil {
			return fmt.Errorf("unlisted file %q", name)
		}
		digest, err := artifactDigest(tree, name, slices.Contains(artifact.Kinds, ArtifactKind_ARTIFACT_KIND_CHART_SPEC))
		if err != nil {
			return err
		}
		if sealing {
			artifact.Digest = digest
		} else if artifact.Digest != digest {
			return fmt.Errorf("%s: digest is %s, expected %s", name, digest, artifact.Digest)
		}
		delete(want, name)
		return nil
	})
	if err != nil {
		return err
	}
	for _, artifact := range m.Artifacts {
		if want[artifact.Path] != nil {
			return fmt.Errorf("missing file %q", artifact.Path)
		}
	}
	return nil
}

func artifactDigest(tree fs.FS, name string, chartSpec bool) (string, error) {
	if chartSpec {
		data, err := fs.ReadFile(tree, name)
		if err != nil {
			return "", err
		}
		spec := &chartspec.ChartSpec{}
		if err := protojson.Unmarshal(data, spec); err != nil {
			return "", fmt.Errorf("%s: invalid ChartSpec: %w", name, err)
		}
		if spec.ApiVersion != "composer.bundt.hfl.dev/v1alpha1" || spec.Kind != "ChartSpec" ||
			spec.GetMetadata().GetName() == "" || spec.GetChart().GetName() == "" || spec.GetChart().GetVersion() == "" {
			return "", fmt.Errorf("%s: invalid ChartSpec identity or version", name)
		}
		return fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
	}
	f, err := tree.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", h.Sum(nil)), nil
}

func inventory(m *Manifest, sealing bool) (map[string]*Artifact, error) {
	if err := checkVersion(m.GetApiVersion(), m.GetKind()); err != nil {
		return nil, err
	}
	p := m.GetProvenance()
	if strings.TrimSpace(p.GetSourceKind()) == "" {
		return nil, fmt.Errorf("source provenance is required")
	}
	if d := p.Decisions; d != nil && (d.ApiVersion != APIVersion || !digestPattern.MatchString(d.Digest)) {
		return nil, fmt.Errorf("invalid decision provenance")
	}
	for _, e := range p.Evidence {
		if !fs.ValidPath(e.GetScope()) || strings.Contains(e.GetScope(), "\\") || !digestPattern.MatchString(e.GetDigest()) {
			return nil, fmt.Errorf("invalid evidence provenance for %q", e.GetScope())
		}
	}
	if m.Status != BundleStatus_BUNDLE_STATUS_DRAFT && m.Status != BundleStatus_BUNDLE_STATUS_READY_FOR_PLANNING {
		return nil, fmt.Errorf("invalid bundle status %v", m.Status)
	}
	want := map[string]*Artifact{}
	names := map[string]bool{ManifestName: true}
	counts := map[ArtifactKind]int{}
	for _, a := range m.Artifacts {
		name := a.GetPath()
		if !portablePath(name) || strings.EqualFold(name, ManifestName) {
			return nil, fmt.Errorf("invalid artifact path %q", name)
		}
		folded := strings.ToLower(name)
		if names[folded] {
			return nil, fmt.Errorf("duplicate artifact path %q", name)
		}
		names[folded] = true
		if !sealing && !digestPattern.MatchString(a.Digest) {
			return nil, fmt.Errorf("%s: invalid digest", name)
		}
		if len(a.Kinds) == 0 {
			return nil, fmt.Errorf("%s: missing artifact kind", name)
		}
		seen := map[ArtifactKind]bool{}
		for _, k := range a.Kinds {
			if k == ArtifactKind_ARTIFACT_KIND_UNSPECIFIED || ArtifactKind_name[int32(k)] == "" || seen[k] {
				return nil, fmt.Errorf("%s: invalid or repeated artifact kind %v", name, k)
			}
			seen[k] = true
			counts[k]++
		}
		if len(seen) > 1 && !(len(seen) == 2 && seen[ArtifactKind_ARTIFACT_KIND_STACK_TEMPLATE] && seen[ArtifactKind_ARTIFACT_KIND_STACK_INSTANCE]) {
			return nil, fmt.Errorf("%s: incompatible artifact kinds", name)
		}
		want[name] = a
	}
	for _, kind := range []ArtifactKind{ArtifactKind_ARTIFACT_KIND_MAP, ArtifactKind_ARTIFACT_KIND_LEDGER, ArtifactKind_ARTIFACT_KIND_WIRING} {
		if counts[kind] != 1 {
			return nil, fmt.Errorf("bundle needs exactly one %s artifact", kind)
		}
	}
	if m.Status == BundleStatus_BUNDLE_STATUS_READY_FOR_PLANNING {
		for _, kind := range []ArtifactKind{
			ArtifactKind_ARTIFACT_KIND_STACK_TEMPLATE, ArtifactKind_ARTIFACT_KIND_STACK_INSTANCE,
			ArtifactKind_ARTIFACT_KIND_HELM_CHART, ArtifactKind_ARTIFACT_KIND_CHART_SPEC,
			ArtifactKind_ARTIFACT_KIND_PACKAGE, ArtifactKind_ARTIFACT_KIND_PROOF,
		} {
			if counts[kind] == 0 {
				return nil, fmt.Errorf("bundle ready for planning needs a %s artifact", kind)
			}
		}
	}
	return want, nil
}

func portablePath(name string) bool {
	return name != "." && fs.ValidPath(name) && path.Clean(name) == name && pathPattern.MatchString(name)
}
