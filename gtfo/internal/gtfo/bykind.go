// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

// The converter for every type with a kind and no hand-written mapping: each
// configured attribute goes to the field of the kind's schema it is named for.
// A resource is carried only if the object fits the schema and nothing
// configured is left out; otherwise it is a gap that says what is missing.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// terraformArgs steer Terraform and say nothing about the cloud resource.
var terraformArgs = map[string]bool{
	"id": true, "arn": true, "tags_all": true, "timeouts": true, "self_link": true,
	"force_destroy": true, "skip_destroy": true, "force_delete": true, "force_detach_policies": true, "force_overwrite": true,
	"skip_final_snapshot": true, "apply_immediately": true, "revoke_rules_on_delete": true,
	"recovery_window_in_days": true, "deletion_window_in_days": true, "wait_for_capacity_timeout": true,
	"wait_for_steady_state": true, "wait_for_deployment": true, "deletion_policy": true,
	"name_prefix": true, "bucket_prefix": true, "identifier_prefix": true,
	"effective_labels": true, "terraform_labels": true, "effective_annotations": true,
}

// fold is a part of another resource's object, merged once that is made.
type fold struct {
	r    *TFResource
	refs []KindRef
}

func official(owner string) bool {
	return owner == "ack" || owner == "aso" || owner == "config-connector"
}

func flat(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// one is flat in the singular.
func one(s string) string {
	s = flat(s)
	switch {
	case strings.HasSuffix(s, "ies"):
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "sses"), strings.HasSuffix(s, "xes"):
		return s[:len(s)-2]
	case strings.HasSuffix(s, "s") && !strings.HasSuffix(s, "ss"):
		return s[:len(s)-1]
	}
	return s
}

// schemaOf is the schema of a kind: embedded, or Config Connector's own from
// the loaded CRDs.
func schemaOf(k *KCC, ref KindRef) *kindSchema {
	if s := theSchemas()[ref.Group+"/"+ref.Kind]; s != nil {
		return s
	}
	for _, set := range []map[string]*CRD{k.CRDs, k.Ext} {
		if c := set[ref.Kind]; c != nil && c.Group == ref.Group {
			return &kindSchema{Version: c.Version, Spec: c.Spec}
		}
	}
	return nil
}

// pick is the kind that is the resource: the one named as the type is, an
// official operator's before ours.
func pick(k *KCC, tfType string, refs []KindRef) (KindRef, *kindSchema) {
	_, name, _ := strings.Cut(tfType, "_")
	var best KindRef
	var schema *kindSchema
	score := -1
	for _, ref := range refs {
		if ref.Field != "" {
			continue
		}
		s := schemaOf(k, ref)
		if s == nil || s.Spec == nil {
			continue
		}
		n := 0
		if strings.HasSuffix(one(name), one(ref.Kind)) || strings.HasSuffix(one(ref.Kind), one(name)) {
			n += 2
		}
		if official(ref.Owner) {
			n++
		}
		if n > score {
			best, schema, score = ref, s, n
		}
	}
	return best, schema
}

type translation struct {
	tfType string
	// body says the attributes are an ARM body, which no provider computes.
	body     bool
	kind     string
	status   []string
	unmapped []string
}

func skipValue(v any) bool {
	return empty(v) || v == false || v == float64(0)
}

// names are the schema fields an attribute may be, best first.
func (t *translation) names(attr string) []string {
	n := one(attr)
	out := []string{n, n + "document"}
	switch {
	case attr == "name":
		out = append(out, one(t.kind)+"name", "azurename", "resourceid")
	case strings.HasSuffix(one(t.kind), one(strings.TrimSuffix(attr, "_name"))):
		out = append(out, "name", "azurename", "resourceid")
	case attr == "identifier":
		out = append(out, one(t.kind)+"identifier")
	case attr == "tags":
		out = append(out, "tagging")
	case attr == "region":
		out = append(out, "location")
	case strings.HasSuffix(attr, "_id"), strings.HasSuffix(attr, "_ids"):
		base := one(strings.TrimSuffix(strings.TrimSuffix(attr, "s"), "_id"))
		out = append(out, base+"ref")
	case strings.HasSuffix(attr, "_arn"):
		out = append(out, one(strings.TrimSuffix(attr, "_arn"))+"ref")
	default:
		out = append(out, n+"ref", n+"id", n+"arn")
	}
	return out
}

