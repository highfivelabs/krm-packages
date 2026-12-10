// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"reflect"
	"slices"
	"testing"
)

func TestACKAdoption(t *testing.T) {
	attrs := map[string]any{"arn": "arn:aws:iam::1:policy/ci", "allocation_id": "eipalloc-1"}
	for _, c := range []struct {
		group string
		adopt []string
		want  map[string]string
	}{
		{"iam.services.k8s.aws", []string{"arn"}, map[string]string{"arn": "arn:aws:iam::1:policy/ci"}},
		{"iam.services.k8s.aws", []string{"name"}, map[string]string{"name": "n"}},
		{"ec2.services.k8s.aws", []string{"allocationID"}, map[string]string{"allocationID": "eipalloc-1"}},
		{"ec2.services.k8s.aws", []string{"vpcID"}, map[string]string{"vpcID": "x-1"}},
		{"eks.services.k8s.aws", []string{"name", "clusterName"}, nil},
		{"ec2.services.k8s.aws", nil, nil},
		{"iam.aws.hfl.dev", nil, map[string]string{"id": "x-1"}},
		{"iam.cloudcontrol.aws.hfl.dev", nil, map[string]string{"identifier": "x-1"}},
	} {
		got, ok := ackAdoption(KindRef{Group: c.group}, &kindSchema{Adopt: c.adopt}, attrs, "n", "x-1")
		if ok != (c.want != nil) || (ok && !reflect.DeepEqual(got, c.want)) {
			t.Errorf("%s %v: %v %v", c.group, c.adopt, got, ok)
		}
	}
	// What the embedded schemas say, from the controllers' source.
	for kind, key := range map[string]string{"iam.services.k8s.aws/Policy": "arn", "iam.services.k8s.aws/Role": "name"} {
		if ks := theSchemas()[kind]; ks == nil || !slices.Equal(ks.Adopt, []string{key}) {
			t.Errorf("%s: %+v", kind, ks)
		}
	}
}

// A part goes to the parent the attribute naming it points at, not to one its
// own name happens to match.
func TestPartGoesToTheParentItNames(t *testing.T) {
	role := func(n string) *TFResource {
		return &TFResource{Address: "aws_iam_role." + n, Type: "aws_iam_role", Attrs: map[string]any{"id": n, "name": n}}
	}
	deploy, ci := role("deploy"), role("ci")
	bySource := map[string]*TFResource{deploy.Address: deploy, ci.Address: ci}
	obj := func(source, group string) *Object {
		return &Object{Source: source, Kind: "Role", Obj: map[string]any{"apiVersion": group + "/v1"}}
	}
	ref := KindRef{Group: "iam.services.k8s.aws", Kind: "Role"}
	objs := []*Object{obj(deploy.Address, ref.Group), obj(ci.Address, ref.Group)}
	part := &TFResource{Type: "aws_iam_role_policy", Attrs: map[string]any{"name": "deploy", "role": "ci"}}
	if got, link := parentOf(part, ref, bySource, objs); got != objs[1] || link != "role" {
		t.Errorf("%v %q", got, link)
	}
	// Two that differ, both named "ci": neither.
	other := role("other")
	other.Attrs["name"] = "ci"
	bySource[other.Address] = other
	if got, _ := parentOf(part, ref, bySource, append(objs, obj(other.Address, ref.Group))); got != nil {
		t.Errorf("%v", got.Source)
	}
	// Another controller's kind of the same name is no parent.
	if got, _ := parentOf(part, KindRef{Group: "other.services.k8s.aws", Kind: "Role"}, bySource, objs); got != nil {
		t.Errorf("%v", got.Source)
	}
}

func TestAWSAndAzureObjectsAreKept(t *testing.T) {
	for av, want := range map[string]bool{"s3.services.k8s.aws/v1alpha1": true, "storage.azure.com/v1": true, "compute.cnrm.cloud.google.com/v1beta1": false} {
		if got := holdsData(&Object{Kind: "Bucket", Obj: map[string]any{"apiVersion": av}}); got != want {
			t.Errorf("%s: %v", av, got)
		}
	}
}
