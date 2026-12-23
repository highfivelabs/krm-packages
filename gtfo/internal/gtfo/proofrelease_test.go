// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"strings"
	"testing"
)

func TestProofReleaseFitsHelm(t *testing.T) {
	a52 := strings.Repeat("a", 52)
	for chart, want := range map[string]string{
		"short":       "short",
		a52 + "b":     a52 + "b",
		a52 + "-bcd":  a52,
		a52 + ".bcd":  a52,
		a52 + "bcdef": a52 + "b",
	} {
		if got := proofRelease(chart); got != want {
			t.Errorf("proofRelease(%q) = %q, want %q", chart, got, want)
		}
	}
}
