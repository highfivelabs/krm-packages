// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"strings"
	"unicode"
)

// idAnnotation names an object of a Package that is no chart. Bundt refuses a
// plan where two of its objects are of one kind and one has no id, and gives the
// objects of a chart theirs itself.
const idAnnotation = "hfl.dev/id"

func idOf(o doc) string { return str(dig(o, "metadata", "annotations", idAnnotation)) }

// nameless are the objects that need an id and have none, by their place in the
// list, each with the id Bundt would write: its kind and name, and what else it
// takes to tell it from the others.
func nameless(objects []doc) map[int]string {
	forms := []func(doc) string{
		func(o doc) string { return keyOf(str(o["kind"])) + "/" + nameOf(o) },
		func(o doc) string {
			group, _, _ := strings.Cut(str(o["apiVersion"]), "/")
			return group + "/" + keyOf(str(o["kind"])) + "/" + nameOf(o)
		},
		func(o doc) string {
			return namespaceOf(o) + "/" + str(o["apiVersion"]) + "/" + keyOf(str(o["kind"])) + "/" + nameOf(o)
		},
	}
	// Bundt counts neither a hook of Helm nor a CRD, and a hook of Argo CD is left out.
	counted := func(o doc) bool {
		return hookOf(o) == "" && dig(o, "metadata", "annotations", "helm.sh/hook") == nil && str(o["kind"]) != "CustomResourceDefinition"
	}
	kinds, taken := map[string]int{}, map[string]int{}
	for _, o := range objects {
		if !counted(o) {
			continue
		}
		kinds[str(o["kind"])]++
		if id := idOf(o); id != "" {
			taken[id]++
		}
		for _, form := range forms {
			taken[form(o)]++
		}
	}
	out := map[int]string{}
	for i, o := range objects {
		if !counted(o) || kinds[str(o["kind"])] < 2 || idOf(o) != "" {
			continue
		}
		for _, form := range forms {
			if out[i] = form(o); taken[out[i]] == 1 {
				break
			}
		}
	}
	return out
}

// keyOf is how Bundt writes a kind in an id: SQLInstance is sqlInstance.
func keyOf(kind string) string {
	runes := []rune(kind)
	n := 0
	for n < len(runes) && unicode.IsUpper(runes[n]) {
		n++
	}
	if n > 1 && n < len(runes) && unicode.IsLower(runes[n]) {
		n--
	}
	return strings.ToLower(string(runes[:n])) + string(runes[n:])
}
