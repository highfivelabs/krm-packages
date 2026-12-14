// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
	bundle "github.com/highfivelabs/krm-packages/contracts/importbundle/v1"
)

func runBundle(args []string, stdout io.Writer) error {
	flags := flag.NewFlagSet("bundle", flag.ContinueOnError)
	estate := flags.String("estate", "", estateHelp)
	base := flags.String("base-dir", "", "base of the paths recorded in the map and ledger")
	out := flags.String("out", "", "new bundle directory")
	kcc := flags.String("kcc", "", "Config Connector checkout used to read states")
	repository := flags.String("repository", "", "HTTPS repository URL to record as provenance")
	diagram := flags.Bool("diagram", false, "include the Excalidraw and SVG maps")
	opt := gtfo.UnitChartOptions{Portable: true, States: map[string]string{}, SourceMap: map[string]string{}}
	flags.StringVar(&opt.StateDir, "states", "", "directory holding states at <unit path>/terraform.tfstate")
	flags.StringVar(&opt.Version, "version", "0.1.0", "default chart and StackTemplate version")
	var sources, getenv, states, crds multiFlag
	flags.Var(&sources, "source-map", "URL=DIR for an offline module checkout (repeatable)")
	flags.Var(&getenv, "getenv", "NAME=VALUE for get_env (repeatable)")
	flags.Var(&states, "state", "UNIT=FILE for one unit's state (repeatable)")
	flags.Var(&crds, "crds", "Config Connector extensions CRDs (repeatable)")
	if helpRequested(args) {
		flags.SetOutput(stdout)
		flags.PrintDefaults()
		return nil
	}
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if *estate == "" || *out == "" || *out == "-" {
		return fmt.Errorf("--estate and a new --out directory are required")
	}
	if *kcc == "" && (opt.StateDir != "" || len(states) > 0) {
		return fmt.Errorf("--states and --state require --kcc")
	}
	if *repository != "" {
		u, err := url.Parse(*repository)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
			u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return fmt.Errorf("--repository requires an HTTPS repository URL without user info, query or fragment")
		}
	}
	tg := gtfo.TerragruntOptions{Env: map[string]string{}, SourceMap: opt.SourceMap}
	if err := pairs(getenv, tg.Env, "--getenv"); err != nil {
		return err
	}
	if err := pairs(sources, opt.SourceMap, "--source-map"); err != nil {
		return err
	}
	if err := pairs(states, opt.States, "--state"); err != nil {
		return err
	}

	dest, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(dest); err == nil {
		return fmt.Errorf("--out %s already exists", *out)
	} else if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, ".gtfo-bundle-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	opt.Out = stage
	opt.ChartDir = filepath.Join(stage, "charts")
	mapPath := filepath.Join(stage, "map.yaml")
	structure := []string{"--estate", *estate, "--out", mapPath}
	if *base != "" {
		structure = append(structure, "--base-dir", *base)
	}
	structure = appendRepeated(structure, "--source-map", sources)
	structure = appendRepeated(structure, "--getenv", getenv)
	var m *gtfo.StructureMap
	if err := structureTo(structure, io.Discard, func(result *gtfo.StructureMap) error {
		m = result
		return nil
	}); err != nil {
		return err
	}
	unitBase, err := mapBase(m, mapPath)
	if err != nil {
		return err
	}
	m.Base = ""
	if m.Stacks == nil {
		m.Stacks = []*gtfo.MapStack{}
	}
	encoded, err := m.Encode()
	if err != nil {
		return err
	}
	if err := os.WriteFile(mapPath, encoded, 0o644); err != nil {
		return err
	}
	manifest := &bundle.Manifest{
		FormatVersion: bundle.FormatVersion,
		GtfoVersion:   gtfo.BuildVersion(),
		Provenance:    &bundle.Provenance{SourceKind: "terraform-family", Repository: *repository},
		Status:        bundle.BundleStatus_BUNDLE_STATUS_DRAFT,
	}
	if revision, err := exec.Command("git", "-C", unitBase, "rev-parse", "--verify", "HEAD").Output(); err == nil {
		manifest.Provenance.Revision = strings.TrimSpace(string(revision))
	}
	setDecisionProvenance(manifest.Provenance, m)
	if err := writeBundleArtifacts(m, unitBase, tg, opt, *kcc, crds, *diagram, manifest); err != nil {
		return err
	}
	if err := sealBundle(stage, manifest); err != nil {
		return err
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %s, %d artifacts\n", *out, manifest.Status, len(manifest.Artifacts))
	if manifest.Status == bundle.BundleStatus_BUNDLE_STATUS_DRAFT {
		return errBlocked
	}
	return nil
}

func setDecisionProvenance(p *bundle.Provenance, m *gtfo.StructureMap) {
	format, version, digests := m.DecisionProvenance()
	if format == 0 {
		return
	}
	p.Decisions = &bundle.Decisions{FormatVersion: uint32(format), GtfoVersion: version, Digest: "sha256:" + m.DecisionDigest}
	for scope, digest := range digests {
		p.Evidence = append(p.Evidence, &bundle.Evidence{Scope: scope, Digest: "sha256:" + strings.TrimPrefix(digest, "sha256:")})
	}
	slices.SortFunc(p.Evidence, func(a, b *bundle.Evidence) int { return strings.Compare(a.Scope, b.Scope) })
}

