// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// cmdDiagram draws a structure map as Excalidraw and SVG.
func cmdDiagram(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("structure diagram", flag.ContinueOnError)
	var mapPath, base, estate string
	var statesDir string
	var ledgers, getenv, states, sourceMap multiFlag
	var asJSON bool
	fs.StringVar(&mapPath, "map", "import/map.yaml", "the structure map")
	fs.StringVar(&base, "out", "", "write PATH.excalidraw and PATH.svg (default: the map's path without .yaml)")
	fs.StringVar(&estate, "estate", "", "the estate's directory: list the resources each unit's module declares")
	fs.StringVar(&statesDir, "states", "", "a directory holding each unit's state as <unit path>/terraform.tfstate: list its resources with their live IDs")
	fs.Var(&states, "state", "UNIT=FILE: one unit's state (repeatable)")
	fs.Var(&sourceMap, "source-map", "URL=DIR: read a remote module source from a checkout, with --estate (repeatable)")
	fs.Var(&ledgers, "ledger", "[UNIT=]ledger.json: flag the resources it accounts for, and list them for a unit with no state (repeatable)")
	fs.Var(&getenv, "getenv", "NAME=VALUE for get_env, with --estate (repeatable)")
	fs.BoolVar(&asJSON, "json", false, "print the diagram's structure as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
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
		for _, g := range getenv {
			k, v, _ := strings.Cut(g, "=")
			tg.Env[k] = v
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
	if asJSON {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(d)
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
