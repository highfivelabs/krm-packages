// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"fmt"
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
// takes to tell it from the others. It fails where nothing does.
func nameless(objects []doc) (map[int]string, error) {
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
		return hookOf(o) == "" && str(dig(o, "metadata", "annotations", "helm.sh/hook")) == "" && str(o["kind"]) != "CustomResourceDefinition"
	}
	kinds, taken, written := map[string]int{}, map[string]int{}, map[string]bool{}
	for _, o := range objects {
		if !counted(o) {
			continue
		}
		kinds[keyOf(str(o["kind"]))]++
		if id := idOf(o); id != "" {
			if written[id] {
				return nil, fmt.Errorf("two of its objects have the %s %s, and Bundt asks each for its own", idAnnotation, id)
			}
			written[id] = true
			taken[id]++
		}
		for _, form := range forms {
			taken[form(o)]++
		}
	}
	out := map[int]string{}
	for i, o := range objects {
		// The only one of its kind is known by it, unless another has that for its id.
		kind := str(o["kind"])
		if !counted(o) || idOf(o) != "" || kinds[keyOf(kind)] < 2 && taken[keyOf(kind)] == 0 {
			continue
		}
		for _, form := range forms {
			if id := form(o); nameOf(o) != "" && taken[id] == 1 {
				out[i] = id
				break
			}
		}
		if out[i] == "" {
			return nil, fmt.Errorf("Bundt can't tell its objects of the kind %s apart: one has no name, or two are the same. Give each an %s", kind, idAnnotation)
		}
	}
	return out, nil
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
