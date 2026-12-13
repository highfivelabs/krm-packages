// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/zclconf/go-cty/cty"
)

const RemoteStateMechanism = "terraform_remote_state"

type remoteRead struct {
	address, location string
	input, output     string
}

type rootConfig struct {
	kinds    []string
	backend  string
	reads    []remoteRead
	children []string
}

func rootFiles(dir string) []string {
	// OpenTofu gives a .tofu or .tofu.json file precedence over the
	// Terraform file with the same base name.
	tf, _ := filepath.Glob(filepath.Join(dir, "*.tf"))
	tfj, _ := filepath.Glob(filepath.Join(dir, "*.tf.json"))
	tofu, _ := filepath.Glob(filepath.Join(dir, "*.tofu"))
	tofuj, _ := filepath.Glob(filepath.Join(dir, "*.tofu.json"))
	files := append(tofu, tofuj...)
	shadowed := map[string]bool{}
	for _, path := range files {
		shadowed[configStem(path)] = true
	}
	for _, path := range append(tf, tfj...) {
		if !shadowed[configStem(path)] {
			files = append(files, path)
		}
	}
	slices.Sort(files)
	return files
}

func configStem(path string) string {
	path = strings.TrimSuffix(path, ".json")
	return strings.TrimSuffix(path, filepath.Ext(path))
}

func isRootFile(name string) bool {
	return strings.HasSuffix(name, ".tf") || strings.HasSuffix(name, ".tf.json") ||
		strings.HasSuffix(name, ".tofu") || strings.HasSuffix(name, ".tofu.json")
}

// readRootConfig reads just the backend and remote state references. In
// particular, it does not configure a backend, resolve credentials, or read
// state. Neither backend config nor evaluated values go into the map.
func readRootConfig(dir string) (rootConfig, error) {
	var out rootConfig
	parser := hclparse.NewParser()
	top := &hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
		{Type: "terraform"}, {Type: "locals"}, {Type: "module", LabelNames: []string{"name"}},
		{Type: "output", LabelNames: []string{"name"}}, {Type: "data", LabelNames: []string{"type", "name"}},
		{Type: "resource", LabelNames: []string{"type", "name"}},
	}}
	reads := map[string]remoteRead{}
	var blocks hcl.Blocks
	backends := 0
	for _, path := range rootFiles(dir) {
		parse := parser.ParseHCLFile
		if strings.HasSuffix(path, ".json") {
			parse = parser.ParseJSONFile
		}
		file, diags := parse(path)
		if diags.HasErrors() {
			return out, fmt.Errorf("%s", diags.Error())
		}
		content, _, diags := file.Body.PartialContent(top)
		if diags.HasErrors() {
			return out, fmt.Errorf("%s", diags.Error())
		}
		blocks = append(blocks, content.Blocks...)
	}
	// Resolve declarations before uses, which may appear in other files.
	for _, b := range blocks {
		switch b.Type {
		case "terraform":
			content, _, _ := b.Body.PartialContent(&hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
				{Type: "backend", LabelNames: []string{"name"}},
			}})
			for _, backend := range content.Blocks {
				backends++
				attrs, _ := backend.Body.JustAttributes()
				config := map[string]any{}
				for _, k := range sortedKeys(attrs) {
					v, d := attrs[k].Expr.Value(nil)
					if d.HasErrors() {
						config[k] = nil
					} else {
						config[k], _ = ctyToGo(v)
					}
				}
				out.backend = backendLocation(dir, backend.Labels[0], config, "default")
			}
		case "resource":
			out.kinds = appendUnique(out.kinds, b.Labels[0])
		case "module":
			src, _ := staticAttr(blockAttrs(b.Body, "source"), "source")
			if isLocalSource(src) {
				out.children = appendUnique(out.children, localSource(dir, src))
			}
		case "data":
			if b.Labels[0] != RemoteStateMechanism {
				continue
			}
			a := blockAttrs(b.Body, "backend", "workspace", "config")
			backend, _ := staticAttr(a, "backend")
			workspace, ok := staticAttr(a, "workspace")
			if a["workspace"] == nil {
				workspace, ok = "default", true
			}
			var config map[string]any
			if a["config"] == nil {
				config = map[string]any{}
			} else if v, d := a["config"].Expr.Value(nil); !d.HasErrors() {
				obj, _ := ctyToGo(v)
				config, _ = obj.(map[string]any)
			}
			var location string
			if ok && config != nil {
				location = backendLocation(dir, backend, config, workspace)
			}
			addr := "data." + RemoteStateMechanism + "." + b.Labels[1]
			reads[addr] = remoteRead{address: addr, location: location}
		}
	}
	if backends > 1 {
		out.backend = "" // The root has no unambiguous backend.
	}
	used := map[string]bool{}
	for _, b := range blocks {
		if b.Type == "terraform" {
			continue
		}
		attrs, _ := b.Body.JustAttributes()
		for _, k := range sortedKeys(attrs) {
			input := strings.Join(append([]string{b.Type}, b.Labels...), ".") + "." + k
			for _, tr := range attrs[k].Expr.Variables() {
				address, output := remoteTraversal(tr)
				if read, ok := reads[address]; ok {
					read.input, read.output = input, output
					used[address] = true
					if !slices.Contains(out.reads, read) {
						out.reads = append(out.reads, read)
					}
				}
			}
		}
	}
	for _, address := range sortedKeys(reads) {
		if !used[address] {
			out.reads = append(out.reads, reads[address])
		}
	}
	return out, nil
}

