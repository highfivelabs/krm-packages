// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

var (
	// What every ACK controller generates for a kind it can adopt.
	populate = regexp.MustCompile(`(?s)func \(r \*resource\) PopulateResourceFromAnnotation\(.*?\n}`)
	required = regexp.MustCompile(`\w+, \w+ :?= fields\["(\w+)"\]\s+if !\w+ \{\s+return`)
	koKind   = regexp.MustCompile(`ko \*svcapitypes\.(\w+)`)
	crdGroup = regexp.MustCompile(`(?m)^  group: (\S+)`)
)

// requiredKeys are the adoption-fields keys a resource.go requires, and its
// kind.
func requiredKeys(src string) (kind string, keys []string) {
	k := koKind.FindStringSubmatch(src)
	if k == nil {
		return "", nil
	}
	for _, m := range required.FindAllStringSubmatch(populate.FindString(src), -1) {
		keys = append(keys, m[1])
	}
	return k[1], keys
}

// adoption records what each ACK controller under root adopts its kinds by.
func adoption(set *gtfo.SchemaSet, root string) error {
	controllers, err := filepath.Glob(filepath.Join(root, "*-controller"))
	if err != nil {
		return err
	}
	for _, dir := range controllers {
		crds, err := filepath.Glob(filepath.Join(dir, "helm", "crds", "*.yaml"))
		if err != nil {
			return err
		}
		group := ""
		for _, f := range crds {
			b, err := os.ReadFile(f)
			if err != nil {
				return err
			}
			// The controller's own CRDs, not the two ACK shares.
			if m := crdGroup.FindSubmatch(b); m != nil && !strings.HasPrefix(string(m[1]), "services.k8s.aws") {
				group = string(m[1])
				break
			}
		}
		err = filepath.WalkDir(filepath.Join(dir, "pkg", "resource"), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || d.Name() != "resource.go" {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if kind, keys := requiredKeys(string(b)); len(keys) > 0 {
				set.SetAdoption(group, kind, keys)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}
