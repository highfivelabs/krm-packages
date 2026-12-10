// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"slices"
	"testing"
)

// The shape of ACK's generated resource.go: a required key returns when it is
// missing, an optional one does not.
func TestRequiredKeys(t *testing.T) {
	src := `type resource struct {
	ko *svcapitypes.Policy
}

func (r *resource) PopulateResourceFromAnnotation(fields map[string]string) error {
	resourceARN, ok := fields["arn"]
	if !ok {
		return ackerrors.NewTerminalError(fmt.Errorf("required field missing: arn"))
	}
	f1, f1ok := fields["clusterName"]
	if f1ok {
		r.ko.Spec.ClusterName = &f1
	}
	return nil
}
`
	if kind, keys := requiredKeys(src); kind != "Policy" || !slices.Equal(keys, []string{"arn"}) {
		t.Fatal(kind, keys)
	}
}
