// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// Secrets are references only (BND-469 slice 3, negotiation point 6). A
// state's sensitive values are never read into an object, a value or a
// report. Where a Terraform argument is secret, the chart takes a
// reference to a Secret, rendered in the shape that kind's field takes, and
// only through an adapter listed here whose shape the kind's CRD confirms.
// A secret argument with no such adapter blocks the chart: a wrong
// reference shape can reach a cluster, a blocked conversion cannot.

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// secretAdapter is one provider field that takes a Secret reference.
type secretAdapter struct {
	tfType, attr string
	kind, field  string // spec.<field>.valueFrom.secretKeyRef
}

// secretAdapters are Config Connector's. ACK and ASO fields need their own,
// checked the same way, before their secrets convert.
var secretAdapters = []secretAdapter{
	{"google_sql_user", "password", "SQLUser", "password"},
	{"google_sql_database_instance", "root_password", "SQLInstance", "rootPassword"},
	{"google_secret_manager_secret_version", "secret_data", "SecretManagerSecretVersion", "secretData"},
}

// SpecSecret is a field of a resource that a secret value fills.
type SpecSecret struct {
	// Value is the chart value holding {secretRef: {name, key}}.
	Value string `json:"value"`
	// Field is the spec field that takes the reference.
	Field string `json:"field"`
}

// takesSecretKeyRef says the CRD's spec.<field> takes
// valueFrom.secretKeyRef {name, key}.
func takesSecretKeyRef(c *CRD, field string) bool {
	if c == nil || c.Spec == nil {
		return false
	}
	prop := func(s *Schema, name string) *Schema {
		if s == nil {
			return nil
		}
		return s.Properties[name]
	}
	ref := prop(prop(prop(c.Spec, field), "valueFrom"), "secretKeyRef")
	return prop(ref, "name") != nil && prop(ref, "key") != nil
}

// declareSecrets gives each secret argument of a chart's objects its
// reference value, and returns what blocks the chart.
func declareSecrets(spec *ChartSpec, k *KCC, members []*fleetMember) []string {
	var blocked []string
	seen := map[string]bool{}
	note := func(msg string) {
		if !seen[msg] {
			seen[msg] = true
			blocked = append(blocked, msg)
		}
	}
	for _, m := range members {
		sensitive := map[string]map[string]bool{}
		types := map[string]string{}
		for _, r := range m.inst.State.Instances() {
			sensitive[r.Address], types[r.Address] = r.Sensitive, r.Type
		}
		for _, o := range m.objs {
			for _, attr := range sortedKeys(sensitive[o.Source]) {
				tfType := types[o.Source]
				var ad *secretAdapter
				for i := range secretAdapters {
					if a := &secretAdapters[i]; a.tfType == tfType && a.attr == attr && a.kind == o.Kind {
						ad = a
					}
				}
				if ad == nil {
					// An attribute with no spec field is the cloud's to set
					// (a generated certificate): nothing is lost.
					if c := k.CRDs[o.Kind]; c != nil && c.Spec != nil {
						if _, s := specField(c.Spec.Properties, attr); s == nil {
							continue
						}
					}
					note(fmt.Sprintf("%s: the sensitive argument %s of %s has no checked secret adapter, so it cannot be carried: add the adapter, or manage this resource outside the chart", o.Source, attr, o.Kind))
					continue
				}
				if !takesSecretKeyRef(k.CRDs[o.Kind], ad.field) {
					note(fmt.Sprintf("%s: %s spec.%s does not take valueFrom.secretKeyRef in this Config Connector release", o.Source, o.Kind, ad.field))
					continue
				}
				r := specResource(spec, o)
				if r == nil || r.ForEach != "" {
					note(fmt.Sprintf("%s: the secret %s of a resource made once per element is not supported", o.Source, attr))
					continue
				}
				if hasSecret(r, ad.field) {
					continue
				}
				name := secretValueName(r.ID, ad.field)
				spec.Values = append(spec.Values, SpecValue{Name: name, Tier: TierInput, Type: "object", Secret: true, Uses: 1, Default: map[string]any{},
					Description: fmt.Sprintf("Reference to the Secret that holds %s of %s %s, as {secretRef: {name, key}}. Empty leaves the field unmanaged, as the import finds it; the Secret must be in the release's namespace.", ad.field, o.Kind, r.ID)})
				r.Secrets = append(r.Secrets, SpecSecret{Value: name, Field: ad.field})
				spec.Findings = append(spec.Findings, SpecFinding{Resource: r.ID, Reason: fmt.Sprintf("the state holds a secret %s that is not copied: create a Secret and set %s.secretRef to manage it", ad.field, name)})
			}
		}
	}
	sort.Strings(blocked)
	return blocked
}

func hasSecret(r *SpecRes, field string) bool {
	for _, s := range r.Secrets {
		if s.Field == field {
			return true
		}
	}
	return false
}

func secretValueName(id, field string) string {
	return lowerFirst(camel(strings.NewReplacer("-", "_", ".", "_").Replace(id))) + strings.ToUpper(field[:1]) + field[1:]
}

// specResource is the chart's resource that renders o: by resource ID, else
// by the Terraform block, else the only one of its kind.
func specResource(spec *ChartSpec, o *Object) *SpecRes {
	id := str(dig(o.Obj, "metadata", "annotations", AnnID))
	if id == "" {
		id = strings.ToLower(o.Kind) + "-" + o.Name()
	}
	addr := stripKeys(o.Source)
	var byKind, byAddr []*SpecRes
	for i := range spec.Resources {
		r := &spec.Resources[i]
		if r.Kind != o.Kind {
			continue
		}
		if r.ID == id {
			return r
		}
		byKind = append(byKind, r)
		if r.Address != "" && (addr == r.Address || strings.HasSuffix(addr, "."+r.Address)) {
			byAddr = append(byAddr, r)
		}
	}
	switch {
	case len(byAddr) == 1:
		return byAddr[0]
	case len(byKind) == 1:
		return byKind[0]
	}
	return nil
}

// secretLine matches the placeholder line a secret field marshals to.
var secretLine = regexp.MustCompile(`(?m)^( *)([A-Za-z]+): (HFLSECRET[0-9]+X)\n`)

// secretBlock is the field's template: absent until a reference is given.
func secretBlock(indent, field, root, value string) string {
	ref := root + "Values." + value
	return fmt.Sprintf("{{- with %s }}\n%s%s:\n%s  valueFrom:\n%s    secretKeyRef:\n%s      name: {{ .secretRef.name | toJson }}\n%s      key: {{ .secretRef.key | toJson }}\n{{- end }}\n",
		ref, indent, field, indent, indent, indent, indent)
}

// secretSchema is a secret value's schema: a reference, or nothing.
func secretSchema(description string) map[string]any {
	str := map[string]any{"type": "string", "minLength": 1}
	return map[string]any{"type": "object", "description": description, "additionalProperties": false,
		"properties": map[string]any{"secretRef": map[string]any{"type": "object", "additionalProperties": false,
			"required": []any{"name", "key"}, "properties": map[string]any{"name": str, "key": str}}}}
}
