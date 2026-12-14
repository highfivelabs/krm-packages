// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclparse"
	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
	"github.com/zclconf/go-cty/cty"
)

var sourceHeader = []string{"source", "sample", "github_repo", "commit", "module_dir", "calls"}
var githubRepo = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
var commitSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)

func collect(dir, checkouts string, out io.Writer) error {
	if checkouts == "" {
		return fmt.Errorf("observations.csv requires -checkouts")
	}
	sources, err := readFile(dir, "sources.csv", sourceHeader)
	if err != nil {
		return err
	}
	counts := map[[3]string]int{}
	for _, source := range sources {
		origin, sample, repo, commit, module := source[0], source[1], source[2], source[3], source[4]
		calls, err := strconv.Atoi(source[5])
		if (origin != "survey" && origin != "gallery") || sample == "" || !githubRepo.MatchString(repo) ||
			!commitSHA.MatchString(commit) || !filepath.IsLocal(module) || err != nil || calls <= 0 {
			return fmt.Errorf("invalid module source %q", source)
		}
		for part := range strings.SplitSeq(repo, "/") {
			if part == "." || part == ".." {
				return fmt.Errorf("invalid repository %q", repo)
			}
		}
		path := filepath.Join(checkouts, repo, commit, module)
		if err := countModule(path, counts, origin, sample, calls, map[string]bool{}); err != nil {
			return fmt.Errorf("%s %s: %w", origin, sample, err)
		}
	}
	var keys [][3]string
	for key := range counts {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, func(a, b [3]string) int {
		return slices.Compare(a[:], b[:])
	})
	rows := [][]string{observationHeader}
	for _, key := range keys {
		rows = append(rows, []string{key[0], key[1], key[2], strconv.Itoa(counts[key])})
	}
	return csv.NewWriter(out).WriteAll(rows)
}

var moduleSchema = &hcl.BodySchema{Blocks: []hcl.BlockHeaderSchema{
	{Type: "resource", LabelNames: []string{"type", "name"}},
	{Type: "module", LabelNames: []string{"name"}},
}}
var sourceSchema = &hcl.BodySchema{Attributes: []hcl.AttributeSchema{{Name: "source", Required: true}}}

// Read only declaration headers. Evaluating types or inputs would make older
// Terraform syntax and unavailable provider schemas affect a source count.
func countModule(dir string, counts map[[3]string]int, source, sample string, calls int, active map[string]bool) error {
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if active[dir] {
		return fmt.Errorf("cyclic local module: %s", dir)
	}
	active[dir] = true
	defer delete(active, dir)

	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	parser := hclparse.NewParser()
	for _, file := range files {
		if file.IsDir() {
			continue
		}
		path := filepath.Join(dir, file.Name())
		var parsed *hcl.File
		var diagnostics hcl.Diagnostics
		switch {
		case strings.HasSuffix(path, ".tf"):
			parsed, diagnostics = parser.ParseHCLFile(path)
		case strings.HasSuffix(path, ".tf.json"):
			parsed, diagnostics = parser.ParseJSONFile(path)
		default:
			continue
		}
		if diagnostics.HasErrors() {
			return diagnostics
		}
		content, _, diagnostics := parsed.Body.PartialContent(moduleSchema)
		if diagnostics.HasErrors() {
			return diagnostics
		}
		for _, block := range content.Blocks {
			if block.Type == "resource" {
				tfType := block.Labels[0]
				if cloudOf(tfType) != "" && !gtfo.NotAResource(tfType) {
					counts[[3]string{source, sample, tfType}] += calls
				}
				continue
			}

			args, _, diagnostics := block.Body.PartialContent(sourceSchema)
			if diagnostics.HasErrors() {
				return diagnostics
			}
			value, diagnostics := args.Attributes["source"].Expr.Value(nil)
			if diagnostics.HasErrors() || value.Type() != cty.String || value.IsNull() {
				continue
			}
			child := value.AsString()
			if strings.HasPrefix(child, "./") || strings.HasPrefix(child, "../") {
				if err := countModule(filepath.Join(dir, child), counts, source, sample, calls, active); err != nil {
					return err
				}
			}
		}
	}
	if len(parser.Files()) == 0 {
		return fmt.Errorf("%s contains no Terraform declarations", dir)
	}
	return nil
}
