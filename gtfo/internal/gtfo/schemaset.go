// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// The kinds that exist for each Terraform type (terraform-kinds.json, a pinned
// copy of krm-registry's) and the schemas of those kinds' CRDs
// (cmd/kindschemas). Both are embedded.

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"io"
	"regexp"
	"slices"
	"strings"
	"sync"

	"sigs.k8s.io/yaml"
)

//go:embed data/terraform-kinds.json.gz
var kindsData []byte

//go:embed data/schemas.json.gz
var schemasData []byte

// writable.json.gz: for each type of the aws, google and azurerm providers,
// the top-level attributes a configuration can set. The rest are computed.
//
//go:embed data/writable.json.gz
var writableData []byte

// KindRef is one kind that exists for a Terraform type. Field is set when the
// type is that field of the kind, not an object of its own.
type KindRef struct {
	Owner string `json:"owner"`
	Group string `json:"group"`
	Kind  string `json:"kind"`
	Field string `json:"field,omitempty"`
}

type kindMap struct {
	Types        map[string][]KindRef `json:"types"`
	ArmTypes     map[string][]KindRef `json:"armTypes"`
	NotResources []string             `json:"notResources"`
}

type kindSchema struct {
	Version string  `json:"version"`
	Spec    *Schema `json:"spec,omitempty"`
	// Status names the fields the cloud reports and nobody sets.
	Status []string `json:"status,omitempty"`
	// Adopt is the adoption-fields keys an ACK controller requires of this
	// kind, read from its source.
	Adopt []string `json:"adopt,omitempty"`
}

func gunzip(b []byte, v any) {
	z, err := gzip.NewReader(bytes.NewReader(b))
	if err == nil {
		err = json.NewDecoder(z).Decode(v)
	}
	if err != nil && err != io.EOF {
		panic("gtfo: embedded data: " + err.Error())
	}
}

var theKinds = sync.OnceValue(func() *kindMap {
	m := &kindMap{}
	gunzip(kindsData, m)
	return m
})

var theSchemas = sync.OnceValue(func() map[string]*kindSchema {
	m := map[string]*kindSchema{}
	gunzip(schemasData, &m)
	return m
})

var theWritable = sync.OnceValue(func() map[string][]string {
	m := map[string][]string{}
	gunzip(writableData, &m)
	return m
})

// Named says that a type has a "name" a configuration can set, so every
// state of one holds it.
func Named(tfType string) bool { return slices.Contains(theWritable()[tfType], "name") }

// computed says that a provider sets an attribute and a configuration cannot.
func computed(tfType, attr string) bool {
	writable := theWritable()[tfType]
	return len(writable) > 0 && !slices.Contains(writable, attr)
}

// Kinds lists the kinds that exist for a resource: by its Terraform type, or
// for an azapi resource by the ARM type it names.
func Kinds(tfType, armType string) []KindRef {
	if armType != "" {
		arm, _, _ := strings.Cut(armType, "@")
		return theKinds().ArmTypes[strings.ToLower(arm)]
	}
	return theKinds().Types[tfType]
}

// NotAResource says that a type stands for nothing in a cloud.
func NotAResource(tfType string) bool { return slices.Contains(theKinds().NotResources, tfType) }

// SchemaSet collects the schemas of the map's kinds from CRD files.
type SchemaSet struct {
	want map[string]bool
	have map[string]*kindSchema
}

// NewSchemaSet wants every kind the map names.
func NewSchemaSet() *SchemaSet {
	s := &SchemaSet{want: map[string]bool{}, have: map[string]*kindSchema{}}
	for _, t := range []map[string][]KindRef{theKinds().Types, theKinds().ArmTypes} {
		for _, refs := range t {
			for _, r := range refs {
				s.want[r.Group+"/"+r.Kind] = true
			}
		}
	}
	return s
}

// Count is how many wanted kinds have a schema.
func (s *SchemaSet) Count() (have, want int) { return len(s.have), len(s.want) }

// Write writes the set as JSON.
func (s *SchemaSet) Write(w io.Writer) error { return json.NewEncoder(w).Encode(s.have) }

var yamlDocs = regexp.MustCompile(`(?m)^---\s*$`)

// Add reads every CRD of a file.
func (s *SchemaSet) Add(file []byte) error {
	for _, doc := range yamlDocs.Split(string(file), -1) {
		if !strings.Contains(doc, "kind: CustomResourceDefinition") {
			continue
		}
		j, err := yaml.YAMLToJSON([]byte(doc))
		if err != nil {
			// A Helm template, not a CRD as applied.
			continue
		}
		var crd struct {
			Spec struct {
				Group string `json:"group"`
				Names struct {
					Kind string `json:"kind"`
				} `json:"names"`
				Versions []struct {
					Name    string `json:"name"`
					Served  bool   `json:"served"`
					Storage bool   `json:"storage"`
					Schema  struct {
						OpenAPIV3Schema *Schema `json:"openAPIV3Schema"`
					} `json:"schema"`
				} `json:"versions"`
			} `json:"spec"`
		}
		if err := json.Unmarshal(j, &crd); err != nil {
			return err
		}
		key := crd.Spec.Group + "/" + crd.Spec.Names.Kind
		if !s.want[key] {
			continue
		}
		// The newest served version that is not a storage-only or preview
		// one (ASO's storage versions are not for people to write).
		best := ""
		for _, v := range crd.Spec.Versions {
			if v.Served && !strings.Contains(v.Name, "storage") && !strings.Contains(v.Name, "preview") && v.Name > best {
				best = v.Name
			}
		}
		for _, v := range crd.Spec.Versions {
			root := v.Schema.OpenAPIV3Schema
			if v.Name != best || root == nil {
				continue
			}
			ks := &kindSchema{Version: v.Name, Spec: root.Properties["spec"]}
			if st := root.Properties["status"]; st != nil {
				ks.Status = sortedSchemaKeys(st.Properties)
			}
			s.have[key] = ks
		}
	}
	return nil
}

func sortedSchemaKeys(m map[string]*Schema) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// SetAdoption records the adoption-fields keys a kind's controller requires.
func (s *SchemaSet) SetAdoption(group, kind string, keys []string) {
	if ks := s.have[group+"/"+kind]; ks != nil {
		ks.Adopt = keys
	}
}
