// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import "testing"

// BND-529: a Package names fields another controller sets in fieldOwners,
// with the owner and a reason, never in managedElsewhere.
func TestFieldOwnersNamesTheOwner(t *testing.T) {
	pool := &Object{Kind: "ContainerNodePool", Obj: map[string]any{"spec": map[string]any{"autoscaling": map[string]any{"minNodeCount": 1}}}}
	got := fieldOwners([]*Object{pool, pool})
	if len(got) != 1 {
		t.Fatalf("want one entry, got %v", got)
	}
	e := got[0].(map[string]any)
	for _, k := range []string{"kind", "path", "owner", "reason"} {
		if e[k] == nil || e[k] == "" {
			t.Errorf("entry has no %s: %v", k, e)
		}
	}
	if e["path"] != "spec.nodeCount" {
		t.Errorf("path %v", e["path"])
	}
	if got := fieldOwners([]*Object{{Kind: "ContainerNodePool", Obj: map[string]any{}}}); len(got) != 0 {
		t.Errorf("a pool with no autoscaling got %v", got)
	}
}
