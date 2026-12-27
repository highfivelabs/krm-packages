// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// Write writes an import under a new folder:
//
//	bundt/prereqs.yaml             the Team, the Clusters and the Environments, unless Bundt has them
//	bundt/catalog.yaml             the Packages and the StackTemplates
//	bundt/record.yaml              the StackInstances, which adopt
//	packages/<package>/<version>/  the files of each Package that Bundt keeps itself
//	ledger.json                    what became of each document of Argo CD
//	report.md                      the same, for people
func (r *Result) Write(dir string) error {
	if _, err := os.Lstat(dir); err == nil {
		return fmt.Errorf("--out %s exists already", dir)
	}
	put := func(name string, b []byte) error {
		at := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			return err
		}
		return os.WriteFile(at, b, 0o644)
	}
	for name, docs := range map[string][]doc{"prereqs": r.Prereqs, "catalog": r.Catalog, "record": r.Record} {
		if len(docs) == 0 {
			continue
		}
		b, err := gtfo.MarshalDocs(docs)
		if err != nil {
			return err
		}
		if err := put("bundt/"+name+".yaml", b); err != nil {
			return err
		}
	}
	for ref, files := range r.Packages {
		for name, text := range files {
			if err := put(filepath.Join("packages", filepath.FromSlash(strings.Replace(ref, "@", "/", 1)), name), []byte(text)); err != nil {
				return err
			}
		}
	}
	b, err := json.MarshalIndent(r.Ledger, "", "  ")
	if err != nil {
		return err
	}
	if err := put("ledger.json", append(b, '\n')); err != nil {
		return err
	}
	return put("report.md", []byte(r.report()))
}

func (r *Result) report() string {
	var b strings.Builder
	b.WriteString("# What became of Argo CD's Applications\n\n| Argo CD | In Bundt | Package |\n| --- | --- | --- |\n")
	for _, e := range r.Ledger {
		if len(e.Component) > 0 {
			fmt.Fprintf(&b, "| %s | %s | %s |\n", e.Object, strings.Join(e.Component, ", "), strings.Join(e.Package, ", "))
		}
	}
	list := func(title string, of func(Entry) []string) {
		var lines []string
		for _, e := range r.Ledger {
			for _, l := range of(e) {
				lines = append(lines, "- "+e.Object+": "+l)
			}
		}
		if len(lines) > 0 {
			b.WriteString("\n## " + title + "\n\n" + strings.Join(lines, "\n") + "\n")
		}
	}
	list("Not converted", func(e Entry) []string {
		if e.Why == "" {
			return nil
		}
		return []string{e.Why}
	})
	list("What to know", func(e Entry) []string { return e.Notes })
	return b.String()
}

// Commands are the commands that plan an import in Bundt, in their order.
func (r *Result) Commands(dir string) []string {
	in := func(name string) string { return gtfo.Folder(dir) + filepath.FromSlash(name) }
	var out []string
	if len(r.Prereqs) > 0 {
		out = append(out, gtfo.ShellLine("bnt", "plan", "-f", in("bundt/prereqs.yaml")))
	}
	if len(r.Record) > 0 {
		words := []string{"bnt", "plan", "-f", in("bundt/catalog.yaml"), in("bundt/record.yaml")}
		for _, ref := range slices.Sorted(maps.Keys(r.Packages)) {
			words = append(words, "--files", ref+"="+in("packages/"+strings.Replace(ref, "@", "/", 1)))
		}
		out = append(out, gtfo.ShellLine(words...))
	}
	return out
}
