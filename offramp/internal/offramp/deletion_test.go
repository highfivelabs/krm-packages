// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// The compiler's copy of hfl-common is the library's (hack/sync-lib.sh).
func TestHFLCommonCopy(t *testing.T) {
	lib, err := os.ReadFile("../../../lib/hfl-common/templates/_hfl-common.tpl")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(lib, hflCommon) {
		t.Fatal("hflcommon/_hfl-common.tpl differs from lib/hfl-common/templates/_hfl-common.tpl: run hack/sync-lib.sh")
	}
}

// Classify's stateful Config Connector kinds are hfl-common's: the chart's
// kind default and the ChartSpec's stateful flag agree.
func TestStatefulKindsMatchHelper(t *testing.T) {
	src := string(hflCommon)
	start := strings.Index(src, `define "hfl-common.statefulKinds"`)
	if start < 0 {
		t.Fatal("no hfl-common.statefulKinds")
	}
	block := src[start:]
	block = block[:strings.Index(block, "{{- end -}}")]
	re := regexp.MustCompile(`"[a-z0-9]+\.cnrm\.cloud\.google\.com/([A-Za-z0-9]+)"`)
	var helper []string
	for _, m := range re.FindAllStringSubmatch(block, -1) {
		helper = append(helper, m[1])
	}
	var classify []string
	for k, v := range statefulKinds {
		if v {
			classify = append(classify, k)
		}
	}
	sort.Strings(helper)
	sort.Strings(classify)
	if strings.Join(helper, " ") != strings.Join(classify, " ") {
		t.Fatalf("stateful kinds differ:\nhfl-common: %v\nClassify:   %v", helper, classify)
	}
}

// composeSingle composes a whole fixture state as one chart.
func composeSingle(t *testing.T, state, name string) *Composed {
	t.Helper()
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	st, err := ReadState(state)
	if err != nil {
		t.Fatal(err)
	}
	res := ConvertState(st, k, Options{DeletionPolicy: "abandon"})
	cs, err := ComposeState(res, st, ComposeStateOptions{Out: t.TempDir(), Single: name, Environment: "prod", StatePath: state})
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || !cs[0].Verify.OK() {
		t.Fatalf("%s not composed with zero diff: %v", name, cs)
	}
	return cs[0]
}

// keepsByID renders a composed chart and returns, by hfl.dev/id, whether
// each object keeps its resource on delete.
func keepsByID(t *testing.T, dir string, vals map[string]any) map[string]bool {
	t.Helper()
	objs, err := renderChart(dir, "x", "", vals)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, o := range objs {
		out[str(dig(o, "metadata", "annotations", AnnID))] = keeps(o)
	}
	return out
}

