// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

// What a message says of a file, an image or a registry's port is no password.
func TestAMessageKeepsWhatIsNoPassword(t *testing.T) {
	for _, s := range []string{
		"x db-secret.yaml: found y", "image app:1.2@sha256:ab is not there", "h.example.com:80/x@v1 is not checked out",
	} {
		if got := scrubbed(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}

func TestASettingInsideAnother(t *testing.T) {
	for _, s := range []string{
		`run x="a password=hunter2 b" now`,
		// A registry's login whose first part, which is all that is looked at, has only the registry's name.
		base64.StdEncoding.EncodeToString([]byte(`{"auths":{"` + strings.Repeat("registry.", 9) + `example.com":{"password":"hunter2"}}}`)),
	} {
		if !inText(s) {
			t.Errorf("%q is taken for no credential", s)
		}
	}
}

func TestACheckoutOfAnAddressThatCannotBeRead(t *testing.T) {
	if err := (&repos{}).add("https:///x", t.TempDir()); !errors.Is(err, errUnclear) {
		t.Errorf("got %v", err)
	}
}
