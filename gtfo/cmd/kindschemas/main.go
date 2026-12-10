// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Command kindschemas compiles the CRDs of every kind terraform-kinds.json
// names into internal/gtfo/data/schemas.json.gz, which gtfo embeds. Run it
// through hack/kinds.sh, which fetches the CRDs at their pins.
package main

import (
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

func main() {
	var out string
	var attrs, writable string
	flag.StringVar(&out, "out", "internal/gtfo/data/schemas.json.gz", "file to write")
	flag.StringVar(&attrs, "attributes", "../docs/terraform/data", "the directory of the providers' flattened *.attributes.csv.gz")
	flag.StringVar(&writable, "writable", "internal/gtfo/data/writable.json.gz", "file to write the settable attributes to")
	flag.Parse()
	if err := settable(attrs, writable); err != nil {
		fmt.Fprintln(os.Stderr, "kindschemas:", err)
		os.Exit(1)
	}
	if err := run(out, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "kindschemas:", err)
		os.Exit(1)
	}
}

func run(out string, paths []string) error {
	set := gtfo.NewSchemaSet()
	for _, root := range paths {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".yaml") || strings.HasSuffix(path, ".yml")) {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if err := set.Add(b); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	for _, root := range paths {
		if err := adoption(set, root); err != nil {
			return err
		}
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err := set.Write(z); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	have, want := set.Count()
	fmt.Fprintf(os.Stderr, "schemas for %d of %d kinds in the map\n", have, want)
	return f.Close()
}

// settable writes each type's top-level attributes that are required or
// optional.
func settable(dir, out string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.attributes.csv.gz"))
	if err != nil || len(files) == 0 {
		return fmt.Errorf("no attributes in %s: %v", dir, err)
	}
	have := map[string]map[string]bool{}
	for _, file := range files {
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		z, err := gzip.NewReader(f)
		if err != nil {
			return err
		}
		rows, err := csv.NewReader(z).ReadAll()
		if err != nil {
			return fmt.Errorf("%s: %w", file, err)
		}
		col := map[string]int{}
		for i, name := range rows[0] {
			col[name] = i
		}
		for _, row := range rows[1:] {
			if row[col["required"]] != "1" && row[col["optional"]] != "1" {
				continue
			}
			t, attr := row[col["resource"]], row[col["path"]]
			if i := strings.IndexAny(attr, ".[{"); i >= 0 {
				attr = attr[:i]
			}
			if have[t] == nil {
				have[t] = map[string]bool{}
			}
			have[t][attr] = true
		}
	}
	lists := map[string][]string{}
	for t, attrs := range have {
		lists[t] = slices.Sorted(maps.Keys(attrs))
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err := json.NewEncoder(z).Encode(lists); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return f.Close()
}
