// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The compiler's copy of the placement block's schema fragment is the
// library's (hack/sync-lib.sh).
func TestPlacementSchemaCopy(t *testing.T) {
	lib, err := os.ReadFile("../../../lib/hfl-common/placement.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(lib, placementSchema) {
		t.Fatal("hflcommon/placement.schema.json differs from lib/hfl-common/placement.schema.json: run hack/sync-lib.sh")
	}
}

// Every composed chart exposes the whole placement block, in the fragment's
// order, and its values.schema.json carries each value's schema as the
// fragment has it: the block never drifts between charts or from the
// library.
func TestComposedPlacementBlock(t *testing.T) {
	needHelm(t)
	var want []string
	for _, p := range placementBlock {
		want = append(want, p.Name)
	}
	if len(want) != 7 {
		t.Fatalf("placement block %v: want 7 values", want)
	}
	cs := composeFixture(t, "testdata/synthetic/gke/terraform.tfstate")
	cs = append(cs, composeFixture(t, "testdata/synthetic/shared-vpc/terraform.tfstate")...)
	for _, c := range cs {
		var got []string
		for _, v := range orderedValues(c.Spec) {
			if v.Tier == TierPlacement {
				got = append(got, v.Name)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: placement values %v, want %v", c.Spec.Chart.Name, got, want)
		}
		b, err := os.ReadFile(filepath.Join(c.Dir, "values.schema.json"))
		if err != nil {
			t.Fatal(err)
		}
		var schema struct {
			Required   []string                  `json:"required"`
			Properties map[string]map[string]any `json:"properties"`
		}
		if err := json.Unmarshal(b, &schema); err != nil {
			t.Fatal(err)
		}
		for _, p := range placementBlock {
			if !reflect.DeepEqual(schema.Properties[p.Name], p.Schema) {
				t.Errorf("%s: values.schema.json %s = %v, want hfl-common's %v", c.Spec.Chart.Name, p.Name, schema.Properties[p.Name], p.Schema)
			}
			if !slices.Contains(schema.Required, p.Name) {
				t.Errorf("%s: values.schema.json does not require %s", c.Spec.Chart.Name, p.Name)
			}
		}
	}
	// The fragment's checks hold on a composed chart: a project ID that is
	// not one stops the render.
	c := chart(t, composeFixture(t, "testdata/synthetic/gke/terraform.tfstate"), "gke-standard")
	if _, err := renderChart(c.Dir, "x", "", map[string]any{"projectId": "Not_A_Project"}); err == nil || !strings.Contains(err.Error(), "projectId") {
		t.Fatalf("projectId Not_A_Project: want a schema failure naming projectId, got %v", err)
	}
}
