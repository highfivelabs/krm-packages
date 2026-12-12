// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// The ledger says where every Terraform instance in a state went. One row
// per instance, whatever became of it: a converted resource (one row may
// point at several objects, and several rows at one), a deposed instance, an
// in-cluster resource, a data source, a gap. Nothing is dropped from it;
// what the converter does not carry shows as its disposition, so accounting
// can be checked against the state (BND-469).
//
// Provenance lives here, never on the objects: a composed chart's objects
// carry no Terraform address, and the ledger row names the chart and the
// resource ID inside it.
type Ledger struct {
	Rows []*LedgerRow `json:"rows"`
	// Edges are the wiring between Components, from the structure map.
	Edges []LedgerEdge `json:"edges,omitempty"`
	// Missing are the map's units whose state was not read: their
	// instances are not on the ledger, so accounting cannot pass.
	Missing []string `json:"missing,omitempty"`
	// Unplaced are converted objects their unit's chart does not hold.
	Unplaced []string `json:"unplaced,omitempty"`
}

// LedgerEdge is one dependency between Components: referenced (an input
// reads the producer's output; wiring.json says whether it is wired or stays
// literal), ordered, or pinned-external (a literal that
// leaves the StackInstance, never shown as live wiring).
type LedgerEdge struct {
	From   string `json:"from"` // stack/component of the consumer
	To     string `json:"to"`   // stack/component of the producer
	Input  string `json:"input,omitempty"`
	Output string `json:"output,omitempty"`
	Status string `json:"status"` // referenced | ordered | pinned-external
}

// Dispositions of a ledger row.
const (
	DispConverted    = "converted"      // at least one object came from it
	DispGap          = "gap"            // a cloud resource with no kind
	DispTerraformOnl = "terraform-only" // no cloud resource, or a data source
	DispInCluster    = "in-cluster"     // a Kubernetes or Helm resource
	DispDeposed      = "deposed"        // create_before_destroy left it behind
	DispUnaccounted  = "unaccounted"    // the converter said nothing about it
)

// LedgerRow is one instance of a state.
type LedgerRow struct {
	// Address is the instance's full address, with its instance key.
	Address string `json:"address"`
	// Deposed is the deposed key when the instance is a deposed one.
	Deposed  string `json:"deposed,omitempty"`
	Type     string `json:"type"`
	Mode     string `json:"mode,omitempty"`
	Provider string `json:"provider,omitempty"`
	// State names the state the instance was read from.
	State string `json:"state,omitempty"`
	// Stack and Component are the structure map's owner of the state.
	Stack       string         `json:"stack,omitempty"`
	Component   string         `json:"component,omitempty"`
	Disposition string         `json:"disposition"`
	Reason      string         `json:"reason,omitempty"`
	To          []LedgerTarget `json:"to,omitempty"`
}

// LedgerTarget is one place an instance went.
type LedgerTarget struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Scope is the project the object is in, when it names one.
	Scope string `json:"scope,omitempty"`
	// Chart and ID say where the object sits in a composed chart.
	Chart string `json:"chart,omitempty"`
	ID    string `json:"id,omitempty"`
}

// BuildLedger accounts for every instance of the state against a
// conversion's result: deposed instances and in-cluster resources
// included. state names the state for the rows.
func BuildLedger(st *State, res *Result, state string) *Ledger {
	objs := map[string][]*Object{}
	for _, o := range res.Objects {
		objs[o.Source] = append(objs[o.Source], o)
	}
	finds := map[string][]Finding{}
	for _, f := range res.Findings {
		finds[f.Source] = append(finds[f.Source], f)
	}
	foldedInto := map[string]*Object{}
	for _, o := range res.Objects {
		for _, a := range o.Folded {
			foldedInto[a] = o
		}
	}
	l := &Ledger{}
	for _, r := range st.Resources {
		for _, in := range r.Instances {
			row := &LedgerRow{Address: instanceAddress(r, in), Type: r.Type, Mode: r.Mode, Provider: ProviderName(r.Provider), State: state, Deposed: in.Deposed}
			switch {
			case in.Deposed != "":
				row.Disposition = DispDeposed
				row.Reason = "create_before_destroy replaced it; the next apply destroys it, so it is not adopted"
			case foldedInto[row.Address] != nil:
				// Several resources, one object: the part is carried in
				// the object it folded into.
				o := foldedInto[row.Address]
				row.Disposition = DispConverted
				row.Reason = "folded into " + o.Kind + " " + o.Name()
				row.To = append(row.To, target(o))
			case len(objs[row.Address]) > 0:
				row.Disposition = DispConverted
				for _, o := range objs[row.Address] {
					row.To = append(row.To, target(o))
				}
			default:
				row.Disposition = DispUnaccounted
				for _, f := range finds[row.Address] {
					switch f.Class {
					case "gap", "refused":
						row.Disposition, row.Reason = DispGap, f.Reason
					case "terraform-only":
						row.Disposition, row.Reason = DispTerraformOnl, f.Reason
					case "in-cluster":
						row.Disposition, row.Reason = DispInCluster, f.Reason
					}
					if row.Disposition != DispUnaccounted {
						break
					}
				}
			}
			l.Rows = append(l.Rows, row)
		}
	}
	return l
}

