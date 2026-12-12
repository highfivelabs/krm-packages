// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
	"github.com/zclconf/go-cty/cty"
	"sigs.k8s.io/yaml"
)

// FleetInstance is one state of a fleet: one instance of a root module.
type FleetInstance struct {
	// Name names the instance in reports and in its values file.
	Name      string
	StatePath string
	// Unit is the Terragrunt unit's path, when the instance is one.
	Unit string
	// Source and Ref are the root module's source (without its ref) and
	// ref, when the fleet manifest or a terragrunt.hcl beside the state
	// gives them.
	Source, Ref string
	// Environment and CodeName, when given, are the instance's own; the
	// codename is otherwise derived from its names.
	Environment, CodeName string
	State                 *State
	// Modules are the module calls' sources, from the
	// .terraform/modules/modules.json Terraform and OpenTofu keep beside
	// an initialized root module, by call key (vpc, vpc.subnets).
	Modules map[string]ModuleSource
}

// ModuleSource is where a module came from.
type ModuleSource struct{ Source, Ref string }

// fleetManifest is the --fleet file: every state of one root module, with
// what the states do not record.
type fleetManifest struct {
	Instances []struct {
		Name        string `json:"name"`
		State       string `json:"state"`
		Source      string `json:"source"`
		Ref         string `json:"ref"`
		Environment string `json:"environment"`
		CodeName    string `json:"codeName"`
	} `json:"instances"`
}

// ReadFleetManifest reads a fleet manifest and the states it names
// (relative to the manifest).
func ReadFleetManifest(path string) ([]*FleetInstance, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m fleetManifest
	if err := yaml.UnmarshalStrict(b, &m); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(m.Instances) == 0 {
		return nil, fmt.Errorf("%s: no instances", path)
	}
	var out []*FleetInstance
	for i, e := range m.Instances {
		if e.State == "" {
			return nil, fmt.Errorf("%s: instance %d has no state", path, i+1)
		}
		p := e.State
		if !filepath.IsAbs(p) {
			p = filepath.Join(filepath.Dir(path), p)
		}
		src, ref := splitSourceRef(e.Source, e.Ref)
		out = append(out, &FleetInstance{Name: e.Name, StatePath: p, Source: src, Ref: ref, Environment: e.Environment, CodeName: e.CodeName})
	}
	return out, loadFleet(out)
}

// FleetFromStates makes a fleet of state files, each named for its file
// (or its directory, for a terraform.tfstate), with its source and ref
// from a terragrunt.hcl beside it when there is one.
func FleetFromStates(paths []string) ([]*FleetInstance, error) {
	var out []*FleetInstance
	for _, p := range paths {
		out = append(out, &FleetInstance{StatePath: p})
	}
	return out, loadFleet(out)
}

func loadFleet(insts []*FleetInstance) error {
	names := map[string]int{}
	for _, in := range insts {
		st, err := ReadState(in.StatePath)
		if err != nil {
			return err
		}
		in.State = st
		if in.Name == "" {
			in.Name = instanceName(in.StatePath)
		}
		in.Name = sanitize(in.Name)
		names[in.Name]++
		if names[in.Name] > 1 {
			in.Name = fmt.Sprintf("%s-%d", in.Name, names[in.Name])
		}
		dir := filepath.Dir(in.StatePath)
		if in.Source == "" {
			if s, ok := terragruntSource(filepath.Join(dir, "terragrunt.hcl")); ok {
				in.Source, in.Ref = splitSourceRef(s, "")
			}
		}
		in.Modules = modulesJSON(filepath.Join(dir, ".terraform", "modules", "modules.json"))
	}
	return nil
}

// instanceName is a state file's name without its extensions, or its
// directory's for terraform.tfstate.
func instanceName(p string) string {
	base := filepath.Base(p)
	if i := strings.Index(base, "."); i > 0 {
		base = base[:i]
	}
	if base == "terraform" || base == "state" {
		return filepath.Base(filepath.Dir(p))
	}
	return base
}

// splitSourceRef splits a module source into the source without its ref
// and the ref (?ref=v1.2.0), unless the ref is given.
func splitSourceRef(source, ref string) (string, string) {
	i := strings.Index(source, "?")
	if i < 0 {
		return source, ref
	}
	q, err := url.ParseQuery(source[i+1:])
	if err != nil {
		return source, ref
	}
	if ref == "" {
		ref = q.Get("ref")
	}
	q.Del("ref")
	base := source[:i]
	if len(q) > 0 {
		base += "?" + q.Encode()
	}
	return base, ref
}

// terragruntSource reads terraform.source from a terragrunt.hcl when it is
// a literal (an expression is read by `gtfo estate`, not here).
func terragruntSource(path string) (string, bool) {
	src, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	f, d := hclsyntax.ParseConfig(src, path, hcl.InitialPos)
	if d.HasErrors() {
		return "", false
	}
	for _, b := range f.Body.(*hclsyntax.Body).Blocks {
		if b.Type != "terraform" {
			continue
		}
		a := b.Body.Attributes["source"]
		if a == nil {
			continue
		}
		v, d := a.Expr.Value(nil)
		if d.HasErrors() || !v.IsKnown() || v.IsNull() || v.Type() != cty.String {
			return "", false
		}
		return v.AsString(), true
	}
	return "", false
}

// modulesJSON reads the module manifest an initialized root module keeps.
func modulesJSON(path string) map[string]ModuleSource {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m struct {
		Modules []struct {
			Key, Source, Version string
		}
	}
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	out := map[string]ModuleSource{}
	for _, e := range m.Modules {
		if e.Key == "" {
			continue
		}
		src, ref := splitSourceRef(e.Source, e.Version)
		out[e.Key] = ModuleSource{Source: src, Ref: ref}
	}
	return out
}

// fleetTool is the tool every instance's state names, or "" when they
// differ (a fleet may mix Terraform and OpenTofu).
func fleetTool(insts []*FleetInstance, f func(*State) string) string {
	seen := map[string]bool{}
	for _, in := range insts {
		seen[f(in.State)] = true
	}
	if len(seen) != 1 {
		return ""
	}
	for k := range seen {
		return k
	}
	return ""
}

func sortedInstances(insts []*FleetInstance) []*FleetInstance {
	out := append([]*FleetInstance(nil), insts...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