// object puts attrs into the fields of s, recording what has no field.
func (t *translation) object(attrs map[string]any, s *Schema, path string, skip map[string]bool) map[string]any {
	fields := map[string]string{}
	for name := range s.Properties {
		fields[one(name)] = name
	}
	out := map[string]any{}
	for _, attr := range sortedKeys(attrs) {
		v := attrs[attr]
		if skipValue(v) || terraformArgs[attr] || skip[attr] || path == "" && !t.body && computed(t.tfType, attr) {
			continue
		}
		field := ""
		for _, n := range t.names(attr) {
			if f, ok := fields[n]; ok {
				field = f
				break
			}
		}
		if field == "" {
			// What the cloud reports back is not configuration.
			if path == "" && slices.ContainsFunc(t.status, func(s string) bool { return one(s) == one(attr) }) {
				continue
			}
			t.unmapped = append(t.unmapped, path+attr)
			continue
		}
		if got, ok := t.value(v, s.Properties[field], path+attr+"."); ok {
			out[field] = got
		} else {
			t.unmapped = append(t.unmapped, path+attr)
		}
	}
	return out
}

// tagFields are the key and value fields of a tag: key and value, tagKey and
// tagValue.
func tagFields(s *Schema) (key, value string) {
	if s == nil || len(s.Properties) > 3 {
		return "", ""
	}
	for name := range s.Properties {
		switch n := flat(name); {
		case strings.HasSuffix(n, "key"):
			key = name
		case strings.HasSuffix(n, "value"):
			value = name
		}
	}
	if key == "" || value == "" {
		return "", ""
	}
	return key, value
}

func (t *translation) value(v any, s *Schema, path string) (any, bool) {
	if l, ok := v.([]any); ok && s.Type != "array" && s.Type != "string" {
		if len(l) != 1 {
			return nil, false
		}
		v = l[0]
	}
	switch s.Type {
	case "string":
		switch x := v.(type) {
		case string:
			return x, true
		case float64, bool:
			return fmt.Sprint(x), true
		}
		b, err := json.Marshal(v)
		return string(b), err == nil
	case "integer", "number":
		switch x := v.(type) {
		case float64:
			return x, true
		case string:
			f, err := strconv.ParseFloat(x, 64)
			return f, err == nil
		}
		return nil, false
	case "boolean":
		b, ok := v.(bool)
		return b, ok
	case "array":
		if s.Items == nil {
			return v, true
		}
		l, ok := v.([]any)
		if m, is := v.(map[string]any); is {
			if key, value := tagFields(s.Items); key != "" {
				for _, k := range sortedKeys(m) {
					l = append(l, map[string]any{key: k, value: m[k]})
				}
				ok = true
			}
		}
		if !ok {
			l = []any{v}
		}
		var out []any
		for _, i := range l {
			got, ok := t.value(i, s.Items, path)
			if !ok {
				return nil, false
			}
			out = append(out, got)
		}
		return out, true
	}
	// An object, or a field with no type of its own.
	if str, ok := v.(string); ok && s.Properties["external"] != nil {
		return map[string]any{"external": str}, true
	}
	m, ok := v.(map[string]any)
	// A tag map for a field that wraps the list: tagging: {tagSet: [...]}.
	if ok && len(s.Properties) == 1 {
		for name, p := range s.Properties {
			if key, _ := tagFields(p.Items); key != "" && m[name] == nil {
				got, ok := t.value(m, p, path)
				return map[string]any{name: got}, ok
			}
		}
	}
	switch {
	case len(s.Properties) > 0:
		if !ok {
			return nil, false
		}
		got := t.object(m, s, path, nil)
		for _, req := range s.Required {
			if got[req] == nil {
				return nil, false
			}
		}
		return got, true
	case s.Type == "object" && !ok:
		return nil, false
	}
	return v, true
}

func gapOf(r *TFResource, format string, a ...any) []Finding {
	return []Finding{{r.Address, r.Type, "gap", fmt.Sprintf(format, a...)}}
}

