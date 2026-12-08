// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"regexp"
	"strings"
	"testing"
)

// RegionShort, which composed charts use today, gives the code hfl-common's
// region table (hfl-common.regionCodes) gives every Google Cloud and AWS
// region the rule shortens, so names agree whichever builds them.
func TestRegionShortMatchesLibrary(t *testing.T) {
	src := string(hflCommon)
	start := strings.Index(src, `define "hfl-common.regionCodes"`)
	if start < 0 {
		t.Fatal("no hfl-common.regionCodes")
	}
	block := src[start:]
	block = block[:strings.Index(block, "{{- end -}}")]
	var provider string
	n := 0
	pairRE := regexp.MustCompile(`^\s*"([a-z0-9-]+)" "([a-z0-9]+)"$`)
	provRE := regexp.MustCompile(`^\s*"([a-z]+)" \(dict$`)
	for _, line := range strings.Split(block, "\n") {
		if m := provRE.FindStringSubmatch(line); m != nil {
			provider = m[1]
			continue
		}
		m := pairRE.FindStringSubmatch(line)
		if m == nil || provider == "azure" {
			continue
		}
		if got := RegionShort(m[1]); got != "" && got != m[2] {
			t.Errorf("%s %s: RegionShort gives %q, hfl-common %q", provider, m[1], got, m[2])
		}
		n++
	}
	if n < 60 {
		t.Fatalf("read %d Google Cloud and AWS regions from hfl-common.regionCodes: want them all", n)
	}
}
