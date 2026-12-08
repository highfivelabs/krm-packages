// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package krmfake

import (
	"strings"
	"testing"
)

func TestStripAdopt(t *testing.T) {
	in := "apiVersion: v1\nkind: A\nmetadata:\n  name: a\n  annotations:\n    hfl.dev/id: a\n    krm.hfl.dev/adopt-id: x\n    krm.hfl.dev/reconcile-policy: observe\n---\napiVersion: v1\nkind: B\nmetadata:\n  name: b\n"
	out, err := StripAdopt([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	if strings.Contains(s, AdoptID) || strings.Contains(s, ReconcilePolicy) || !strings.Contains(s, "hfl.dev/id: a") || !strings.Contains(s, "name: b") {
		t.Errorf("StripAdopt:\n%s", s)
	}
}

func TestProblemsAndGolden(t *testing.T) {
	r := &Run{Objects: []Object{
		{Kind: "Z", Name: "z", Ready: true, Create: []Call{{Method: "GET", Path: "/z", Status: 404}, {Method: "POST", Path: "/z", Body: map[string]any{"a": 1}, Status: 201}},
			Delete: []Call{{Method: "DELETE", Path: "/z/1", Status: 404}}},
		{Kind: "A", Name: "a", Ready: false, Reason: "WaitingForReference", Message: "waiting",
			Delete: []Call{{Method: "DELETE", Path: "/a/1", Status: 500}}},
	}}
	p := Problems(r)
	if len(p) != 2 || !strings.Contains(p[0], "A a: not Ready") || !strings.Contains(p[1], "answered 500") {
		t.Errorf("Problems = %q", p)
	}
	g, err := Golden(r)
	if err != nil {
		t.Fatal(err)
	}
	if s := string(g); strings.Index(s, "kind: A") > strings.Index(s, "kind: Z") || strings.Contains(s, "status") {
		t.Errorf("Golden:\n%s", s)
	}
}
