// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// placementSchema is hfl-common's placement block
// (lib/hfl-common/placement.schema.json, copied by hack/sync-lib.sh): the
// names, order, types, descriptions and checks of the values every composed
// chart exposes. Compose and fleet compose take the block from it, and
// valuesSchema writes its properties as they are, so the block never drifts
// between charts or from the library.
//
//go:embed hflcommon/placement.schema.json
var placementSchema []byte

// placementValue is one value of the placement block.
type placementValue struct {
	Name        string
	Type        string
	Description string
	// Schema is the value's property schema, as values.schema.json takes it.
	Schema map[string]any
}

// placementIdentity: changing these renames or moves what the chart makes.
var placementIdentity = map[string]bool{"projectId": true, "region": true, "network": true, "subnetwork": true, "codeName": true}

var placementBlock = mustPlacement(placementSchema)

func mustPlacement(b []byte) []placementValue {
	var doc struct {
		Required   []string                  `json:"required"`
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		panic(fmt.Sprintf("hflcommon/placement.schema.json: %v", err))
	}
	if len(doc.Required) != len(doc.Properties) {
		panic("hflcommon/placement.schema.json: required must list every property, in order")
	}
	var out []placementValue
	for _, n := range doc.Required {
		p, ok := doc.Properties[n]
		if !ok {
			panic(fmt.Sprintf("hflcommon/placement.schema.json: required %q has no property", n))
		}
		t, _ := p["type"].(string)
		d, _ := p["description"].(string)
		out = append(out, placementValue{Name: n, Type: t, Description: d, Schema: p})
	}
	return out
}

// placementSpecValue is the SpecValue of one placement value, with its
// default.
func placementSpecValue(p placementValue, def any) SpecValue {
	return SpecValue{Name: p.Name, Tier: TierPlacement, Type: p.Type, Default: def, Identity: placementIdentity[p.Name], Description: p.Description}
}

// placementValueNamed is the placement value called name; it panics when the
// block has none (a value gtfo relies on left the library).
func placementValueNamed(name string) placementValue {
	for _, p := range placementBlock {
		if p.Name == name {
			return p
		}
	}
	panic(fmt.Sprintf("hflcommon/placement.schema.json: no placement value %q", name))
}

// placementProperty returns a copy of a placement value's property schema,
// or nil when name is not in the block.
func placementProperty(name string) map[string]any {
	for _, p := range placementBlock {
		if p.Name == name {
			out := make(map[string]any, len(p.Schema))
			for k, v := range p.Schema {
				out[k] = v
			}
			return out
		}
	}
	return nil
}