// byKind converts a resource that has a kind and no mapping of its own. ok is
// false when no kind exists for it, which is the extensions' gap and not the
// converter's.
func byKind(r *TFResource, k *KCC) (objs []*Object, findings []Finding, folded *fold, ok bool) {
	arm := ""
	if r.Type == "azapi_resource" {
		arm = str(r.Attrs["type"])
	}
	refs := Kinds(r.Type, arm)
	if len(refs) == 0 {
		return nil, nil, nil, false
	}
	ref, ks := pick(k, r.Type, refs)
	if ks == nil {
		if slices.ContainsFunc(refs, func(x KindRef) bool { return x.Field != "" }) {
			return nil, nil, &fold{r, refs}, true
		}
		return nil, gapOf(r, "%s %s exists and gtfo has no schema for it", refs[0].Owner, refs[0].Kind), nil, true
	}
	attrs := map[string]any{}
	for key, v := range r.Attrs {
		attrs[key] = v
	}
	skip := map[string]bool{}
	if arm != "" {
		// azapi's body is the ARM resource, which is what ASO's spec spells.
		body, _ := attrs["body"].(map[string]any)
		for key, v := range body {
			if p, ok := v.(map[string]any); ok && key == "properties" {
				for pk, pv := range p {
					attrs[pk] = pv
				}
				continue
			}
			attrs[key] = v
		}
		for _, key := range []string{"body", "type", "parent_id", "response_export_values", "schema_validation_enabled", "locks", "retry", "ignore_missing_property", "ignore_casing", "output"} {
			delete(attrs, key)
		}
	}
	t := &translation{tfType: r.Type, kind: ref.Kind, status: ks.Status, body: arm != ""}
	spec := map[string]any{}
	ann := map[string]any{}
	id := str(r.Attrs["id"])
	name := str(r.Attrs["name"])
	if name == "" {
		_, last, _ := strings.Cut(r.Type, "_")
		parts := strings.Split(last, "_")
		for _, a := range []string{last, parts[len(parts)-1], last + "_name", parts[len(parts)-1] + "_name", "identifier"} {
			if name = str(r.Attrs[a]); name != "" {
				break
			}
		}
	}
	props := ks.Spec.Properties
	aws := strings.HasSuffix(ref.Group, ".k8s.aws") || strings.HasSuffix(ref.Group, ".aws.hfl.dev")
	if all, ok := attrs["tags_all"].(map[string]any); ok && aws && len(all) > 0 {
		attrs["tags"] = all
	}
	azure := strings.HasSuffix(ref.Group, ".azure.com") || strings.HasSuffix(ref.Group, ".azure.hfl.dev")
	if region := str(r.Attrs["region"]); aws && region != "" && props["region"] == nil {
		ann[AnnACKRegion] = region
		skip["region"] = true
	}
	if project := str(r.Attrs["project"]); project != "" && props["projectRef"] == nil && (strings.HasSuffix(ref.Group, ".gcp.hfl.dev") || strings.HasSuffix(ref.Group, ".cnrm.cloud.google.com")) {
		ann["cnrm.cloud.google.com/project-id"] = project
		skip["project"] = true
	}
	subscription := ""
	if azure {
		subscription = subscriptionOf(id)
		parent := str(r.Attrs["parent_id"])
		if rg := str(r.Attrs["resource_group_name"]); rg != "" && props["owner"] != nil {
			spec["owner"] = map[string]any{"name": sanitize(rg)}
			skip["resource_group_name"] = true
		} else if parent != "" && props["owner"] != nil {
			spec["owner"] = map[string]any{"armId": parent}
		}
	}
	for key, v := range t.object(attrs, ks.Spec, "", skip) {
		spec[key] = v
	}
	if azure && props["azureName"] != nil && spec["azureName"] == nil && name != "" {
		spec["azureName"] = name
	}
	var missing []string
	for _, req := range ks.Spec.Required {
		if spec[req] == nil {
			missing = append(missing, req)
		}
	}
	adoptable := true
	switch {
	case isACK(ref.Group):
		var fields map[string]string
		if fields, adoptable = ackAdoption(ref, ks, r.Attrs, name, id); adoptable {
			b, _ := json.Marshal(fields)
			ann[AnnACKAdoptionPolicy], ann[AnnACKAdoptionFields] = "adopt", string(b)
		}
	case strings.HasSuffix(ref.Group, ".hfl.dev") && !strings.HasSuffix(ref.Group, ".gcp.hfl.dev") && !isASO(ref.Group) && id != "":
		ann[AnnRESTAdoptID] = id
	case strings.HasSuffix(ref.Group, ".azure.hfl.dev") && id != "":
		ann[AnnRESTAdoptID] = id
	}
	if azure && subscription != "" {
		ann[AnnAzureSubscription] = subscription
	}
	if name == "" {
		name = r.Address
	}
	o := &Object{
		Source: r.Address, Call: r.Call, TFType: r.Type, Kind: ref.Kind, Deps: r.Deps,
		Obj: map[string]any{
			"apiVersion": ref.Group + "/" + ks.Version,
			"kind":       ref.Kind,
			"metadata":   map[string]any{"name": sanitize(name), "annotations": ann},
			"spec":       spec,
		},
	}
	slices.Sort(t.unmapped)
	// A type that is also a field of another kind goes there when its own
	// kind cannot hold it.
	if len(missing)+len(t.unmapped) > 0 && slices.ContainsFunc(refs, func(x KindRef) bool { return strings.HasPrefix(x.Field, "spec.") }) {
		return nil, nil, &fold{r, refs}, true
	}
	switch {
	case !adoptable:
		return nil, gapOf(r, "%s: the state does not hold what ACK adopts one by%s", ref.Kind, alsoLeft(t.unmapped)), nil, true
	case len(missing) > 0:
		return nil, gapOf(r, "%s: required %s not set from %s", ref.Kind, strings.Join(missing, ", "), left(t.unmapped)), nil, true
	case len(t.unmapped) > 0:
		findings = gapOf(r, "%s: not carried: %s", ref.Kind, left(t.unmapped))
	}
	return []*Object{o}, findings, nil, true
}

