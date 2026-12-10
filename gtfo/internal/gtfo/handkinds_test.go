// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"regexp"
	"testing"
)

// The hand-written converters name kinds in code. Each must be a kind of
// terraform-kinds.json, so they cannot become a second source of which kinds
// exist.
func TestHandConvertersEmitMappedKinds(t *testing.T) {
	known := map[string]bool{}
	m := theKinds()
	for _, table := range []map[string][]KindRef{m.Types, m.ArmTypes} {
		for _, refs := range table {
			for _, r := range refs {
				known[r.Kind] = true
			}
		}
	}
	// How the converters name a kind: the argument after the group in
	// ackObject, asoObject and restObject, or a Kind field.
	// ack-extensions records no Terraform type for this kind yet (BND-401);
	// the row goes there, not here.
	unrecorded := map[string]bool{"PolicyAttachment": true}
	for kind := range unrecorded {
		if known[kind] {
			t.Errorf("%s is recorded now: drop its exception", kind)
		}
	}
	literal := regexp.MustCompile(`(?:\w+Object\(r, \w+, |Kind: *)"([A-Z][A-Za-z0-9]+)"`)
	seen := 0
	for _, file := range []string{"aws.go", "azure.go", "github.go"} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, found := range literal.FindAllStringSubmatch(string(b), -1) {
			seen++
			if !known[found[1]] && !unrecorded[found[1]] {
				t.Errorf("%s emits %s, which terraform-kinds.json does not name", file, found[1])
			}
		}
	}
	if seen < 10 {
		t.Fatalf("found %d kinds in the converters; the pattern no longer matches how they name one", seen)
	}
}
