// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReferenceArchitectureStackSurvey(t *testing.T) {
	fixture := filepath.Join("testdata", "terragrunt-reference-architecture")
	estate := filepath.Join(t.TempDir(), filepath.Base(fixture))
	if err := os.CopyFS(estate, os.DirFS(filepath.Join(fixture, "source"))); err != nil {
		t.Fatal(err)
	}
	tr := &tree{t: t, dir: estate, mapPath: filepath.Join(estate, "import", "map.yaml")}
	m := tr.ok(".")
	if len(m.Stacks) != 3 {
		t.Fatalf("want three declared StackInstances, got %s", shape(m))
	}
	for instance, units := range map[string][]string{
		"artifact-repositories": {
			"acme-master/eu-central-1/ecr-repositories/acme-api",
			"acme-master/eu-central-1/ecr-repositories/acme-launcher",
		},
		"prod-certificates": {
			"acme-prod/eu-central-1/acm",
			"acme-prod/us-east-1/acm",
		},
		"prod-network": {
			"acme-prod/eu-central-1/alb",
			"acme-prod/eu-central-1/alb-security-group",
			"acme-prod/eu-central-1/aws-data",
			"acme-prod/eu-central-1/vpc",
		},
	} {
		for _, u := range units {
			stack, _ := m.Component(u)
			if stack == nil || stack.Instance != instance {
				t.Errorf("%s should belong to %s, got %+v", u, instance, stack)
			}
		}
	}
	if err := cmdDiagram([]string{"--estate", estate, "--map", tr.mapPath}, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"map.yaml", "map.excalidraw", "map.svg"} {
		t.Run(name, func(t *testing.T) {
			got, err := os.ReadFile(filepath.Join(estate, "import", name))
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(fixture, "golden", name)
			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(want, got) {
				t.Fatalf("output differs from %s", path)
			}
		})
	}
}
