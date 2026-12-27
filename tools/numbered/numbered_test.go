// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package numbered checks the numbered names of lib/_numbered.tpl.
package numbered

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/highfivelabs/catalog/tools/chartdeps"
)

const chart = "../../charts/gcp/gke-cluster"

var cloudName = regexp.MustCompile(`(?m)^  resourceID: "?([^"\n]+)"?$`)

// names renders the chart for one cluster, with every firewall rule, and
// returns each object's cloud name by kind.
func names(t *testing.T, base string, number int) (cluster string, all map[string]bool) {
	t.Helper()
	if _, err := exec.LookPath("helm"); err != nil {
		t.Skip("helm is not installed")
	}
	// A fresh checkout has no hfl-common under the chart yet.
	if err := chartdeps.Build(chart); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("helm", "template", "c"+strconv.Itoa(number), chart,
		"-f", chart+"/tests/numbered-long.values.yaml",
		"--set", "name="+base, "--set", "cluster_number="+strconv.Itoa(number),
		"--set", "firewall_ranges.pods.pods-"+strconv.Itoa(number)+"=100.64.0.0/17",
	).CombinedOutput()
	if err != nil {
		t.Fatalf("helm template: %v\n%s", err, out)
	}
	all = map[string]bool{}
	var named []string
	for _, object := range strings.Split(string(out), "\n---") {
		m := cloudName.FindStringSubmatch(object)
		_, kind, ok := strings.Cut(object, "\nkind: ")
		if m == nil || !ok {
			continue
		}
		kind, _, _ = strings.Cut(kind, "\n")
		if kind == "ContainerCluster" {
			cluster = m[1]
		}
		named = append(named, kind+" "+m[1])
	}
	// A node pool's name is scoped to its cluster; the others, to the project.
	for _, n := range named {
		if strings.HasPrefix(n, "ContainerNodePool ") {
			n = cluster + "/" + n
		}
		all[n] = true
	}
	return cluster, all
}

func TestNumberedNames(t *testing.T) {
	const long = "checkout-platform-production-primary"
	seen := map[string]string{}
	var shared string
	for _, c := range []struct {
		base   string
		number int
	}{{long, 1}, {long, 3}, {long, 9}, {long, 10}, {long + "x", 1}, {"prd", 1}} {
		cluster, all := names(t, c.base, c.number)
		suffix := "-euw1-" + strconv.Itoa(c.number)
		if len(cluster) > 36 || !strings.HasSuffix(cluster, suffix) {
			t.Errorf("%s %d: cluster name %q: want at most 36 characters ending %s", c.base, c.number, cluster, suffix)
		}
		if c.base == "prd" && cluster != "prd"+suffix {
			t.Errorf("a name that fits was changed: %q", cluster)
		}
		if c.base == long {
			head := strings.TrimSuffix(cluster, suffix)
			if shared != "" && head != shared {
				t.Errorf("numbers of one base differ before the region: %q, %q", shared, head)
			}
			shared = head
		} else if strings.HasPrefix(cluster, shared) {
			t.Errorf("another base shares %q", cluster)
		}
		if len(all) < 3 {
			t.Fatalf("found only %d named objects", len(all))
		}
		for n := range all {
			if other, ok := seen[n]; ok {
				t.Errorf("%s is made by both %s and %s %d", n, other, c.base, c.number)
			}
			seen[n] = c.base + " " + strconv.Itoa(c.number)
		}
	}
}
