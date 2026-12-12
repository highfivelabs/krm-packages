// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Unit charts (BND-469 slice 3): each Package of the structure map is one
// chart, composed from the states of every unit that runs it, with the
// module those units run read as evidence. Its values follow the module's
// declared variables, its secrets are references, and its outputs are the
// module's output blocks. The chart is proved against each unit's state.

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// UnitChartOptions say where the states and the module sources are.
type UnitChartOptions struct {
	Out     string
	Version string
	// StateDir holds <unit path>/terraform.tfstate; States overrides it
	// per unit.
	StateDir string
	States   map[string]string
	// SourceMap maps a remote module source (before its //) to a checkout.
	// A registry or git module is read from there; nothing is fetched.
	SourceMap map[string]string
}

// UnitCharts is what composing a map's Packages gave.
type UnitCharts struct {
	FleetResult
	// Notes say what a Package's chart could not use or cover.
	Notes []string
	// Units is where each unit (by path) went.
	Units map[string]*UnitInstance
	// Reused are the chart directories an earlier run proved from the same
	// inputs, left as they are.
	Reused map[string]bool
}

// UnitInstance is a unit's instance in its Package's chart.
type UnitInstance struct {
	Chart *FleetComposed
	// Name is the instance's name in the chart.
	Name  string
	State *State
}

// ComposeUnits composes one chart per Package of the map.
func ComposeUnits(m *StructureMap, units []*TGUnit, k *KCC, opt UnitChartOptions) (*UnitCharts, error) {
	byRel := map[string]*TGUnit{}
	for _, u := range units {
		byRel[u.Rel] = u
	}
	pkgUnits := map[string][]string{}
	out := &UnitCharts{Units: map[string]*UnitInstance{}, Reused: map[string]bool{}}
	if err := unknownStates(m, opt.States); err != nil {
		return nil, err
	}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			// A Component is one Package: one that merged Components of
			// other modules has no chart to compose yet.
			other := false
			for _, x := range c.Merged {
				other = other || x.Package != c.Package || x.Source != c.Source
			}
			if other {
				out.Blocked = append(out.Blocked, fmt.Sprintf("%s: component %s/%s merges units of other modules, and a Package is one module: undo the merge, or write its chart by hand", c.Package, s.Name, c.Name))
				continue
			}
			pkgUnits[c.Package] = append(pkgUnits[c.Package], c.Units...)
		}
	}
	for _, pkg := range sortedKeys(pkgUnits) {
		rels := pkgUnits[pkg]
		sort.Strings(rels)
		var insts []*FleetInstance
		var instUnits []string
		dirs := map[string]bool{}
		unread := ""
		for _, rel := range rels {
			u := byRel[rel]
			if u == nil {
				return nil, fmt.Errorf("the map's unit %s is not in the estate", rel)
			}
			dir := ""
			switch {
			case u.Source == "":
				dir = u.Dir
			case isLocalSource(u.Source):
				dir = localSource(u.Dir, u.Source)
			default:
				dir = mappedSource(u.Source, opt.SourceMap)
			}
			if dir == "" {
				unread = u.Source
			} else {
				dirs[dir] = true
			}
			path := unitStatePath(rel, opt.States, opt.StateDir)
			if path == "" {
				out.Notes = append(out.Notes, fmt.Sprintf("%s: no state for unit %s: the chart is not proved against it", pkg, rel))
				continue
			}
			insts = append(insts, &FleetInstance{Name: sanitize(strings.ReplaceAll(rel, "/", "-")), Unit: rel, StatePath: path})
			instUnits = append(instUnits, rel)
		}
		if len(insts) == 0 {
			out.Blocked = append(out.Blocked, pkg+": no state of any of its units")
			continue
		}
		if err := loadFleet(insts); err != nil {
			return nil, err
		}
		moduleDir := ""
		if unread == "" && len(dirs) == 1 {
			moduleDir = sortedKeys(dirs)[0]
		}
		inputs := proofInputs(pkg, opt.Version+" "+unread, insts, moduleDir, k)
		notes := len(out.Notes)
		var mod *Module
		var res *FleetResult
		switch kept := readProof(opt.Out, pkg, inputs); {
		case kept != nil:
			res = kept.result(opt.Out)
			out.Notes = append(out.Notes, kept.Notes...)
			for _, c := range res.Charts {
				out.Reused[c.Dir] = true
			}
		case unread != "":
			out.Notes = append(out.Notes, fmt.Sprintf("%s: the module %s is not read (map it to a checkout with --source-map), so values follow the states alone, not the module's variables, and it declares no module outputs", pkg, unread))
		case len(dirs) > 1:
			out.Blocked = append(out.Blocked, fmt.Sprintf("%s: its units run %d module directories (%s): a Package is one module, so give each its own with a package override", pkg, len(dirs), strings.Join(sortedKeys(dirs), ", ")))
			continue
		default:
			var err error
			if mod, err = ReadModule(sortedKeys(dirs)[0]); err != nil {
				return nil, fmt.Errorf("%s: %w", pkg, err)
			}
			if len(mod.Variables) == 0 && len(mod.Resources) == 0 && len(mod.Calls) == 0 {
				out.Notes = append(out.Notes, pkg+": "+sortedKeys(dirs)[0]+" holds no Terraform: values follow the states alone")
				mod = nil
			}
		}
		if res == nil {
			var err error
			if res, err = ComposeFleet(insts, k, FleetOptions{Out: opt.Out, Single: pkg, Source: mod, Version: opt.Version}); err != nil {
				return nil, fmt.Errorf("%s: %w", pkg, err)
			}
			if len(res.Charts) > 1 {
				out.Notes = append(out.Notes, fmt.Sprintf("%s: its instances differ too much for one chart: %d were written", pkg, len(res.Charts)))
			}
			if err := writeProof(opt.Out, pkg, inputs, res, out.Notes[notes:]); err != nil {
				return nil, err
			}
		}
		// loadFleet named the instances; each is in one chart.
		for i, in := range insts {
			for _, c := range res.Charts {
				for _, ci := range c.Spec.Fleet.Instances {
					if ci.Name == in.Name {
						out.Units[instUnits[i]] = &UnitInstance{Chart: c, Name: in.Name, State: in.State}
					}
				}
			}
		}
		out.Charts = append(out.Charts, res.Charts...)
		out.Findings = append(out.Findings, res.Findings...)
		out.Blocked = append(out.Blocked, res.Blocked...)
	}
	stale, err := staleCharts(opt.Out, out.Charts)
	if err != nil {
		return nil, err
	}
	for _, d := range stale {
		out.Notes = append(out.Notes, d+" holds a chart an earlier run composed and this one did not write: remove it before using the directory (gtfo ledger --charts reads it)")
	}
	return out, nil
}

// staleCharts are the directories under out holding a unit chart this run
// did not write. Nothing is removed: a person may have edited one.
func staleCharts(out string, charts []*FleetComposed) ([]string, error) {
	written := map[string]bool{}
	for _, c := range charts {
		written[c.Dir] = true
	}
	paths, err := filepath.Glob(filepath.Join(out, "*", "chartspec.yaml"))
	if err != nil {
		return nil, err
	}
	var stale []string
	for _, p := range paths {
		if !written[filepath.Dir(p)] {
			stale = append(stale, filepath.Dir(p))
		}
	}
	return stale, nil
}
