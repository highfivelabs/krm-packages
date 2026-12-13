// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"fmt"
	"sort"
	"strings"
)

// Verdict statuses. UNKNOWN is its own status and never rolls up into a pass.
const (
	Pass    = "PASS"
	Fail    = "FAIL"
	Unknown = "UNKNOWN"
)

// Verdict is one result with its reason.
type Verdict struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
	// Detail counts what the verdict looked at.
	Detail map[string]int `json:"detail,omitempty"`
}

// Verdicts are the ledger's separate results. They are never merged into
// one: a pass of one says nothing of another, and the strict single-object
// result of the BND-407 design is not relabelled by the mapping graph.
type Verdicts struct {
	// Accounting: every instance of every state has a row, and none is
	// unaccounted.
	Accounting Verdict `json:"accounting"`
	// Mapping: every row has one Component, every destination one owning
	// Component, and every one-to-many and many-to-one mapping resolves.
	Mapping Verdict `json:"mapping"`
	// StateNoOp: the prepared render preserves the state, offline.
	StateNoOp Verdict `json:"state_no_op"`
	// LiveNoOp: adoption made no cloud mutation. It needs a cluster and a
	// cloud, so it is UNKNOWN here.
	LiveNoOp Verdict `json:"live_no_op"`
}

// Assign gives each row the Component the map puts its state in, and
// records the map's edges. A row's State is the unit path.
func (l *Ledger) Assign(m *StructureMap) {
	for _, r := range l.Rows {
		if st, c := m.Component(r.State); c != nil {
			r.Stack, r.Component = st.Reference(), c.Name
		}
	}
	l.Edges = nil
	for _, s := range m.Stacks {
		for _, c := range s.Components {
			from := s.Reference() + "/" + c.Name
			wired := map[string]bool{}
			for _, w := range c.Wires {
				wired[w.Component] = true
				l.Edges = append(l.Edges, LedgerEdge{From: from, To: s.Reference() + "/" + w.Component, Input: w.Input, Output: w.Output, Status: "referenced"})
			}
			for _, d := range c.DependsOn {
				if !wired[d] {
					l.Edges = append(l.Edges, LedgerEdge{From: from, To: s.Reference() + "/" + d, Status: "ordered"})
				}
			}
			for _, e := range c.External {
				st := e.Status
				if e.Order {
					st = "pinned-external"
				}
				to := e.Unit
				if _, p := m.Component(e.Unit); p != nil {
					to = p.Name
				}
				l.Edges = append(l.Edges, LedgerEdge{From: from, To: orDefault(e.Stack, "not-imported") + "/" + to, Input: e.Input, Output: e.Output, Status: st})
			}
		}
	}
	sort.SliceStable(l.Edges, func(i, j int) bool {
		a, b := l.Edges[i], l.Edges[j]
		return a.From+"\x00"+a.To+"\x00"+a.Input < b.From+"\x00"+b.To+"\x00"+b.Input
	})
}

// Merge adds another state's rows and edges (an estate is many states).
func (l *Ledger) Merge(o *Ledger) {
	l.Rows = append(l.Rows, o.Rows...)
	l.Edges = append(l.Edges, o.Edges...)
	l.Missing = append(l.Missing, o.Missing...)
	l.Unplaced = append(l.Unplaced, o.Unplaced...)
}

// Check gives the verdicts. state is what the offline proof said (nil: it
// did not run, so UNKNOWN).
func (l *Ledger) Check(stateNoOp *Verdict) Verdicts {
	v := Verdicts{
		Accounting: l.accounting(),
		Mapping:    l.mapping(),
		StateNoOp:  Verdict{Status: Unknown, Reason: "the prepared render was not compared with the state"},
		LiveNoOp:   Verdict{Status: Unknown, Reason: "needs a cluster and a cloud; not run"},
	}
	if stateNoOp != nil {
		v.StateNoOp = *stateNoOp
	}
	return v
}

func (l *Ledger) accounting() Verdict {
	var un []string
	for _, r := range l.Rows {
		if r.Disposition == DispUnaccounted || r.Disposition == "" {
			un = append(un, r.Address)
		}
	}
	d := map[string]int{"rows": len(l.Rows), "unaccounted": len(un)}
	for k, n := range l.Count() {
		d[k] = n
	}
	if len(l.Rows) == 0 {
		return Verdict{Status: Unknown, Reason: "the ledger holds no rows", Detail: d}
	}
	if len(un) > 0 {
		sort.Strings(un)
		return Verdict{Status: Fail, Reason: fmt.Sprintf("%d instances have no disposition: %s", len(un), strings.Join(first(un, 5), ", ")), Detail: d}
	}
	if len(l.Missing) > 0 {
		d["units_without_state"] = len(l.Missing)
		return Verdict{Status: Unknown, Reason: fmt.Sprintf("no state was read for %d units, so their instances are not counted: %s", len(l.Missing), strings.Join(first(l.Missing, 5), ", ")), Detail: d}
	}
	return Verdict{Status: Pass, Detail: d}
}

// mapping checks the graph: a partition of rows into Components, each
// destination owned by one Component, and counts the one-to-many and
// many-to-one mappings it carries (those are valid, and reported).
func (l *Ledger) mapping() Verdict {
	var bad []string
	owner := map[string]map[string]bool{} // destination -> Components
	sources := map[string]int{}
	d := map[string]int{"one_to_many": 0, "many_to_one": 0}
	for _, r := range l.Rows {
		if r.Deposed == "" && r.Component == "" {
			bad = append(bad, r.Address+": no Component")
		}
		if len(r.To) > 1 {
			d["one_to_many"]++
		}
		for _, t := range r.To {
			// A destination is an object of one stack: two stacks hold
			// their own, though the names are alike.
			k := r.Stack + "/" + t.Scope + "/" + t.Kind + "/" + t.Name
			if owner[k] == nil {
				owner[k] = map[string]bool{}
			}
			owner[k][r.Stack+"/"+r.Component] = true
			sources[k]++
		}
	}
	for k, n := range sources {
		if n > 1 {
			d["many_to_one"]++
		}
		if len(owner[k]) > 1 {
			var cs []string
			for c := range owner[k] {
				cs = append(cs, c)
			}
			sort.Strings(cs)
			bad = append(bad, fmt.Sprintf("%s is owned by %s", k, strings.Join(cs, " and ")))
		}
	}
	bad = append(bad, l.Unplaced...)
	if len(l.Rows) == 0 {
		return Verdict{Status: Unknown, Reason: "the ledger holds no rows", Detail: d}
	}
	if len(bad) > 0 {
		sort.Strings(bad)
		return Verdict{Status: Fail, Reason: fmt.Sprintf("%d problems: %s", len(bad), strings.Join(first(bad, 5), "; ")), Detail: d}
	}
	return Verdict{Status: Pass, Detail: d}
}

func first(s []string, n int) []string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Overall rolls the verdicts up: any FAIL fails, else any UNKNOWN is
// UNKNOWN, and only when every one passes does it pass.
func (v Verdicts) Overall() string {
	out := Pass
	for _, x := range []Verdict{v.Accounting, v.Mapping, v.StateNoOp, v.LiveNoOp} {
		switch x.Status {
		case Fail:
			return Fail
		case Pass:
		default:
			out = Unknown
		}
	}
	return out
}