func writeBundleArtifacts(m *gtfo.StructureMap, base string, tg gtfo.TerragruntOptions, opt gtfo.UnitChartOptions, kcc string, crds []string, diagram bool, manifest *bundle.Manifest) error {
	var paths []string
	for _, stack := range m.Stacks {
		for _, component := range stack.Components {
			paths = append(paths, component.Units...)
		}
	}
	units, err := gtfo.ReadUnits(base, paths, tg)
	if err != nil {
		return err
	}
	var k *gtfo.KCC
	if kcc != "" {
		k, err = loadKCC(kcc, crds)
		if err != nil {
			return err
		}
	}
	unitStates, err := gtfo.ReadUnitStates(m, opt.StateDir, opt.States)
	if err != nil {
		return err
	}
	charts, err := gtfo.ComposeUnits(m, units, k, opt)
	if err != nil {
		return err
	}
	specs := map[string]*gtfo.ChartSpec{}
	ready := len(unitStates) > 0 && len(charts.Charts) > 0 && len(charts.Blocked) == 0
	for _, chart := range charts.Charts {
		name := chart.Spec.Chart.Name
		if specs[name] != nil {
			return fmt.Errorf("more than one chart was generated with the name %q", name)
		}
		specs[name] = chart.Spec
		ready = ready && chart.Verify.OK()
		specDir := filepath.Join(opt.Out, "chart-specs")
		if err := os.MkdirAll(specDir, 0o755); err != nil {
			return err
		}
		data, err := json.MarshalIndent(chart.Spec, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(specDir, name+".json"), append(data, '\n'), 0o644); err != nil {
			return err
		}
	}
	// Re-derive the ledger from the same states and the charts just written.
	ledger, err := gtfo.BuildEstateLedger(m, k, gtfo.EstateLedgerOptions{StateDir: opt.StateDir, States: opt.States, Charts: specs})
	if err != nil {
		return err
	}
	if err := gtfo.WriteLedger(opt.Out, ledger); err != nil {
		return err
	}
	wiring := gtfo.Wire(m, units, charts, gtfo.WiringOptions{Version: opt.Version})
	if err := wiring.Write(opt.Out); err != nil {
		return err
	}
	if err := writeBundleReport(opt.Out, charts, wiring); err != nil {
		return err
	}
	if diagram {
		if err := writeBundleDiagram(opt.Out, m, gtfo.DiagramOptions{
			Ledger: ledger, States: unitStates, Modules: gtfo.ModuleResources(units, tg.SourceMap),
		}); err != nil {
			return err
		}
	}
	verdict := ledger.Check(nil)
	if ready && len(wiring.Blocked) == 0 && len(wiring.Import) > 0 &&
		verdict.Accounting.Status == gtfo.Pass && verdict.Mapping.Status == gtfo.Pass &&
		!slices.ContainsFunc(m.Findings, func(f gtfo.StructureFinding) bool { return !f.Accepted }) {
		manifest.Status = bundle.BundleStatus_BUNDLE_STATUS_READY_FOR_PLANNING
	}
	return nil
}

func writeBundleReport(dir string, charts *gtfo.UnitCharts, wiring *gtfo.Wiring) error {
	var report strings.Builder
	report.WriteString(gtfo.FleetReport(&charts.FleetResult))
	for _, details := range []struct {
		heading string
		lines   []string
	}{{"Chart notes", charts.Notes}, {"Blocked stacks", wiring.Blocked}} {
		if len(details.lines) != 0 {
			fmt.Fprintf(&report, "\n## %s\n\n- %s\n", details.heading, strings.Join(details.lines, "\n- "))
		}
	}
	return os.WriteFile(filepath.Join(dir, "report.md"), []byte(report.String()), 0o644)
}

func writeBundleDiagram(dir string, m *gtfo.StructureMap, opt gtfo.DiagramOptions) error {
	d, err := gtfo.BuildDiagram(m, opt)
	if err != nil {
		return err
	}
	scene, err := d.Excalidraw()
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "map.excalidraw"), scene, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "map.svg"), d.SVG(), 0o644)
}

func sealBundle(dir string, m *bundle.Manifest) error {
	if err := fs.WalkDir(os.DirFS(dir), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		m.Artifacts = append(m.Artifacts, &bundle.Artifact{Path: name, Kinds: bundleKinds(name)})
		return nil
	}); err != nil {
		return err
	}
	return bundle.Seal(dir, m)
}

func bundleKinds(name string) []bundle.ArtifactKind {
	switch {
	case name == "map.yaml":
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_MAP}
	case name == "ledger.json":
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_LEDGER}
	case name == "wiring.json":
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_WIRING}
	case name == "map.excalidraw" || name == "map.svg":
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_DIAGRAM}
	case name == "report.md" || strings.HasSuffix(name, "/verify.md"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_REPORT}
	case strings.HasPrefix(name, "proofs/"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_PROOF}
	case strings.HasPrefix(name, "bundt/wiring/"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_WIRING_PLAN}
	case strings.HasPrefix(name, "bundt/"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_STACK_TEMPLATE, bundle.ArtifactKind_ARTIFACT_KIND_STACK_INSTANCE}
	case strings.HasPrefix(name, "chart-specs/"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_CHART_SPEC}
	case strings.HasSuffix(name, "/package.yaml"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_PACKAGE}
	case strings.HasPrefix(name, "charts/"):
		return []bundle.ArtifactKind{bundle.ArtifactKind_ARTIFACT_KIND_HELM_CHART}
	default:
		return nil
	}
}
