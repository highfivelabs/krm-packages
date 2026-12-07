// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"regexp"
	"sort"
	"strings"
)

// Telling a derived field from a value: a field is derived when one
// template over the other values (the placement block, the region's short
// name, the element's key, values already exposed) reproduces it in every
// instance. Each instance proposes a template by putting its own values'
// literals back (longest first, at word boundaries); a proposal is kept
// only if it renders every other instance's field exactly.

// Region short names, the usual naming helper: us-east4 is use4,
// europe-west1 is euw1, ap-southeast-2 (AWS) is apse2. The chart's helper
// template (_helpers.tpl) computes the same.
var (
	continentShort = map[string]string{
		"us": "us", "europe": "eu", "asia": "as", "australia": "au", "northamerica": "na",
		"southamerica": "sa", "me": "me", "africa": "af",
	}
	directionShort = map[string]string{
		"east": "e", "west": "w", "central": "c", "north": "n", "south": "s",
		"northeast": "ne", "northwest": "nw", "southeast": "se", "southwest": "sw",
	}
	regionTokenRE = regexp.MustCompile(`[a-z]+|[0-9]+`)
	regionShapeRE = regexp.MustCompile(`^[a-z]+-[a-z]+-?[0-9]+$`)
)

// RegionShort is a region's short name, or "" for a string that is not a
// region.
func RegionShort(region string) string {
	if !regionShapeRE.MatchString(region) {
		return ""
	}
	t := regionTokenRE.FindAllString(region, -1)
	if len(t) != 3 {
		return ""
	}
	c, d := t[0], t[1]
	if s, ok := continentShort[c]; ok {
		c = s
	}
	if s, ok := directionShort[d]; ok {
		d = s
	}
	return c + d + t[2]
}

// regionShortHelper is RegionShort as a Helm named template.
func regionShortHelper(chart string) string {
	var c, d []string
	for _, k := range sortedKeys(continentShort) {
		c = append(c, `"`+k+`" "`+continentShort[k]+`"`)
	}
	for _, k := range sortedKeys(directionShort) {
		d = append(d, `"`+k+`" "`+directionShort[k]+`"`)
	}
	return `{{/* The region's short name: us-east4 is use4 (offramp compose's RegionShort). */}}
{{- define "` + chart + `.regionShort" -}}
{{- $c := dict ` + strings.Join(c, " ") + ` -}}
{{- $d := dict ` + strings.Join(d, " ") + ` -}}
{{- $t := regexFindAll "[a-z]+|[0-9]+" (toString .) -1 -}}
{{- if and (regexMatch "^[a-z]+-[a-z]+-?[0-9]+$" (toString .)) (eq (len $t) 3) -}}
{{- printf "%s%s%s" (get $c (index $t 0) | default (index $t 0)) (get $d (index $t 1) | default (index $t 1)) (index $t 2) -}}
{{- end -}}
{{- end -}}
`
}

// source is one literal a template may refer to, in one instance.
type source struct {
	ref string // values.projectId, locals.regionShort, each.key
	lit string
	// scope limits where the literal counts (network names): nil is at
	// any word boundary.
	scope func(kind, path, before string, whole bool) bool
	min   int // the shortest literal that counts
}

// networkScope counts a network's or subnetwork's name as the whole value
// of its own name or a reference to it, or after networks/ (subnetworks/).
func networkScope(kind, field string) func(string, string, string, bool) bool {
	whole := wholeNetwork(kind, field)
	prefix := field + "s/"
	return func(k, path, before string, isWhole bool) bool {
		if isWhole && whole(k, path) {
			return true
		}
		return before == prefix || strings.HasSuffix(before, "/"+prefix)
	}
}

// namesScope counts the environment only in names and label values, as the
// one-state composer does.
func namesScope(_, path, _ string, _ bool) bool { return nameish(path) }

func nameish(path string) bool {
	return path == "metadata.name" || path == "spec.resourceID" || strings.HasPrefix(path, "metadata.labels.") || strings.HasSuffix(path, ".name") || strings.HasSuffix(path, "displayName")
}

// substitute puts sources' literals back into s, longest first.
func substitute(s, kind, path string, srcs []source) string {
	ord := append([]source(nil), srcs...)
	sort.SliceStable(ord, func(i, j int) bool { return len(ord[i].lit) > len(ord[j].lit) })
	var b strings.Builder
	i := 0
next:
	for i < len(s) {
		for _, src := range ord {
			n := len(src.lit)
			if n == 0 || n < src.min || !strings.HasPrefix(s[i:], src.lit) {
				continue
			}
			end := i + n
			if i > 0 && alnum(s[i-1]) || end < len(s) && alnum(s[end]) {
				continue
			}
			if src.scope != nil && !src.scope(kind, path, s[:i], i == 0 && end == len(s)) {
				continue
			}
			b.WriteString("${" + src.ref + "}")
			i = end
			continue next
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

var anyRefRE = regexp.MustCompile(`\$\{((?:values|locals|each)\.[A-Za-z0-9_]+)\}`)

// render fills a template from one instance's sources; ok is false when it
// names something the instance does not have.
func render(t string, srcs []source) (string, bool) {
	byRef := map[string]string{}
	for _, s := range srcs {
		byRef[s.ref] = s.lit
	}
	ok := true
	out := anyRefRE.ReplaceAllStringFunc(t, func(m string) string {
		v, has := byRef[m[2:len(m)-1]]
		if !has {
			ok = false
		}
		return v
	})
	return out, ok
}

// derive finds one template that every instance's value follows. vals[i]
// is instance i's value, srcs[i] its sources.
func derive(kind, path string, vals []string, srcs [][]source) (string, bool) {
	tried := map[string]bool{}
	for i, v := range vals {
		t := substitute(v, kind, path, srcs[i])
		if tried[t] || !strings.Contains(t, "${") {
			continue
		}
		tried[t] = true
		good := true
		for j, w := range vals {
			if r, ok := render(t, srcs[j]); !ok || r != w {
				good = false
				break
			}
		}
		if good {
			return t, true
		}
	}
	return "", false
}