func left(names []string) string {
	if len(names) == 0 {
		return "the resource"
	}
	if len(names) > 6 {
		return strings.Join(names[:6], ", ") + fmt.Sprintf(" and %d more", len(names)-6)
	}
	return strings.Join(names, ", ")
}

// ackAdoption is what ACK and ack-extensions adopt a resource by: Cloud
// Control's primary identifier for its kinds, the ID for ack-extensions'
// others, and for ACK's the keys its controller requires (ks.Adopt): often the
// name, for some the ARN (an IAM Policy, an SNS Topic) or an ID the kind
// spells its own way (allocationID).
func ackAdoption(ref KindRef, ks *kindSchema, attrs map[string]any, name, id string) (map[string]string, bool) {
	switch {
	case strings.HasSuffix(ref.Group, ".cloudcontrol.aws.hfl.dev"):
		return map[string]string{"identifier": id}, id != ""
	case strings.HasSuffix(ref.Group, ".aws.hfl.dev"):
		return map[string]string{"id": id}, id != ""
	}
	out := map[string]string{}
	for _, key := range ks.Adopt {
		v := ""
		switch {
		case key == "name":
			v = name
		case key == "arn" || key == "id":
			v = str(attrs[key])
		default:
			v = str(attrs[attrName(key)])
			// A kind's one identifier that is an ID or a URL (a queue's) is
			// the resource's own.
			if v == "" && len(ks.Adopt) == 1 && (strings.HasSuffix(key, "ID") || strings.HasSuffix(key, "URL")) {
				v = id
			}
		}
		if v == "" && key == "id" {
			v = id
		}
		if v == "" {
			return nil, false
		}
		out[key] = v
	}
	return out, len(out) > 0
}

var camelBreak = regexp.MustCompile(`([a-z0-9])([A-Z])`)

// attrName is a field's name as Terraform spells it, initialisms whole: allocationID is
// allocation_id.
func attrName(s string) string {
	return strings.ToLower(camelBreak.ReplaceAllString(s, "${1}_${2}"))
}

func alsoLeft(unmapped []string) string {
	if len(unmapped) == 0 {
		return ""
	}
	return "; also not carried: " + left(unmapped)
}

