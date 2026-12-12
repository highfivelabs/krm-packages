// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// A bundle Bundt would block (a cycle through a graduating Component) is
// printed, entry by entry, and the command fails with exit 1.
func TestSummarizeBlocked(t *testing.T) {
	b := &gtfo.Bundle{Blocked: []string{"cycle one", "cycle two"}}
	var out bytes.Buffer
	err := summarizeTo(&out, &gtfo.Result{}, b)
	if !errors.Is(err, errBlocked) {
		t.Fatalf("err %v, want errBlocked", err)
	}
	for _, w := range []string{"blocked: cycle one", "blocked: cycle two"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output %q lacks %q", out.String(), w)
		}
	}
	if err := summarizeTo(&bytes.Buffer{}, &gtfo.Result{}, &gtfo.Bundle{}); err != nil {
		t.Errorf("an unblocked bundle failed: %v", err)
	}
}
