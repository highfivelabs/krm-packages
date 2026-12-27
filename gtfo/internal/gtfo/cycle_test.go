// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"github.com/highfivelabs/catalog/tools/convert"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func cycleObj(call, addr string, deps ...string) *Object {
	return &Object{Source: addr, Call: call, Kind: "K", Obj: map[string]any{"metadata": map[string]any{"name": strings.ReplaceAll(addr, ".", "-")}}, Deps: deps}
}

// Resource-level dependencies that go A1 to B1 to A2 look like a cycle once
// the resources are grouped by call. The cycle's Components merge; every
// object and every other Component's order is kept (BND-469 slice 1).
func TestGroupCycleMerges(t *testing.T) {
	objs := []*Object{
		cycleObj("a", "module.a.t.one", "module.b.t.one"),
		cycleObj("b", "module.b.t.one", "module.a.t.two"),
		cycleObj("a", "module.a.t.two"),
		cycleObj("c", "module.c.t.one", "module.a.t.one"),
		cycleObj("d", "module.d.t.one", "module.c.t.one"),
	}
	b := Group(objs, BundtOptions{Name: "x"})
	if len(b.Blocked) != 0 {
		t.Fatalf("blocked: %v", b.Blocked)
	}
	var names []string
	deps := map[string][]string{}
	count := map[string]int{}
	for _, c := range b.Components {
		names = append(names, c.Name)
		deps[c.Name] = c.DependsOn
		count[c.Name] = len(c.Objects)
	}
	sort.Strings(names)
	if want := []string{"a-b", "c", "d"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("components %v, want %v", names, want)
	}
	if count["a-b"] != 3 {
		t.Errorf("merged component holds %d objects, want 3", count["a-b"])
	}
	if !reflect.DeepEqual(deps["c"], []string{"a-b"}) {
		t.Errorf("c depends on %v, want [a-b]", deps["c"])
	}
	if !reflect.DeepEqual(deps["d"], []string{"c"}) {
		t.Errorf("d depends on %v, want [c]", deps["d"])
	}
	if len(deps["a-b"]) != 0 {
		t.Errorf("a-b depends on %v, want nothing", deps["a-b"])
	}
	found := false
	for _, n := range b.Notes {
		if strings.Contains(n, "merged") && strings.Contains(n, "a, b") {
			found = true
		}
	}
	if !found {
		t.Errorf("no note says which components merged: %v", b.Notes)
	}
}

// A cycle among Components that cannot merge (one graduates to a catalog
// chart) blocks with a finding and leaves every dependsOn in place.
func TestGroupCycleBlocks(t *testing.T) {
	objs := []*Object{
		cycleObj("a", "module.a.t.one", "module.b.t.one"),
		cycleObj("b", "module.b.t.one", "module.a.t.two"),
		cycleObj("a", "module.a.t.two"),
	}
	b := Group(objs, BundtOptions{Name: "x", Graduation: &Graduation{Calls: map[string]*Graduated{"a": {Component: "a", Chart: &convert.Chart{Package: "gcp-a", Version: "1.0.0"}}}}})
	if len(b.Blocked) == 0 || !strings.Contains(b.Blocked[0], "a, b") {
		t.Fatalf("blocked %v, want a finding naming a and b", b.Blocked)
	}
	for _, c := range b.Components {
		if len(c.DependsOn) == 0 {
			t.Errorf("%s lost its dependsOn", c.Name)
		}
	}
}

// The Environment uses the one form the Bundt spec accepts, spec.clusters
// (environments.md R27); spec.cluster and spec.namespaces are refused.
func TestEnvironmentUsesClusters(t *testing.T) {
	b := Group([]*Object{cycleObj("a", "module.a.t.one")}, BundtOptions{Name: "x", Team: "t", Env: "e", Target: "gke-1", Namespace: "ns-1"})
	var env map[string]any
	for _, d := range append(append([]map[string]any{}, b.Prereqs...), b.Record...) {
		if d["kind"] == "Environment" {
			env = d["spec"].(map[string]any)
		}
	}
	if env == nil {
		t.Fatal("no Environment written")
	}
	if _, ok := env["cluster"]; ok {
		t.Error("spec.cluster is withdrawn")
	}
	if _, ok := env["namespaces"]; ok {
		t.Error("spec.namespaces is withdrawn")
	}
	want := map[string]any{"gke-1": map[string]any{"namespaces": []any{"ns-1"}}}
	if !reflect.DeepEqual(env["clusters"], want) {
		t.Errorf("spec.clusters = %v, want %v", env["clusters"], want)
	}
}