// applyFolds merges each fold into the object of the resource it is part of: the
// object of the parent kind whose resource ID or name one of the part's
// attributes holds.
func applyFolds(k *KCC, folds []*fold, all []*TFResource, objs []*Object) []Finding {
	bySource := map[string]*TFResource{}
	for _, r := range all {
		bySource[r.Address] = r
	}
	var out []Finding
	for _, f := range folds {
		done := false
		why := ""
		for _, ref := range f.refs {
			path, ok := strings.CutPrefix(ref.Field, "spec.")
			ks := schemaOf(k, ref)
			if !ok || ks == nil || ks.Spec == nil {
				continue
			}
			parent, link := parentOf(f.r, ref, bySource, objs)
			if parent == nil {
				why = fmt.Sprintf("it is %s of a %s that gtfo did not make, or that is not in the state", ref.Field, ref.Kind)
				continue
			}
			var s *Schema
			for name, p := range ks.Spec.Properties {
				if one(name) == one(path) || one(name) == one(strings.TrimSuffix(path, "Configuration")) {
					path, s = name, p
				}
			}
			if s == nil {
				continue
			}
			t := &translation{tfType: f.r.Type, kind: ref.Kind}
			attrs := map[string]any{}
			for key, v := range f.r.Attrs {
				if key != link && !skipValue(v) && !terraformArgs[key] && key != "region" && !computed(f.r.Type, key) {
					attrs[key] = v
				}
			}
			var value any
			ok = false
			// The part is the field's one value, or the field's own fields.
			whole := ""
			for key := range attrs {
				if len(attrs) == 1 && (s.Properties == nil || one(strings.TrimSuffix(key, "_configuration")) == one(path)) {
					whole = key
				}
			}
			if whole != "" {
				value, ok = t.value(attrs[whole], s, whole+".")
			} else if s.Type == "array" && s.Items != nil {
				var item any
				if item, ok = t.value(attrs, s.Items, ""); ok {
					have, _ := dig(parent.Obj, "spec", path).([]any)
					value = append(have, item)
				}
			} else {
				value, ok = t.value(attrs, s, "")
			}
			if !ok || len(t.unmapped) > 0 {
				why = fmt.Sprintf("%s %s: not carried: %s", ref.Kind, ref.Field, left(t.unmapped))
				continue
			}
			parent.Obj["spec"].(map[string]any)[path] = value
			addDeps(parent, f.r.Deps)
			parent.Folded = append(parent.Folded, f.r.Address)
			done = true
			break
		}
		if !done {
			if why == "" {
				why = fmt.Sprintf("it is part of a %s and gtfo cannot place it", f.refs[0].Kind)
			}
			out = append(out, gapOf(f.r, "%s", why)...)
		}
	}
	return out
}

// addDeps gives an object what a part folded into it depends on.
func addDeps(o *Object, deps []string) {
	out := slices.Clone(o.Deps)
	for _, d := range deps {
		if d != o.Source && !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	o.Deps = out
}

// parentOf is the object a part belongs to, and the attribute that says so:
// one named for the parent (role, bucket, vpc_id, network_acl_id,
// function_name) holding its ID, name or ARN. Two parents that differ by ID or
// ARN are none; ones that share both cannot be told apart by what a part holds,
// and the first is taken.
func parentOf(part *TFResource, ref KindRef, bySource map[string]*TFResource, objs []*Object) (*Object, string) {
	kind := ref.Kind
	var found *Object
	link := ""
	for _, o := range objs {
		p := bySource[o.Source]
		if o.Kind != kind || p == nil || !strings.HasPrefix(str(o.Obj["apiVersion"]), ref.Group+"/") {
			continue
		}
		_, parentType, _ := strings.Cut(p.Type, "_")
		for _, key := range sortedKeys(part.Attrs) {
			stem := key
			for _, suffix := range []string{"_id", "_arn", "_name"} {
				stem = strings.TrimSuffix(stem, suffix)
			}
			if !strings.HasSuffix(flat(kind), flat(stem)) && !strings.HasSuffix(flat(parentType), flat(stem)) {
				continue
			}
			v := str(part.Attrs[key])
			if v != "" && (v == str(p.Attrs["id"]) || v == str(p.Attrs["name"]) || v == str(p.Attrs["arn"])) {
				if found == nil {
					found, link = o, key
				} else if first := bySource[found.Source]; str(first.Attrs["id"]) != str(p.Attrs["id"]) || str(first.Attrs["arn"]) != str(p.Attrs["arn"]) {
					return nil, ""
				}
			}
		}
	}
	return found, link
}
