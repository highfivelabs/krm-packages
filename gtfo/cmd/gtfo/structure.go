// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// cmdStructure imports a directory into import/map.yaml.
func cmdStructure(args []string) error {
	if len(args) > 0 && args[0] == "diagram" {
		return cmdDiagram(args[1:], os.Stdout)
	}
	return runStructure(args, os.Stdout)
}

func runStructure(args []string, stdout io.Writer) error {
	return structureTo(args, stdout, nil)
}

// A replay uses the requested destination to compute relative paths but
// hands the fresh map to check without reading or writing the destination.
type structureReplay struct {
	result     *gtfo.StructureMap
	repository string
}

func structureTo(args []string, stdout io.Writer, replay *structureReplay) (err error) {
	fs := flag.NewFlagSet("structure", flag.ContinueOnError)
	var output commandOutput
	output.register(fs, "Import roots into a structure map, or grow an existing map.", "gtfo structure --estate live/dev --out import/map.yaml")
	defer output.failure(stdout, fs, &err)
	var estate, mapPath, out, base string
	var getenv, sourceMap multiFlag
	fs.StringVar(&estate, "estate", "", estateHelp)
	fs.StringVar(&mapPath, "map", "", "the map to grow (default: --out, when it is there)")
	fs.StringVar(&out, "out", "", "where to write the map (default: --map, else import/map.yaml)")
	fs.StringVar(&base, "base-dir", "", "directory to which unit paths are relative in a new map (default: --estate; for a lone unit, its git root or its parent outside git)")
	fs.Var(&getenv, "getenv", "NAME=VALUE for get_env (repeatable)")
	fs.Var(&sourceMap, "source-map", "URL=DIR: read a remote module from a checkout (repeatable)")
	if helpRequested(args) {
		fs.Usage()
		return nil
	}
	if err := output.parse(fs, args); err != nil {
		return err
	}
	if estate == "" {
		return fmt.Errorf("--estate is required")
	}
	if out == "" {
		out = orElse(mapPath, "import/map.yaml")
	}
	if out == "-" || mapPath == "-" {
		return fmt.Errorf("--out and --map require a file path: use --output to read the result on standard output")
	}
	estate, err = filepath.Abs(estate)
	if err != nil {
		return err
	}
	repo := gitRoot(estate)
	decisionRoot := gtfo.DecisionRoot(repo, orElse(base, estate))
	decisionMode := false
	if _, err := os.Lstat(filepath.Join(decisionRoot, ".gtfo")); !os.IsNotExist(err) {
		decisionMode = true
	}
	autoMap := mapPath == "" && replay == nil && !decisionMode
	if autoMap {
		if _, err := os.Stat(out); err == nil {
			mapPath = out
		}
	}
	var prev *gtfo.StructureMap
	comments := false
	if mapPath != "" {
		if prev, err = gtfo.ReadMap(mapPath); err != nil {
			return err
		}
		if autoMap && prev.DecisionDigest != "" {
			prev, mapPath = nil, ""
		} else if comments, err = hasComments(mapPath); err != nil {
			return err
		}
	}
	tg := gtfo.TerragruntOptions{Env: map[string]string{}, SourceMap: map[string]string{}}
	if err := pairs(getenv, tg.Env, "--getenv"); err != nil {
		return err
	}
	if err := pairs(sourceMap, tg.SourceMap, "--source-map"); err != nil {
		return err
	}
	switch {
	case prev != nil && prev.Base != "":
		if base != "" {
			return fmt.Errorf("--base-dir is for a new map: %s records its own", mapPath)
		}
		if base, err = mapBase(prev, mapPath); err != nil {
			return err
		}
	case base != "":
	case decisionMode && decisionRoot == estate:
		base = estate
	case prev == nil && hasRootConfig(estate):
		found, err := gtfo.ReadEstate(estate, tg)
		if err != nil {
			return err
		}
		base = estate
		if len(found) == 1 && found[0].Dir == estate {
			base = orElse(repo, filepath.Dir(estate))
		}
	default:
		base = estate
	}
	if base, err = filepath.Abs(base); err != nil {
		return err
	}
	if prev != nil && prev.Base == "" && !anyUnitUnder(base, prev) {
		return fmt.Errorf("%s records no base and none of its units is under %s: pass --base-dir, the directory it was made from", mapPath, base)
	}
	decisions, err := gtfo.ReadDecisions(gtfo.DecisionRoot(repo, base))
	if err != nil {
		return err
	}
	if replay != nil {
		if err := decisions.CheckVersion(); err != nil {
			return err
		}
	}
	opt := gtfo.ImportOptions{Base: base, Dir: estate, Prev: prev, Repository: repo, SourceMap: tg.SourceMap, Decisions: decisions}
	units, err := gtfo.ReadImport(opt, tg)
	if err != nil {
		return err
	}
	m, err := gtfo.Import(units, opt)
	if err != nil {
		return err
	}
	if prev == nil {
		m.Estate = filepath.Base(base)
	}
	outDir, err := filepath.Abs(filepath.Dir(out))
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(outDir, base)
	if err != nil {
		return err
	}
	m.Base = filepath.ToSlash(rel)
	if replay != nil {
		replay.result, replay.repository = m, repo
		return nil
	}
	patch, err := m.DecisionPatch()
	if err != nil {
		return err
	}
	if comments {
		m.Findings = append(m.Findings, gtfo.StructureFinding{Source: mapPath, Type: "edit", Reason: "the map had comments, which are not kept when it is written"})
	}
	if !output.dryRun {
		b, err := m.Encode()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(out, b, 0o644); err != nil {
			return err
		}
	}
	c, p, x := m.Counts()
	left := 0
	for _, f := range m.Findings {
		if !f.Accepted {
			left++
		}
	}
	templates := map[string]bool{}
	for _, s := range m.Stacks {
		templates[s.Name] = true
	}
	delta := changes(prev, m)
	if output.structured() {
		fields := identityFields(m.Team, m.Environment, m.TeamStandIn, m.EnvironmentStandIn)
		fields["path"], fields["dry_run"] = out, output.dryRun
		fields["components"], fields["packages"], fields["stacks"], fields["pinned_external"] = c, p, len(m.Stacks), x
		fields["stack_templates"], fields["stack_instances"] = len(templates), len(m.Stacks)
		fields["changes"], fields["findings"], fields["unaccepted_findings"] = delta, m.Findings, left
		if patch != "" {
			fields["decision_patch"] = patch
		}
		fields["next_step"] = "Run gtfo units --map " + out + " with the units' states."
		if left > 0 {
			fields["next_step"] = "Resolve the findings and rerun gtfo structure."
		}
		if err := output.write(stdout, fields); err != nil {
			return err
		}
	} else {
		prefix := ""
		if output.dryRun {
			prefix = "Would write "
		}
		fmt.Fprintf(stdout, "%s%s: %d Components, %d Packages, %d StackTemplates, %d StackInstances, %d pinned-external edges, %d findings, %d accepted\n", prefix, out, c, p, len(templates), len(m.Stacks), x, left, len(m.Findings)-left)
		printIdentity(stdout, m.Team, m.Environment, m.TeamStandIn, m.EnvironmentStandIn)
		for _, line := range delta {
			fmt.Fprintln(stdout, "  "+line)
		}
		for _, f := range m.Findings {
			mark := ""
			if f.Accepted {
				mark = "(accepted) "
			}
			fmt.Fprintf(stdout, "  %s%s: %s: %s\n", mark, f.Source, f.Type, f.Reason)
			if f.Guide != "" {
				fmt.Fprintf(stdout, "    Guide: %s\n", f.Guide)
			}
		}
		if patch != "" {
			fmt.Fprintln(stdout, "Proposed .gtfo decisions:")
			fmt.Fprint(stdout, patch)
		}
		if left == 0 && !output.quiet && !output.dryRun {
			fmt.Fprintf(os.Stderr, "Next: run gtfo units --map %q with the units' states.\n", out)
		}
	}
	if left > 0 {
		return errBlocked
	}
	return nil
}

