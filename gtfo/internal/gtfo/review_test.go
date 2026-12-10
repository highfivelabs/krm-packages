// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import "testing"

func TestACKAdoption(t *testing.T) {
	schema := &kindSchema{Spec: &Schema{Properties: map[string]*Schema{}}, Status: []string{"natGatewayID", "vpcID"}}
	for _, c := range []struct {
		group, kind, field string
	}{
		{"ec2.services.k8s.aws", "VPC", "vpcID"},
		{"ec2.services.k8s.aws", "NATGateway", "natGatewayID"},
		{"iam.aws.hfl.dev", "AccessKey", "id"},
		{"iam.cloudcontrol.aws.hfl.dev", "Role", "identifier"},
		{"ec2.services.k8s.aws", "Unnamed", ""},
	} {
		got, ok := ackAdoption(KindRef{Group: c.group, Kind: c.kind}, schema, "n", "x-1")
		if (c.field == "") == ok || (ok && got[c.field] != "x-1") {
			t.Errorf("%s/%s: %v %v", c.group, c.kind, got, ok)
		}
	}
	bare := &kindSchema{Spec: schema.Spec, Status: []string{"id"}}
	if got, ok := ackAdoption(KindRef{Group: "ec2.services.k8s.aws", Kind: "EgressOnlyInternetGateway"}, bare, "n", "x-1"); !ok || got["id"] != "x-1" {
		t.Errorf("%v %v", got, ok)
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
	objs := []*Object{{Source: deploy.Address, Kind: "Role"}, {Source: ci.Address, Kind: "Role"}}
	part := &TFResource{Type: "aws_iam_role_policy", Attrs: map[string]any{"name": "deploy", "role": "ci"}}
	if got, link := parentOf(part, "Role", bySource, objs); got != objs[1] || link != "role" {
		t.Errorf("%v %q", got, link)
	}
	// Two that differ, both named "ci": neither.
	other := role("other")
	other.Attrs["name"] = "ci"
	bySource[other.Address] = other
	if got, _ := parentOf(part, "Role", bySource, append(objs, &Object{Source: other.Address, Kind: "Role"})); got != nil {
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
