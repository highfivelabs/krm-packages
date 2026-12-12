// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"sigs.k8s.io/yaml"
)

// The estate's ledger: one ledger per unit's state, merged, with the
// structure map's owners and edges, and where each Package's chart put the
// objects (BND-474).

// EstateLedgerOptions say where the states and the composed charts are.
type EstateLedgerOptions struct {
	// StateDir holds <unit path>/terraform.tfstate; States overrides it
	// per unit.
	StateDir string
	States   map[string]string
	// Charts are the composed charts' specs by name, which is the Package's.
	Charts map[string]*ChartSpec
}

// BuildEstateLedger accounts for every instance of every state of the map's
// units. A unit with no state is kept on the ledger as missing, so
// accounting stays UNKNOWN; a Component with no chart is not placed.
func BuildEstateLedger(m *StructureMap, k *KCC, opt EstateLedgerOptions) (*Ledger, error) {
	l := &Ledger{}
	var units []string
	pkg := map[string]string{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, u := range c.Units {
				units = append(units, u)
				pkg[u] = c.Package
			}
		}
	}
	sort.Strings(units)
	if err := unknownStates(m, opt.States); err != nil {
		return nil, err
	}
	// A chart records the units it was composed from; a Package may have
	// several charts. A chart with no unit records is matched by the
	// Package's name.
	chartOf := map[string]string{}
	byUnit := map[string]bool{} // charts that record units
	for _, name := range sortedKeys(opt.Charts) {
		f := opt.Charts[name].Fleet
		if f == nil {
			continue
		}
		for _, in := range f.Instances {
			if in.Unit == "" {
				continue
			}
			if other := chartOf[in.Unit]; other != "" && other != name {
				return nil, fmt.Errorf("charts %s and %s were both composed for unit %s: remove the one an earlier run left", other, name, in.Unit)
			}
			chartOf[in.Unit], byUnit[name] = name, true
		}
	}
	for _, u := range units {
		path := unitStatePath(u, opt.States, opt.StateDir)
		if path == "" {
			l.Missing = append(l.Missing, u)
			continue
		}
		st, err := ReadState(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u, err)
		}
		res := ConvertState(st, k, Options{DeletionPolicy: "abandon"})
		one := BuildLedger(st, res, u)
		if opt.Charts != nil {
			chart := chartOf[u]
			if chart == "" && !byUnit[pkg[u]] {
				chart = pkg[u]
			}
			if spec := opt.Charts[chart]; spec != nil {
				one.Place(chart, res.Objects, spec)
			} else if len(res.Objects) > 0 {
				one.Unplaced = append(one.Unplaced, fmt.Sprintf("unit %s: none of the charts was composed for it (Package %s)", u, pkg[u]))
			}
		}
		l.Merge(one)
	}
	l.Assign(m)
	return l, nil
}

// ReadChartSpecs reads <dir>/*/chartspec.yaml, by chart name.
func ReadChartSpecs(dir string) (map[string]*ChartSpec, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*", "chartspec.yaml"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("%s holds no */chartspec.yaml", dir)
	}
	out := map[string]*ChartSpec{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var s ChartSpec
		if err := yaml.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if out[s.Chart.Name] != nil {
			return nil, fmt.Errorf("%s: two charts are named %s", p, s.Chart.Name)
		}
		out[s.Chart.Name] = &s
	}
	return out, nil
}

// ReadUnitStates reads the state of each of the map's units that has one:
// the file given for it, else <dir>/<unit path>/terraform.tfstate.
func ReadUnitStates(m *StructureMap, dir string, given map[string]string) (map[string]*State, error) {
	if dir != "" {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return nil, fmt.Errorf("--states %s: not a directory", dir)
		}
	}
	if err := unknownStates(m, given); err != nil {
		return nil, err
	}
	out := map[string]*State{}
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			for _, u := range c.Units {
				path := unitStatePath(u, given, dir)
				if path == "" {
					continue
				}
				st, err := ReadState(path)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", u, err)
				}
				out[u] = st
			}
		}
	}
	return out, nil
}

// unitStatePath is a unit's state file: the one given for it, else
// <dir>/<unit path>/terraform.tfstate when it is there, else "".
func unitStatePath(unit string, states map[string]string, dir string) string {
	if p := states[unit]; p != "" {
		return p
	}
	if dir == "" {
		return ""
	}
	p := filepath.Join(dir, filepath.FromSlash(unit), "terraform.tfstate")
	if _, err := os.Stat(p); os.IsNotExist(err) {
		return ""
	}
	return p
}

// unknownStates refuses a state given for a unit the map does not have.
func unknownStates(m *StructureMap, states map[string]string) error {
	for _, u := range sortedKeys(states) {
		if _, c := m.Component(u); c == nil {
			return fmt.Errorf("--state %s: the map has no such unit", u)
		}
	}
	return nil
}