// changes says what a step added, moved and renamed.
func changes(prev, m *gtfo.StructureMap) []string {
	var out []string
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			at := s.Reference() + "/" + c.Name
			if prev != nil && len(c.Units) > 0 {
				if ps, pc := prev.Component(c.Units[0]); pc != nil {
					was := ps.Reference() + "/" + pc.Name
					switch {
					case c.ID != pc.ID && pc.ID != "":
						out = append(out, fmt.Sprintf("split %s out of %s", at, was))
					case was != at:
						out = append(out, fmt.Sprintf("%s is now %s", was, at))
					}
					continue
				}
			}
			out = append(out, fmt.Sprintf("added %s (%s)", at, strings.Join(c.Units, ", ")))
		}
	}
	return out
}

// mapBase is the directory a map's unit paths are relative to.
func mapBase(m *gtfo.StructureMap, mapPath string) (string, error) {
	base, err := filepath.Abs(filepath.Join(filepath.Dir(mapPath), filepath.FromSlash(m.Base)))
	if err != nil {
		return "", err
	}
	if !isDir(base) {
		return "", fmt.Errorf("%s: its base %s is no directory here: keep the map where it was, relative to the tree", mapPath, m.Base)
	}
	return base, nil
}

// readMapUnits reads the units a command works on: the map's, from its base.
// A map that records none takes --estate.
func readMapUnits(m *gtfo.StructureMap, mapPath, estate string, tg gtfo.TerragruntOptions) ([]*gtfo.TGUnit, error) {
	if m.Base == "" {
		if estate == "" {
			return nil, fmt.Errorf("%s records no base: give --estate", mapPath)
		}
		return gtfo.ReadEstate(estate, tg)
	}
	base, err := mapBase(m, mapPath)
	if err != nil {
		return nil, err
	}
	if estate != "" {
		abs, err := filepath.Abs(estate)
		if err != nil {
			return nil, err
		}
		if r, err := filepath.Rel(base, abs); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("--estate %s is outside the map's base %s", estate, base)
		}
	}
	var rels []string
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			rels = append(rels, c.Units...)
		}
	}
	units, err := gtfo.ReadUnits(base, rels, tg)
	if err != nil {
		return nil, err
	}
	return units, m.CheckSourcePins(units, tg.SourceMap)
}

// anyUnitUnder says whether one of the map's units is under base.
func anyUnitUnder(base string, m *gtfo.StructureMap) bool {
	n := 0
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, u := range c.Units {
				n++
				if u != "." && hasRootConfig(filepath.Join(base, filepath.FromSlash(u))) {
					return true
				}
				if u == "." {
					return hasRootConfig(base)
				}
			}
		}
	}
	return n == 0
}

func hasRootConfig(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "terragrunt.hcl")); err == nil {
		return true
	}
	for _, pattern := range []string{"*.tf", "*.tf.json", "*.tofu", "*.tofu.json"} {
		if files, _ := filepath.Glob(filepath.Join(dir, pattern)); len(files) > 0 {
			return true
		}
	}
	return false
}

// gitRoot is the repository a directory is in, or "".
func gitRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

func hasComments(path string) (bool, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			return true, nil
		}
	}
	return false, nil
}

func orElse(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
