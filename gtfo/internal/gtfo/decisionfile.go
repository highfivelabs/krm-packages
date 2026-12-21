// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"bytes"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	decisionFilename   = ".gtfo.yaml"
	legacyFilename     = ".gtfo" // rejected, so its decisions are never silently ignored
	decisionAPIVersion = "gtfo.highfivelabs.dev/v1"
	decisionKind       = "Decisions"
)

// DecisionFile is v1 of the local authoring format. Stack, Package and Component
// choices use the import bundle's identities. The bundle has its own apiVersion.
type DecisionFile struct {
	APIVersion  string                      `yaml:"apiVersion,omitempty"`
	Kind        string                      `yaml:"kind,omitempty"`
	Include     []string                    `yaml:"include,omitempty"`
	Stack       *StackDecision              `yaml:"stack,omitempty"`
	Stacks      []*StackDecision            `yaml:"stacks,omitempty"`
	Component   string                      `yaml:"component,omitempty"`
	ComponentID string                      `yaml:"componentId,omitempty"`
	Package     PackageDecision             `yaml:"package,omitempty"`
	Status      string                      `yaml:"status,omitempty"`
	Team        string                      `yaml:"team,omitempty"`
	Environment string                      `yaml:"environment,omitempty"`
	NamePrefix  string                      `yaml:"namePrefix,omitempty"`
	Owners      []string                    `yaml:"owners,omitempty"`
	Evidence    DecisionEvidence            `yaml:"evidence,omitempty"`
	StateOwners []string                    `yaml:"stateOwners,omitempty"`
	Bindings    map[string]DecisionBinding  `yaml:"bindings,omitempty"`
	Objects     map[string][]DecisionTarget `yaml:"objects,omitempty"`
	Rules       []DecisionRule              `yaml:"rules,omitempty"`
	SourcePins  map[string]string           `yaml:"sourcePins,omitempty"`
	Pending     map[string][]string         `yaml:"pending,omitempty"`
}

type StackDecision struct {
	Template    string            `yaml:"template,omitempty"`
	Instance    string            `yaml:"instance,omitempty"`
	Environment string            `yaml:"environment,omitempty"`
	Team        string            `yaml:"team,omitempty"`
	Include     []string          `yaml:"include,omitempty"`
	Components  map[string]string `yaml:"components,omitempty"`
}

type PackageDecision struct {
	Name    string `yaml:"name,omitempty"`
	Chart   string `yaml:"chart,omitempty"`
	Version string `yaml:"version,omitempty"`
}

type DecisionEvidence struct {
	Manifest string `yaml:"manifest,omitempty"`
	Digest   string `yaml:"digest,omitempty"`
	Receipt  string `yaml:"receipt,omitempty"`
}

type DecisionBinding struct {
	Value string `yaml:"value"`
	Mode  string `yaml:"mode,omitempty"`
	Field string `yaml:"field,omitempty"`
}

type DecisionTarget struct {
	Group     string `yaml:"group,omitempty"`
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name,omitempty"`
	Namespace string `yaml:"namespace,omitempty"`
}

type DecisionRule struct {
	Address  string         `yaml:"address"`
	Block    string         `yaml:"block,omitempty"`
	Identity []string       `yaml:"identity"`
	Target   DecisionTarget `yaml:"target"`
	Name     struct {
		Prefix string `yaml:"prefix"`
		From   string `yaml:"from"`
	} `yaml:"name"`
}

func parseDecisionFile(b []byte, root bool) (DecisionFile, error) {
	var f DecisionFile
	// Read the version before the other fields: a later version may have
	// fields this build does not know. The strict decode reports bad YAML.
	var head struct {
		APIVersion string `yaml:"apiVersion"`
		Kind       string `yaml:"kind"`
	}
	if yaml.Unmarshal(b, &head) == nil {
		switch {
		case head.APIVersion == "" && head.Kind == "":
			if root {
				return f, fmt.Errorf("apiVersion: %s and kind: %s are required at the root", decisionAPIVersion, decisionKind)
			}
		case head.APIVersion != decisionAPIVersion:
			return f, fmt.Errorf("unsupported apiVersion %q: this gtfo reads %s", head.APIVersion, decisionAPIVersion)
		case head.Kind != decisionKind:
			return f, fmt.Errorf("unsupported kind %q: expected %s", head.Kind, decisionKind)
		}
	}
	dec := yaml.NewDecoder(bytes.NewReader(b))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil {
		return f, fmt.Errorf("invalid .gtfo.yaml fields: %w", err)
	}
	if err := dec.Decode(new(yaml.Node)); err != io.EOF {
		return f, fmt.Errorf("expected one YAML document")
	}
	if f.Stack != nil && f.Stacks != nil {
		return f, fmt.Errorf("use either stack or stacks")
	}
	for _, s := range f.Stacks {
		if s == nil || s.Instance == "" || len(s.Include) == 0 && len(s.Components) == 0 {
			return f, fmt.Errorf("each stacks entry needs an instance and a subset (include or components)")
		}
	}
	switch f.Status {
	case "", "draft", "proved", "cut-over":
	default:
		return f, fmt.Errorf("unknown status %q", f.Status)
	}
	for _, k := range sortedKeys(f.Bindings) {
		b := f.Bindings[k]
		switch b.Mode {
		case "", "direct", "capturedInput", "capturedField", "secretRef", "splitObjects":
		default:
			return f, fmt.Errorf("bindings[%q]: unknown mode %q", k, b.Mode)
		}
		if k == "" || b.Value == "" || (b.Mode == "capturedField") != (b.Field != "") {
			return f, fmt.Errorf("bindings[%q]: give a value and use field with capturedField", k)
		}
	}
	targets := map[DecisionTarget]bool{}
	for _, addr := range sortedKeys(f.Objects) {
		if addr == "" || len(f.Objects[addr]) == 0 {
			return f, fmt.Errorf("objects[%q]: give an address and at least one target", addr)
		}
		for _, target := range f.Objects[addr] {
			if target.Kind == "" || target.Name == "" || targets[target] {
				return f, fmt.Errorf("objects[%q]: invalid or duplicate target %+v", addr, target)
			}
			targets[target] = true
		}
	}
	rules := map[[2]string]bool{}
	for _, rule := range f.Rules {
		key := [2]string{rule.Address, rule.Block}
		if rules[key] {
			return f, fmt.Errorf("overlapping rules for %q block %q", rule.Address, rule.Block)
		}
		rules[key] = true
		if rule.Address == "" || rule.Target.Kind == "" || len(rule.Identity) == 0 ||
			rule.Name.Prefix == "" || rule.Name.From != "identityHash" {
			return f, fmt.Errorf("invalid rule for %q block %q", rule.Address, rule.Block)
		}
	}
	for _, source := range sortedKeys(f.SourcePins) {
		if !strings.Contains(source, "@") || !gitSHA.MatchString(f.SourcePins[source]) {
			return f, fmt.Errorf("sourcePins[%q]: expected a source@ref and a full lowercase Git commit", source)
		}
	}
	return f, nil
}

var gitSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)

func decisionPath(p string) bool {
	return p != "" && p == path.Clean(p) && !strings.HasPrefix(p, "/") &&
		p != ".." && !strings.HasPrefix(p, "../") && !strings.ContainsAny(p, "\\:\r\n\t\x00")
}
