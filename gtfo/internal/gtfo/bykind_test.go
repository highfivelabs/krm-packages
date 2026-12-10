// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"strings"
	"testing"
)

// A type with a kind and no mapping of its own goes by the kind's schema: the
// object adopts, and a part of it is merged into it.
func TestByKind(t *testing.T) {
	st := &State{Version: 4, Resources: []StateResource{
		awsResource("aws_s3_bucket", "b", map[string]any{"id": "logs", "bucket": "logs", "region": "us-east-1", "tags": map[string]any{"team": "a"}, "force_destroy": true}),
		awsResource("aws_s3_bucket_versioning", "v", map[string]any{"id": "logs", "bucket": "logs", "versioning_configuration": []any{map[string]any{"status": "Enabled"}}}),
	}}
	res := ConvertState(st, &KCC{}, Options{})
	if len(res.Objects) != 1 {
		t.Fatalf("objects %d, findings %+v", len(res.Objects), res.Findings)
	}
	o := res.Objects[0]
	for _, c := range []struct {
		want any
		path []string
	}{
		{"s3.services.k8s.aws/v1alpha1", []string{"apiVersion"}},
		{"logs", []string{"spec", "name"}},
		{"Enabled", []string{"spec", "versioning", "status"}},
		{"adopt", []string{"metadata", "annotations", AnnACKAdoptionPolicy}},
		{"retain", []string{"metadata", "annotations", AnnACKDeletionPolicy}},
	} {
		if got := dig(o.Obj, c.path...); got != c.want {
			t.Errorf("%s = %v, want %v (findings %+v)", strings.Join(c.path, "."), got, c.want, res.Findings)
		}
	}
	if g := findingsOf(res, "gap"); len(g) != 0 {
		t.Errorf("gaps %v", g)
	}
}

// What the kind has no field for is named, not dropped quietly.
func TestByKindLeftOut(t *testing.T) {
	st := &State{Version: 4, Resources: []StateResource{
		awsResource("aws_s3_bucket", "b", map[string]any{"bucket": "logs", "acceleration_status": "Enabled", "bucket_domain_name": "computed"}),
	}}
	res := ConvertState(st, &KCC{}, Options{})
	if g := findingsOf(res, "gap"); len(g) != 1 || !strings.Contains(g[0], "acceleration_status") || strings.Contains(g[0], "bucket_domain_name") {
		t.Errorf("objects %d, gaps %v", len(res.Objects), g)
	}
}
