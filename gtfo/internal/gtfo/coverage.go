// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// What the coverage benchmark (internal/coverage) asks of the converter.

// The classes a resource instance ends in.
const (
	ClassConverted     = "converted"
	ClassGap           = "gap"
	ClassRefused       = "refused"
	ClassTerraformOnly = "terraform-only"
	ClassInCluster     = "in-cluster"
)

// Outcome is what a conversion did with one resource instance.
type Outcome struct {
	Address  string `json:"address"`
	Type     string `json:"type"`
	Provider string `json:"provider"`
	Class    string `json:"class"`
	Reason   string `json:"reason,omitempty"`
}

// Outcomes classes every managed resource instance of a state by what
// ConvertState did with it. An instance with no gap and no refusal is
// converted, one folded into another resource's object included.
func Outcomes(st *State, res *Result) []Outcome {
	found := map[string]Finding{}
	for _, f := range res.Findings {
		switch f.Class {
		case ClassGap, ClassRefused, ClassTerraformOnly, ClassInCluster:
			found[f.Source] = f
		}
	}
	made := map[string]bool{}
	for _, o := range res.Objects {
		made[o.Source] = true
	}
	var out []Outcome
	for _, r := range st.Instances() {
		if r.Mode != "managed" {
			continue
		}
		o := Outcome{Address: r.Address, Type: r.Type, Provider: ProviderName(r.Provider), Class: ClassConverted}
		// A resource that made an object and left part of itself out is a
		// gap all the same: the estate does not carry over whole.
		if f, ok := found[r.Address]; ok && (f.Class != ClassTerraformOnly || !made[r.Address]) {
			o.Class, o.Reason = f.Class, f.Reason
		}
		out = append(out, o)
	}
	return out
}

// HasMapping reports whether the converter maps a resource type of a
// provider at all, whatever one resource's values make of it. k is read for
// the google providers alone. It answers for the providers types.json lists;
// azurerm and kubernetes have no converter (a test holds that), and azapi's
// resources are told apart by their ARM type, not by this one.
func HasMapping(k *KCC, provider, typ string) bool {
	switch provider {
	case "aws":
		_, ok := awsConverters[typ]
		return ok
	case "github":
		_, ok := githubConverters[typ]
		return ok
	case "google", "google-beta":
		st := &State{Version: 4, Resources: []StateResource{{
			Mode: "managed", Type: typ, Name: "this", Provider: `provider["registry.opentofu.org/hashicorp/google"]`,
			Instances: []StateInstance{{Attributes: map[string]any{"name": "x", "project": "p", "role": "roles/viewer", "member": "user:a@example.com"}}},
		}}}
		res := ConvertState(st, k, Options{DeletionPolicy: "abandon"})
		return len(res.Objects) > 0
	}
	return false
}
