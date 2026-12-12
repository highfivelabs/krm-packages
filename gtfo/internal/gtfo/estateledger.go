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
	used := map[string]bool{}
	for _, u := range units {
		path := opt.States[u]
		if path == "" && opt.StateDir != "" {
			path = filepath.Join(opt.StateDir, filepath.FromSlash(u), "terraform.tfstate")
		}
		if path == "" {
			l.Missing = append(l.Missing, u)
			continue
		}
		if _, err := os.Stat(path); os.IsNotExist(err) && opt.States[u] == "" {
			l.Missing = append(l.Missing, u)
			continue
		}
		used[u] = true
		st, err := ReadState(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", u, err)
		}
		res := ConvertState(st, k, Options{DeletionPolicy: "abandon"})
		one := BuildLedger(st, res, u)
		if spec := opt.Charts[pkg[u]]; spec != nil {
			one.Place(pkg[u], res.Objects, spec)
		}
		l.Merge(one)
	}
	for u := range opt.States {
		if _, ok := pkg[u]; !ok {
			return nil, fmt.Errorf("--state %s: the map has no such unit", u)
		}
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
