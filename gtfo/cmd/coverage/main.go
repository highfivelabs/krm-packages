// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Command coverage regenerates the benchmark in gtfo/coverage/: how much of
// the most used public Terraform converts. It plans with every provider
// mocked and never applies.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/highfivelabs/catalog/gtfo/internal/coverage"
	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "coverage:", err)
		os.Exit(1)
	}
}

func run() error {
	var kccDir, dir, out, work, only, crds string
	var jobs, minPlanned int
	var render bool
	p := coverage.Planner{}
	flag.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	flag.StringVar(&crds, "crds", "../crds/config-connector-extensions", "config-connector-extensions' CRDs")
	flag.StringVar(&dir, "dir", "coverage", "the directory holding corpus.json, ceilings.json and types.json")
	flag.StringVar(&out, "out", "coverage", "where to write report.json and report.md")
	flag.StringVar(&work, "work", "", "a scratch directory (default: a new temporary one)")
	flag.StringVar(&only, "only", "", "measure only the modules whose name holds this")
	flag.StringVar(&p.Tofu, "tofu", "tofu", "the OpenTofu binary (1.13 or later)")
	flag.IntVar(&jobs, "jobs", 4, "modules measured at once")
	flag.IntVar(&minPlanned, "min-planned", 0, "fail when fewer examples than this planned")
	flag.DurationVar(&p.Timeout, "timeout", 10*time.Minute, "the limit for one tofu command")
	flag.BoolVar(&render, "render", false, "only rewrite report.md from the report.json in --out")
	flag.Parse()
	if render {
		return rewrite(out)
	}
	if kccDir == "" {
		return fmt.Errorf("--kcc is required")
	}
	var corpus coverage.Corpus
	var ceilings struct {
		Ceilings coverage.Ceilings `json:"ceilings"`
	}
	var types struct {
		Providers map[string][]string `json:"providers"`
	}
	for name, v := range map[string]any{"corpus.json": &corpus, "ceilings.json": &ceilings, "types.json": &types} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(b, v); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	k, err := gtfo.LoadKCC(kccDir)
	if err != nil {
		return err
	}
	if err := k.LoadExtensions(crds); err != nil {
		return err
	}
	if work == "" {
		if work, err = os.MkdirTemp("", "gtfo-coverage-"); err != nil {
			return err
		}
	}
	if work, err = filepath.Abs(work); err != nil {
		return err
	}
	p.Ceilings = ceilings.Ceilings

	var mu sync.Mutex
	var examples []coverage.Example
	var wg sync.WaitGroup
	var convert sync.Mutex // the converter is not promised safe to share
	// One plugin cache a worker: tofu does not lock a shared one.
	slots := make(chan int, max(jobs, 1))
	for i := range cap(slots) {
		slots <- i
	}
	for i, m := range corpus.Modules {
		if !strings.Contains(m.Module, only) {
			continue
		}
		wg.Add(1)
		slot := <-slots
		go func() {
			defer wg.Done()
			defer func() { slots <- slot }()
			mp := p
			mp.Cache = filepath.Join(work, fmt.Sprintf("cache-%d", slot))
			found := measure(mp, k, &convert, m, filepath.Join(work, fmt.Sprintf("module-%d", i)))
			mu.Lock()
			defer mu.Unlock()
			examples = append(examples, found...)
		}()
	}
	wg.Wait()
	sort.Slice(examples, func(i, j int) bool {
		return examples[i].Module+"/"+examples[i].Name < examples[j].Module+"/"+examples[j].Name
	})
	report := coverage.Measure(corpus, examples)
	var names []string
	for provider := range types.Providers {
		names = append(names, provider)
	}
	sort.Strings(names)
	for _, provider := range names {
		for _, t := range types.Providers[provider] {
			report.ProviderTypes = append(report.ProviderTypes, coverage.ProviderType{Provider: provider, Type: t, Mapped: gtfo.HasMapping(k, provider, t)})
		}
	}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	all, err := json.MarshalIndent(examples, "", " ")
	if err != nil {
		return err
	}
	for name, content := range map[string][]byte{"report.json": append(b, '\n'), "report.md": []byte(report.Markdown())} {
		if err := os.WriteFile(filepath.Join(out, name), content, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(work, "examples.json"), all, 0o644); err != nil {
		return err
	}
	fmt.Printf("%.1f%% converts; %d examples planned, %d not; details in %s\n", report.Headline, report.ExamplesPlanned, report.ExamplesFailed, filepath.Join(work, "examples.json"))
	// A run that planned little is a broken run, not a low number.
	if report.ExamplesPlanned < minPlanned {
		return fmt.Errorf("%d examples planned, fewer than %d", report.ExamplesPlanned, minPlanned)
	}
	return nil
}

// rewrite writes report.md again from report.json, for a report measured on
// another machine.
func rewrite(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		return err
	}
	var r coverage.Report
	if err := json.Unmarshal(b, &r); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "report.md"), []byte(r.Markdown()), 0o644)
}

// clone fetches a module at its tag, trying again: a lost clone would drop
// the module from the number.
func clone(m coverage.Module, dir string) error {
	var err error
	for try := range 3 {
		time.Sleep(time.Duration(try) * 10 * time.Second)
		os.RemoveAll(dir)
		var out []byte
		if out, err = exec.Command("git", "clone", "-q", "--depth", "1", "--branch", m.Tag, m.Repo, dir).CombinedOutput(); err == nil {
			return nil
		}
		err = fmt.Errorf("clone: %v: %s", err, out)
	}
	return err
}

// measure clones one module at its pinned tag, then plans and converts each
// of its examples.
func measure(p coverage.Planner, k *gtfo.KCC, convert *sync.Mutex, m coverage.Module, dir string) []coverage.Example {
	failed := func(name string, err error) coverage.Example {
		msg := strings.ReplaceAll(err.Error(), dir+string(filepath.Separator), "")
		fmt.Fprintf(os.Stderr, "%s %s: %s\n", m.Module, name, msg)
		return coverage.Example{Module: m.Module, Name: name, Error: msg}
	}
	if err := os.MkdirAll(p.Cache, 0o755); err != nil {
		return []coverage.Example{failed("", err)}
	}
	if err := clone(m, dir); err != nil {
		return []coverage.Example{failed("", err)}
	}
	defer os.RemoveAll(dir)
	dirs, err := filepath.Glob(filepath.Join(dir, "examples", "*"))
	if err != nil {
		return []coverage.Example{failed("", err)}
	}
	var found []coverage.Example
	for _, ex := range dirs {
		if tf, _ := filepath.Glob(filepath.Join(ex, "*.tf")); len(tf) == 0 {
			continue
		}
		name := filepath.Base(ex)
		b, err := p.Plan(context.Background(), ex)
		if err != nil {
			found = append(found, failed(name, err))
			continue
		}
		st, err := gtfo.ParseState(b)
		if err != nil {
			found = append(found, failed(name, err))
			continue
		}
		convert.Lock()
		outcomes := gtfo.Outcomes(st, gtfo.ConvertState(st, k, gtfo.Options{DeletionPolicy: "abandon"}))
		convert.Unlock()
		fmt.Fprintf(os.Stderr, "%s %s: %d resources\n", m.Module, name, len(outcomes))
		found = append(found, coverage.Example{Module: m.Module, Name: name, Outcomes: outcomes})
	}
	return found
}
