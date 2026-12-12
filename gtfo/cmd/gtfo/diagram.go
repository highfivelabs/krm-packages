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

// cmdDiagram draws a structure map as Excalidraw and SVG.
func cmdDiagram(args []string, out io.Writer) (err error) {
	fs := flag.NewFlagSet("structure diagram", flag.ContinueOnError)
	var mapPath, base, estate string
	var statesDir string
	var ledgers, getenv, states, sourceMap multiFlag
	var output commandOutput
	output.register(fs, "Draw a structure map as Excalidraw and SVG.", "gtfo structure diagram --map import/map.yaml")
	defer output.failure(out, fs, &err)
	fs.StringVar(&mapPath, "map", "import/map.yaml", "the structure map")
	fs.StringVar(&base, "out", "", "write PATH.excalidraw and PATH.svg (default: the map's path without .yaml)")
	fs.StringVar(&estate, "estate", "", estateHelp)
	fs.StringVar(&statesDir, "states", "", "a directory holding each unit's state as <unit path>/terraform.tfstate: list its resources with their live IDs")
	fs.Var(&states, "state", "UNIT=FILE: one unit's state (repeatable)")
	fs.Var(&sourceMap, "source-map", "URL=DIR: read a remote module source from a checkout, with --estate (repeatable)")
	fs.Var(&ledgers, "ledger", "[UNIT=]ledger.json: flag the resources it accounts for, and list them for a unit with no state (repeatable)")
	fs.Var(&getenv, "getenv", "NAME=VALUE for get_env, with --estate (repeatable)")
	if helpRequested(args) {
		fs.Usage()
		return nil
	}
	if err := output.parse(fs, args); err != nil {
		return err
	}
	if base == "-" || mapPath == "-" {
		return fmt.Errorf("--out and --map require a path: use --output to read the diagram on standard output")
	}
	m, err := gtfo.ReadMap(mapPath)
	if err != nil {
		return err
	}
	var opt gtfo.DiagramOptions
	for _, l := range ledgers {
		unit, file, ok := strings.Cut(l, "=")
		if !ok {
			unit, file = "", l
		}
		if opt.Ledger == nil {
			opt.Ledger = &gtfo.Ledger{}
		}
		if err := gtfo.ReadLedger(opt.Ledger, file, unit); err != nil {
			return err
		}
	}
	remote := map[string]string{}
	for _, v := range sourceMap {
		url, dir, ok := strings.Cut(v, "=")
		if !ok {
			return fmt.Errorf("--source-map %q: want URL=DIR", v)
		}
		remote[url] = dir
	}
	if len(remote) > 0 && estate == "" {
		return fmt.Errorf("--source-map needs --estate, which names the module each unit runs")
	}
	if estate != "" {
		tg := gtfo.TerragruntOptions{Env: map[string]string{}, SourceMap: remote}
		if err := pairs(getenv, tg.Env, "--getenv"); err != nil {
			return err
		}
		units, err := readMapUnits(m, mapPath, estate, tg)
		if err != nil {
			return err
		}
		opt.Modules = gtfo.ModuleResources(units, remote)
	}
	given := map[string]string{}
	for _, v := range states {
		unit, file, ok := strings.Cut(v, "=")
		if !ok {
			return fmt.Errorf("--state %q: want UNIT=FILE", v)
		}
		given[unit] = file
	}
	if opt.States, err = gtfo.ReadUnitStates(m, statesDir, given); err != nil {
		return err
	}
	d, err := gtfo.BuildDiagram(m, opt)
	if err != nil {
		return err
	}
	if base == "" {
		base = strings.TrimSuffix(mapPath, filepath.Ext(mapPath))
	}
	if !output.dryRun {
		scene, err := d.Excalidraw()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(base+".excalidraw", scene, 0o644); err != nil {
			return err
		}
		if err := os.WriteFile(base+".svg", d.SVG(), 0o644); err != nil {
			return err
		}
	}
	if output.structured() {
		return output.write(out, map[string]any{
			"estate": d.Estate, "stacks": d.Stacks, "edges": d.Edges, "findings": d.Findings,
			"excalidraw_path": base + ".excalidraw", "svg_path": base + ".svg", "dry_run": output.dryRun,
		})
	}
	if output.dryRun {
		fmt.Fprint(out, "Would write ")
	}
	components := 0
	for _, s := range d.Stacks {
		for _, in := range s.Instances {
			components += len(in.Components)
		}
	}
	read := ""
	if statesDir != "" || len(states) > 0 {
		units := 0
		for _, s := range m.Stacks {
			for _, c := range s.Components {
				units += len(c.Units)
			}
		}
		read = fmt.Sprintf(", state read for %d of %d units", len(opt.States), units)
	}
	fmt.Fprintf(out, "%s.excalidraw, %s.svg: %d StackTemplates, %d Components, %d edges, %d findings%s\n", base, base, len(d.Stacks), components, len(d.Edges), len(d.Findings), read)
	return nil
}