// A composed chart takes one abstract deletion policy: a per-resource
// override beats the chart-wide value, which beats the kind default
// (stateful kinds abandon); Bundt's overlay beats them all without the
// user's values changing. The composer starts each stateful resource with
// an abandon override.
func TestComposedDeletionPolicy(t *testing.T) {
	needHelm(t)
	c := composeSingle(t, "testdata/synthetic/platform-project/terraform.tfstate", "platform")
	if got := valueDefault(c.Spec, "deletionPolicy"); got != "abandon" {
		t.Fatalf("deletionPolicy default %v, want abandon (the import's)", got)
	}
	var bucket, other string
	stateful := map[string]bool{}
	for _, r := range c.Spec.Resources {
		if r.Provider != "kcc" {
			t.Errorf("%s: provider %q, want kcc", r.ID, r.Provider)
		}
		stateful[r.ID] = r.Stateful
		if r.Kind == "StorageBucket" {
			bucket = r.ID
		} else if other == "" {
			other = r.ID
		}
	}
	if bucket == "" || other == "" {
		t.Fatalf("want a bucket and another resource, have %v", stateful)
	}
	// The templates carry no provider's annotation themselves.
	b, err := os.ReadFile(filepath.Join(c.Dir, "templates", bucket+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte(AnnDeletionPolicy)) || !bytes.Contains(b, []byte("hfl-common.deletionPolicy.annotationMap")) {
		t.Errorf("the bucket's template does not take its deletion policy from hfl-common:\n%s", b)
	}

	// The composer keeps what holds data even under a chart-wide delete.
	kept := map[string]any{}
	for id, s := range stateful {
		if s {
			kept[id] = "abandon"
		}
	}
	if got, _ := valueDefault(c.Spec, "deletionPolicies").(map[string]any); len(got) != len(kept) || got[bucket] != "abandon" {
		t.Fatalf("deletionPolicies default %v, want %v", got, kept)
	}
	cleared := map[string]any{}
	for id := range kept {
		cleared[id] = nil
	}
	cases := []struct {
		name string
		vals map[string]any
		want func(id string) bool
	}{
		{"defaults", map[string]any{}, func(string) bool { return true }},
		{"chart delete", map[string]any{"deletionPolicy": "delete"}, func(id string) bool { return stateful[id] }},
		{"chart delete, no overrides", map[string]any{"deletionPolicy": "delete", "deletionPolicies": cleared},
			func(string) bool { return false }},
		{"kind default", map[string]any{"deletionPolicy": nil, "deletionPolicies": cleared},
			func(id string) bool { return stateful[id] }},
		{"override abandon", map[string]any{"deletionPolicy": "delete", "deletionPolicies": map[string]any{other: "abandon"}},
			func(id string) bool { return id == other || stateful[id] }},
		{"override delete", map[string]any{"deletionPolicies": map[string]any{bucket: "delete"}},
			func(id string) bool { return id != bucket }},
		{"overlay", map[string]any{"deletionPolicy": "delete", "deletionPolicies": map[string]any{bucket: "delete"},
			"global": map[string]any{"bundt": map[string]any{"deletionPolicy": "abandon"}}}, func(string) bool { return true }},
		{"overlay off", map[string]any{"deletionPolicy": "delete", "global": map[string]any{"bundt": map[string]any{"deletionPolicy": nil}}},
			func(id string) bool { return stateful[id] }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := keepsByID(t, c.Dir, tc.vals)
			if len(got) != len(c.Spec.Resources) {
				t.Fatalf("rendered %d objects, want %d", len(got), len(c.Spec.Resources))
			}
			for id, k := range got {
				if k != tc.want(id) {
					t.Errorf("%s keeps its resource: %v, want %v", id, k, tc.want(id))
				}
			}
		})
	}

	// The schema names the resources an override can be given for, and the
	// two values.
	for _, vals := range []map[string]any{
		{"deletionPolicies": map[string]any{"no-such-resource": "abandon"}},
		{"deletionPolicies": map[string]any{bucket: "retain"}},
		{"deletionPolicy": "keep"},
		{"global": map[string]any{"bundt": map[string]any{"deletionPolicy": "delete"}}},
	} {
		if _, err := renderChart(c.Dir, "x", "", vals); err == nil {
			t.Errorf("%v was accepted", vals)
		}
	}
}

// The zero-diff check covers the deletion policy: a chart whose default
// deletes what the import kept is not proven.
func TestVerifyCatchesDeletionPolicy(t *testing.T) {
	needHelm(t)
	state := "testdata/synthetic/platform-project/terraform.tfstate"
	c := composeSingle(t, state, "platform")
	path := filepath.Join(c.Dir, "values.yaml")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(string(b), "deletionPolicy: abandon", "deletionPolicy: delete", 1)
	if mutated == string(b) {
		t.Fatal("deletionPolicy default not found in values.yaml")
	}
	if err := os.WriteFile(path, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}
	k, err := LoadKCC("testdata/kcc")
	if err != nil {
		t.Fatal(err)
	}
	st, err := ReadState(state)
	if err != nil {
		t.Fatal(err)
	}
	v := Verify(c.Spec, c.Dir, ConvertState(st, k, Options{DeletionPolicy: "abandon"}).Objects)
	// The stateful resources keep their abandon override.
	want := 0
	for _, r := range c.Spec.Resources {
		if !r.Stateful {
			want++
		}
	}
	if v.OK() || len(v.Differences) != want {
		t.Fatalf("want %d deletion-policy differences (one per resource that holds no data), got %d: %v", want, len(v.Differences), v.Differences)
	}
	for _, d := range v.Differences {
		if d.Path != "metadata.annotations."+AnnDeletionPolicy {
			t.Errorf("unexpected difference %v", d)
		}
	}
}
