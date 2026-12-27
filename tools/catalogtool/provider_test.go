// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"sigs.k8s.io/yaml"
)

const bucketCRD = `
spec:
  group: storage.cnrm.cloud.google.com
  names: {kind: StorageBucket}
  versions:
    - name: v1beta1
      schema:
        openAPIV3Schema:
          properties:
            spec:
              x-kubernetes-validations:
                - {rule: "self.zone == oldSelf.zone"}
              properties:
                location: {type: string, description: The location.}
                region: {type: string, description: The location of this resource.}
                host: {type: string, description: Required. This field cannot be modified after creation.}
                resourceID: {type: string, description: "Immutable. Optional. The name."}
                zone: {type: string}
                tier: {type: string, description: Any., x-kubernetes-validations: [{rule: "self == oldSelf"}]}
                grows: {type: integer, x-kubernetes-validations: [{rule: "self >= oldSelf"}]}
                labels: {type: object, description: "Each key must be unique. System labels are immutable."}
                encryption:
                  type: object
                  description: "Required. Immutable. The keys."
                  properties:
                    key: {type: string, description: Immutable. The key.}
                    name: {type: string, x-kubernetes-validations: [{rule: "self == oldSelf"}]}
                rules:
                  type: array
                  items:
                    type: object
                    properties:
                      id: {type: string, description: Immutable. The rule.}
                node:
                  type: object
                  properties:
                    disk:
                      type: string
                      description: |-
                        The disk. Cannot be updated.
            status:
              properties:
                url: {type: string, description: Immutable. The URL.}
`

const bucketFacts = `
provider:
  kind: Provider
  metadata: {name: google.kcc}
  spec: {cloud: {stateful: [StorageBucket]}}
immutable:
  - {kind: StorageBucket, path: spec.location, why: It stays where it is.}
`

func bucketProvider(t *testing.T, facts string) ([]byte, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bucket.yaml"), []byte(bucketCRD), 0o600); err != nil {
		t.Fatal(err)
	}
	var f providerFacts
	if err := yaml.UnmarshalStrict([]byte(facts), &f); err != nil {
		t.Fatal(err)
	}
	return providerDocument(dir, f, "1.160.0")
}

func TestAProviderNamesWhatCannotChange(t *testing.T) {
	text, err := bucketProvider(t, bucketFacts)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Spec struct {
			Version string
			Cloud   struct {
				Immutable map[string][]struct{ Path, Source string }
			}
		}
	}
	if err := yaml.Unmarshal(text, &got); err != nil {
		t.Fatal(err)
	}
	if got.Spec.Version != "1.160.0" {
		t.Errorf("version %q", got.Spec.Version)
	}
	want := map[string][]struct{ Path, Source string }{"StorageBucket": {
		{"spec.encryption", "description"},
		{"spec.encryption.name", "rule"},
		{"spec.host", "description"},
		{"spec.location", "description"},
		{"spec.node.disk", "description"},
		{"spec.region", "description"},
		{"spec.resourceID", "description"},
		{"spec.tier", "rule"},
		{"spec.zone", "rule"},
	}}
	if !reflect.DeepEqual(got.Spec.Cloud.Immutable, want) {
		t.Errorf("immutable\n got %v\nwant %v", got.Spec.Cloud.Immutable, want)
	}
}

func TestFactsThatAreWrong(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"no such field":        {"spec.location", "spec.place", "has no field"},
		"the CRD says so":      {"spec.location", "spec.encryption.key", "take it out"},
		"no reason":            {"It stays where it is.", `""`, "say why"},
		"no such kind of data": {"[StorageBucket]", "[StorageBuckets]", "no CRD has the kind"},
	} {
		_, err := bucketProvider(t, strings.Replace(bucketFacts, c.old, c.new, 1))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
