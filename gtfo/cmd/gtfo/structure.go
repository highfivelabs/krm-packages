// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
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
	fs := flag.NewFlagSet("structure", flag.ExitOnError)
	var estate, mapPath, out, base string
	var getenv multiFlag
	fs.StringVar(&estate, "estate", "", "the directory to import: one unit's, or a tree of them (terragrunt.hcl, read statically)")
	fs.StringVar(&mapPath, "map", "", "the map to grow (default: --out, when it is there)")
	fs.StringVar(&out, "out", "", "where to write the map (default: --map, else import/map.yaml)")
	fs.StringVar(&base, "base-dir", "", "the directory unit paths are relative to, for a new map (default: --estate; for one unit's directory, its git repository)")
	fs.Var(&getenv, "getenv", "NAME=VALUE for get_env (repeatable)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if estate == "" {
		usage()
	}
	if out == "" {
		out = orElse(mapPath, "import/map.yaml")
	}
	if mapPath == "" {
		if _, err := os.Stat(out); err == nil {
			mapPath = out
		}
	}
	estate, err := filepath.Abs(estate)
	if err != nil {
		return err
	}
	var prev *gtfo.StructureMap
	comments := false
	if mapPath != "" {
		if prev, err = gtfo.ReadMap(mapPath); err != nil {
			return err
		}
		if comments, err = hasComments(mapPath); err != nil {
			return err
		}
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
	case prev == nil && isUnit(estate):
		base = orElse(gitRoot(estate), estate)
	default:
		base = estate
	}
	if base, err = filepath.Abs(base); err != nil {
		return err
	}
	if prev != nil && prev.Base == "" && !anyUnitUnder(base, prev) {
		return fmt.Errorf("%s records no base and none of its units is under %s: pass --base-dir, the directory it was made from", mapPath, base)
	}
	tg := gtfo.TerragruntOptions{Env: map[string]string{}}
	for _, g := range getenv {
		k, v, _ := strings.Cut(g, "=")
		tg.Env[k] = v
	}
	opt := gtfo.ImportOptions{Base: base, Dir: estate, Prev: prev}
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
	if comments {
		m.Findings = append(m.Findings, gtfo.StructureFinding{Source: mapPath, Type: "edit", Reason: "the map had comments, which are not kept when it is written"})
	}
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
	c, p, x := m.Counts()
	left := 0
	for _, f := range m.Findings {
		if !f.Accepted {
			left++
		}
	}
	fmt.Printf("%s: %d Components, %d Packages, %d stacks, %d wired edges leave their StackInstance (pinned-external), %d findings, %d accepted\n", out, c, p, len(m.Stacks), x, left, len(m.Findings)-left)
	for _, line := range changes(prev, m) {
		fmt.Println("  " + line)
	}
	for _, f := range m.Findings {
		mark := ""
		if f.Accepted {
			mark = "(accepted) "
		}
		fmt.Printf("  %s%s: %s: %s\n", mark, f.Source, f.Type, f.Reason)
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
			at := s.Name + "/" + c.Name
			var was string
			if prev != nil {
				if ps, pc := prev.Component(c.Units[0]); pc != nil {
					was = ps.Name + "/" + pc.Name
				}
			}
			switch was {
			case at:
			case "":
				out = append(out, fmt.Sprintf("added %s (%s)", at, strings.Join(c.Units, ", ")))
			default:
				out = append(out, fmt.Sprintf("%s is now %s", was, at))
			}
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
	return gtfo.ReadUnits(base, rels, tg)
}

// anyUnitUnder says whether one of the map's units is under base.
func anyUnitUnder(base string, m *gtfo.StructureMap) bool {
	n := 0
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, u := range c.Units {
				n++
				if u != "." && isUnit(filepath.Join(base, filepath.FromSlash(u))) {
					return true
				}
				if u == "." {
					_, err := os.Stat(filepath.Join(base, "terragrunt.hcl"))
					return err == nil
				}
			}
		}
	}
	return n == 0
}

// isUnit says whether a directory is one unit's: it has a terragrunt.hcl and
// nothing under it has one, so it is no tree with a root configuration.
func isUnit(dir string) bool {
	n := 0
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".terragrunt-cache" || d.Name() == ".terraform" || d.Name() == ".git") {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "terragrunt.hcl" {
			n++
		}
		return nil
	})
	_, serr := os.Stat(filepath.Join(dir, "terragrunt.hcl"))
	return err == nil && serr == nil && n == 1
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
