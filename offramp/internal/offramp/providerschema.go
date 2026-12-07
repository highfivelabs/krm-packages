// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
)

// ProviderSchema holds what `terraform providers schema -json` (or
// `tofu providers schema -json`, the same format) says about each
// resource type's top-level attributes: which the provider computes.
type ProviderSchema struct {
	types map[string]map[string]SchemaAttr
}

// SchemaAttr is one attribute's flags.
type SchemaAttr struct {
	Required bool `json:"required"`
	Optional bool `json:"optional"`
	Computed bool `json:"computed"`
}

// ComputedOnly is an attribute only the provider sets (an id, a self
// link, an etag): never a value.
func (a SchemaAttr) ComputedOnly() bool { return a.Computed && !a.Optional && !a.Required }

// ProviderFills is an attribute the module may set and the provider fills
// when it does not (a CIDR range, a version): the state cannot say which.
func (a SchemaAttr) ProviderFills() bool { return a.Computed && a.Optional }

// LoadProviderSchema reads provider schema files; the first to describe a
// resource type wins.
func LoadProviderSchema(paths []string) (*ProviderSchema, error) {
	ps := &ProviderSchema{types: map[string]map[string]SchemaAttr{}}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var doc struct {
			FormatVersion   string `json:"format_version"`
			ProviderSchemas map[string]struct {
				ResourceSchemas map[string]struct {
					Block struct {
						Attributes map[string]SchemaAttr `json:"attributes"`
					} `json:"block"`
				} `json:"resource_schemas"`
			} `json:"provider_schemas"`
		}
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if doc.FormatVersion == "" || len(doc.ProviderSchemas) == 0 {
			return nil, fmt.Errorf("%s: not `terraform providers schema -json` (or `tofu providers schema -json`) output", p)
		}
		for _, prov := range sortedKeys(doc.ProviderSchemas) {
			for t, rs := range doc.ProviderSchemas[prov].ResourceSchemas {
				if _, ok := ps.types[t]; !ok {
					ps.types[t] = rs.Block.Attributes
				}
			}
		}
	}
	return ps, nil
}

// Attr gives a type's attribute, when the schema has it.
func (p *ProviderSchema) Attr(tfType, attr string) (SchemaAttr, bool) {
	if p == nil {
		return SchemaAttr{}, false
	}
	a, ok := p.types[tfType][attr]
	return a, ok
}

// Knows says the schema describes the type.
func (p *ProviderSchema) Knows(tfType string) bool {
	if p == nil {
		return false
	}
	_, ok := p.types[tfType]
	return ok
}

// ComputedOnly lists a type's computed-only attributes that hold a value
// in attrs.
func (p *ProviderSchema) ComputedOnly(tfType string, attrs map[string]any) []string {
	if p == nil {
		return nil
	}
	var out []string
	for a, f := range p.types[tfType] {
		if f.ComputedOnly() && !empty(attrs[a]) {
			out = append(out, a)
		}
	}
	sort.Strings(out)
	return out
}

// snake turns a spec field's name into the Terraform attribute's:
// ipCidrRange is ip_cidr_range.
func snake(s string) string {
	var b strings.Builder
	for i, c := range s {
		if c >= 'A' && c <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(c + 'a' - 'A')
			continue
		}
		b.WriteRune(c)
	}
	return b.String()
}
