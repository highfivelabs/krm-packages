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
	var ledgers, getenv multiFlag
	var asJSON bool
	fs.StringVar(&mapPath, "map", "import/map.yaml", "the structure map")
	fs.StringVar(&base, "out", "", "write PATH.excalidraw and PATH.svg (default: the map's path without .yaml)")
	fs.StringVar(&estate, "estate", "", "the estate's directory: list the resources each unit's local module declares")
	fs.Var(&ledgers, "ledger", "[UNIT=]ledger.json: list and flag the resources it accounts for (repeatable)")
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
	if estate != "" {
		tg := gtfo.TerragruntOptions{Env: map[string]string{}}
		for _, g := range getenv {
			k, v, _ := strings.Cut(g, "=")
			tg.Env[k] = v
		}
		units, err := gtfo.ReadEstate(estate, tg)
		if err != nil {
			return err
		}
		opt.Modules = gtfo.ModuleResources(units)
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
	fmt.Fprintf(out, "%s.excalidraw, %s.svg: %d StackTemplates, %d Components, %d edges, %d findings\n", base, base, len(d.Stacks), components, len(d.Edges), len(d.Findings))
	return nil
}