func blockAttrs(body hcl.Body, names ...string) hcl.Attributes {
	schema := &hcl.BodySchema{}
	for _, name := range names {
		schema.Attributes = append(schema.Attributes, hcl.AttributeSchema{Name: name})
	}
	content, _, _ := body.PartialContent(schema)
	return content.Attributes
}

func staticAttr(attrs hcl.Attributes, key string) (string, bool) {
	if a := attrs[key]; a != nil {
		v, d := a.Expr.Value(nil)
		if !d.HasErrors() && v.IsKnown() && !v.IsNull() && v.Type() == cty.String {
			return v.AsString(), true
		}
	}
	return "", false
}

func remoteTraversal(t hcl.Traversal) (address, output string) {
	if len(t) < 3 || t.RootName() != "data" {
		return "", ""
	}
	kind, k := t[1].(hcl.TraverseAttr)
	name, n := t[2].(hcl.TraverseAttr)
	if !k || !n || kind.Name != RemoteStateMechanism {
		return "", ""
	}
	address = "data." + kind.Name + "." + name.Name
	for i := 3; i+1 < len(t); i++ {
		if a, ok := t[i].(hcl.TraverseAttr); ok && a.Name == "outputs" {
			switch o := t[i+1].(type) {
			case hcl.TraverseAttr:
				return address, o.Name
			case hcl.TraverseIndex:
				if o.Key.Type() == cty.String {
					return address, o.Key.AsString()
				}
			}
		}
	}
	return address, ""
}

// backendLocation is a comparison key, never displayed. Compare the fields
// that locate a state, so defaults and authentication options do not affect
// identity. An unknown location cannot match any producer.
func backendLocation(dir, backend string, c map[string]any, workspace string) string {
	if workspace == "" {
		return ""
	}
	get := func(k string) string { v, _ := c[k].(string); return v }
	known := func(keys ...string) bool {
		for _, k := range keys {
			if v, present := c[k]; present && v == nil {
				return false
			}
		}
		return true
	}
	key := func(parts ...string) string {
		b, _ := json.Marshal(append([]string{backend, workspace}, parts...))
		return string(b)
	}
	switch backend {
	case "local":
		if !known("path", "workspace_dir") || workspace != "default" {
			return ""
		}
		p := orDefault(get("path"), "terraform.tfstate")
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p)
		}
		return key(filepath.Clean(p))
	case "s3":
		if get("bucket") == "" || get("key") == "" || !known("endpoint", "endpoints", "workspace_key_prefix") {
			return ""
		}
		endpoints, _ := c["endpoints"].(map[string]any)
		s3, _ := endpoints["s3"].(string)
		prefix := ""
		if workspace != "default" {
			prefix = orDefault(get("workspace_key_prefix"), "env:")
		}
		return key(get("bucket"), get("key"), orDefault(s3, get("endpoint")), prefix)
	case "gcs":
		if get("bucket") == "" || !known("prefix", "storage_custom_endpoint") {
			return ""
		}
		return key(get("bucket"), strings.Trim(get("prefix"), "/"), get("storage_custom_endpoint"))
	case "azurerm":
		if get("storage_account_name") == "" || get("container_name") == "" || get("key") == "" ||
			!known("environment", "metadata_host", "subscription_id", "resource_group_name") {
			return ""
		}
		return key(get("storage_account_name"), get("container_name"), get("key"), orDefault(get("environment"), "public"), get("metadata_host"))
	}
	return ""
}

func (m *StructureMap) readStateLinks(sources map[string]string) (map[string][]remoteRead, map[string]string, error) {
	reads := map[string][]remoteRead{}
	owners := map[string]string{}
	ambiguous := map[string]bool{}
	cache := map[string]rootConfig{}
	m.unitKinds = map[string][]string{}
	for _, rel := range sortedKeys(m.units) {
		u := m.units[rel]
		dir := unitModuleDir(u, sources)
		cfg, cached := cache[dir]
		if !cached && dir != "" {
			var err error
			cfg, err = readRootConfig(dir)
			if err != nil {
				return nil, nil, err
			}
			cache[dir] = cfg
		}
		location := cfg.backend
		if u.RemoteState != nil {
			location = backendLocation(u.Dir, u.RemoteState.Backend, u.RemoteState.Config, "default")
		}
		if location != "" {
			_, exists := owners[location]
			ambiguous[location] = ambiguous[location] || exists
			owners[location] = rel
		}
		reads[rel] = cfg.reads
		m.unitKinds[rel] = cfg.kinds
	}
	for location, isAmbiguous := range ambiguous {
		if isAmbiguous {
			delete(owners, location)
		}
	}
	return reads, owners, nil
}

func unitModuleDir(u *TGUnit, sources map[string]string) string {
	switch {
	case u.Source == "":
		return u.Dir
	case isLocalSource(u.Source):
		return localSource(u.Dir, u.Source)
	default:
		return mappedSource(u.Source, sources)
	}
}