// instanceAddress is an instance's full address.
func instanceAddress(r StateResource, in StateInstance) string {
	base := r.Type + "." + r.Name
	if r.Mode == "data" {
		base = "data." + base
	}
	if r.Module != "" {
		base = r.Module + "." + base
	}
	return base + indexSuffix(in.IndexKey)
}

func target(o *Object) LedgerTarget {
	return LedgerTarget{Kind: o.Kind, Name: o.Name(), Scope: str(dig(o.Obj, "metadata", "annotations", annProject))}
}

// Place records where a composed chart put each object: the chart, and the
// resource ID inside it. An object is matched to the chart's resource of its
// kind by its resource ID, else by the Terraform block it came from, else
// when the chart holds one resource of that kind. What matches nothing is
// returned, and kept on the ledger.
func (l *Ledger) Place(chart string, objs []*Object, spec *ChartSpec) []string {
	var unplaced []string
	for _, o := range objs {
		id := chartResource(o, spec)
		if id == "" {
			unplaced = append(unplaced, fmt.Sprintf("%s %s (from %s) is not in chart %s", o.Kind, o.Name(), o.Source, chart))
			continue
		}
		for _, row := range l.Rows {
			if row.Address != o.Source || row.Deposed != "" {
				continue
			}
			for j := range row.To {
				if row.To[j].Kind == o.Kind && row.To[j].Name == o.Name() && row.To[j].ID == "" {
					row.To[j].Chart, row.To[j].ID = chart, id
					break
				}
			}
		}
	}
	l.Unplaced = append(l.Unplaced, unplaced...)
	return unplaced
}

// chartResource is the ID of the chart's resource that renders o, or "".
func chartResource(o *Object, spec *ChartSpec) string {
	annID := str(dig(o.Obj, "metadata", "annotations", AnnID))
	if annID == "" {
		annID = strings.ToLower(o.Kind) + "-" + o.Name()
	}
	var byKind, byAddr []string
	addr := stripKeys(o.Source)
	for _, r := range spec.Resources {
		if r.Kind != o.Kind {
			continue
		}
		if r.ID == annID {
			return r.ID
		}
		byKind = append(byKind, r.ID)
		if r.Address != "" && (addr == r.Address || strings.HasSuffix(addr, "."+r.Address)) {
			byAddr = append(byAddr, r.ID)
		}
	}
	switch {
	case len(byAddr) == 1:
		return byAddr[0]
	case len(byKind) == 1:
		return byKind[0]
	}
	return ""
}

// Row finds a row by address (the current instance when Deposed is empty).
func (l *Ledger) Row(address, deposed string) *LedgerRow {
	for _, r := range l.Rows {
		if r.Address == address && r.Deposed == deposed {
			return r
		}
	}
	return nil
}

// Count gives rows by disposition, sorted by name.
func (l *Ledger) Count() map[string]int {
	m := map[string]int{}
	for _, r := range l.Rows {
		m[r.Disposition]++
	}
	return m
}

// Dispositions lists the dispositions present, sorted.
func (l *Ledger) Dispositions() []string {
	var out []string
	for d := range l.Count() {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// WriteLedger writes the ledger as ledger.json under dir.
func WriteLedger(dir string, l *Ledger) error {
	out := struct {
		*Ledger
		Verdicts Verdicts `json:"verdicts"`
		Overall  string   `json:"overall"`
	}{Ledger: l, Verdicts: l.Check(nil)}
	out.Overall = out.Verdicts.Overall()
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "ledger.json"), append(b, '\n'), 0o644)
}
