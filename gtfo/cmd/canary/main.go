// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Canary produces the public Terraform usage and canary kind rankings.
package main

import (
	"cmp"
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

const kindLimit = 40

var observationHeader = []string{"source", "sample", "terraform_type", "count"}

type typeCount struct {
	cloud, terraform string
	survey, gallery  int
}

func (c typeCount) total() int { return c.survey + c.gallery }

type kindCount struct {
	cloud           string
	ref             gtfo.KindRef
	survey, gallery int
	rank            int
	types           []string
}

func (c kindCount) total() int { return c.survey + c.gallery }

func main() {
	dir := flag.String("dir", "../docs/canary", "directory holding the public canary data")
	report := flag.String("report", "kinds.csv", "report to write to stdout (kinds.csv, terraform-types.csv or observations.csv)")
	checkouts := flag.String("checkouts", "", "pinned module checkout cache for observations.csv")
	flag.Parse()

	log.SetFlags(0)
	var err error
	if *report == "observations.csv" {
		err = collect(*dir, *checkouts, os.Stdout)
	} else {
		err = generate(*dir, *report, os.Stdout)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func readCSV(r io.Reader, header []string) ([][]string, error) {
	reader := csv.NewReader(r)
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 || !slices.Equal(rows[0], header) {
		return nil, fmt.Errorf("expected CSV header %s", strings.Join(header, ","))
	}
	return rows[1:], nil
}

func readFile(dir, name string, header []string) ([][]string, error) {
	path := filepath.Join(dir, name)
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	rows, err := readCSV(file, header)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return rows, nil
}

func cloudOf(tfType string) string {
	provider, _, _ := strings.Cut(tfType, "_")
	switch provider {
	case "aws":
		return "aws"
	case "azurerm", "azapi":
		return "azure"
	case "google":
		return "gcp"
	default:
		return ""
	}
}

func readObservations(r io.Reader) ([]typeCount, error) {
	rows, err := readCSV(r, observationHeader)
	if err != nil {
		return nil, err
	}
	seen := map[[3]string]bool{}
	counts := map[string]*typeCount{}
	for _, row := range rows {
		source, sample, terraform := row[0], row[1], row[2]
		n, err := strconv.Atoi(row[3])
		key := [3]string{source, sample, terraform}
		if err != nil || n <= 0 || seen[key] || sample == "" || terraform == "" || (source != "survey" && source != "gallery") {
			return nil, fmt.Errorf("invalid or duplicate observation %q", row)
		}
		seen[key] = true
		cloud := cloudOf(terraform)
		if cloud == "" || gtfo.NotAResource(terraform) {
			continue
		}
		if counts[terraform] == nil {
			counts[terraform] = &typeCount{cloud: cloud, terraform: terraform}
		}
		if source == "survey" {
			counts[terraform].survey += n
		} else {
			counts[terraform].gallery += n
		}
	}
	var result []typeCount
	for _, count := range counts {
		result = append(result, *count)
	}
	slices.SortFunc(result, func(a, b typeCount) int {
		return cmp.Or(cmp.Compare(a.cloud, b.cloud), cmp.Compare(b.total(), a.total()), cmp.Compare(a.terraform, b.terraform))
	})
	return result, nil
}

func kindID(ref gtfo.KindRef) string { return ref.Group + "/" + ref.Kind }

func targetID(ref gtfo.KindRef) string {
	if ref.Field == "" {
		return kindID(ref)
	}
	return kindID(ref) + "#" + ref.Field
}

// Distinct targets are ambiguous even if they share a kind name. A controller
// extension and upstream controller may advertise the same target.
func selectKind(refs []gtfo.KindRef) (gtfo.KindRef, string) {
	if len(refs) == 0 {
		return gtfo.KindRef{}, "unmapped"
	}
	best := refs[0]
	for _, ref := range refs[1:] {
		if targetID(ref) != targetID(best) {
			return gtfo.KindRef{}, "ambiguous"
		}
		if strings.HasSuffix(best.Owner, "-extensions") && !strings.HasSuffix(ref.Owner, "-extensions") {
			best = ref
		}
	}
	if best.Field != "" {
		return best, "field"
	}
	return best, "object"
}

func rankKinds(types []typeCount, lookup func(string) []gtfo.KindRef, excluded map[string]bool, limit int) []kindCount {
	counts := map[string]*kindCount{}
	for _, count := range types {
		ref, status := selectKind(lookup(count.terraform))
		if (status != "object" && status != "field") || excluded[kindID(ref)] {
			continue
		}
		key := count.cloud + "/" + kindID(ref)
		if counts[key] == nil {
			counts[key] = &kindCount{cloud: count.cloud, ref: ref}
		}
		kind := counts[key]
		if (kind.ref.Field != "" && ref.Field == "") ||
			(kind.ref.Field == ref.Field && strings.HasSuffix(kind.ref.Owner, "-extensions") && !strings.HasSuffix(ref.Owner, "-extensions")) {
			kind.ref = ref
		}
		kind.survey += count.survey
		kind.gallery += count.gallery
		kind.types = append(kind.types, count.terraform)
	}

	var sorted []kindCount
	for _, count := range counts {
		slices.Sort(count.types)
		sorted = append(sorted, *count)
	}
	slices.SortFunc(sorted, func(a, b kindCount) int {
		return cmp.Or(cmp.Compare(a.cloud, b.cloud), cmp.Compare(b.total(), a.total()), cmp.Compare(kindID(a.ref), kindID(b.ref)))
	})
	var result []kindCount
	ranks := map[string]int{}
	for _, count := range sorted {
		ranks[count.cloud]++
		if ranks[count.cloud] <= limit {
			count.rank = ranks[count.cloud]
			result = append(result, count)
		}
	}
	return result
}

var mappingHeader = []string{"terraform_type", "owner", "api_group", "kind", "field", "reason"}

func registryLookup(dir string) (func(string) []gtfo.KindRef, error) {
	rows, err := readFile(dir, "mappings.csv", mappingHeader)
	if err != nil {
		return nil, err
	}
	overrides := map[string]gtfo.KindRef{}
	for _, row := range rows {
		tfType := row[0]
		if _, duplicate := overrides[tfType]; duplicate || cloudOf(tfType) == "" || row[1] == "" || row[2] == "" || row[3] == "" || row[5] == "" {
			return nil, fmt.Errorf("invalid or duplicate mapping %q", row)
		}
		overrides[tfType] = gtfo.KindRef{Owner: row[1], Group: row[2], Kind: row[3], Field: row[4]}
	}
	return func(tfType string) []gtfo.KindRef {
		if ref, ok := overrides[tfType]; ok {
			return []gtfo.KindRef{ref}
		}
		return gtfo.Kinds(tfType, "")
	}, nil
}

func generate(dir, report string, out io.Writer) error {
	file, err := os.Open(filepath.Join(dir, "observations.csv"))
	if err != nil {
		return err
	}
	defer file.Close()
	types, err := readObservations(file)
	if err != nil {
		return err
	}
	lookup, err := registryLookup(dir)
	if err != nil {
		return err
	}

	switch report {
	case "terraform-types.csv":
		return writeTypes(out, types, lookup)
	case "kinds.csv":
		return writeKinds(out, dir, types, lookup)
	default:
		return fmt.Errorf("unknown report %q", report)
	}
}

func writeTypes(out io.Writer, types []typeCount, lookup func(string) []gtfo.KindRef) error {
	rows := [][]string{{"cloud", "rank", "terraform_type", "survey_count", "gallery_count", "total", "mapping", "owner", "api_group", "kind", "field", "registry_candidates"}}
	ranks := map[string]int{}
	for _, count := range types {
		ranks[count.cloud]++
		ref, status := selectKind(lookup(count.terraform))
		var candidates []string
		for _, candidate := range gtfo.Kinds(count.terraform, "") {
			candidates = append(candidates, candidate.Owner+":"+targetID(candidate))
		}
		slices.Sort(candidates)
		rows = append(rows, []string{count.cloud, strconv.Itoa(ranks[count.cloud]), count.terraform,
			strconv.Itoa(count.survey), strconv.Itoa(count.gallery), strconv.Itoa(count.total()), status,
			ref.Owner, ref.Group, ref.Kind, ref.Field, strings.Join(slices.Compact(candidates), " ")})
	}
	return csv.NewWriter(out).WriteAll(rows)
}

var estimateHeader = []string{"api_group", "kind", "usd_low", "usd_high", "minutes_low", "minutes_high", "cadence", "estimate_basis"}

func writeKinds(out io.Writer, dir string, types []typeCount, lookup func(string) []gtfo.KindRef) error {
	estimates, err := readFile(dir, "estimates.csv", estimateHeader)
	if err != nil {
		return err
	}
	byKind := map[string][]string{}
	excluded := map[string]bool{}
	for _, estimate := range estimates {
		id := estimate[0] + "/" + estimate[1]
		if byKind[id] != nil {
			return fmt.Errorf("duplicate estimate for %s", id)
		}
		byKind[id] = estimate[2:]
		excluded[id] = estimate[6] == "excluded"
	}
	rows := [][]string{{"cloud", "rank", "owner", "api_group", "kind", "survey_count", "gallery_count", "total", "terraform_types",
		"estimated_usd_low", "estimated_usd_high", "estimated_minutes_low", "estimated_minutes_high", "cadence", "estimate_basis"}}
	for _, kind := range rankKinds(types, lookup, excluded, kindLimit) {
		estimate := byKind[kindID(kind.ref)]
		if estimate == nil {
			return fmt.Errorf("missing estimate for %s", kindID(kind.ref))
		}
		if !validEstimate(estimate) {
			return fmt.Errorf("invalid estimate for %s: %q", kindID(kind.ref), estimate)
		}
		row := []string{kind.cloud, strconv.Itoa(kind.rank), kind.ref.Owner, kind.ref.Group, kind.ref.Kind,
			strconv.Itoa(kind.survey), strconv.Itoa(kind.gallery), strconv.Itoa(kind.total()), strings.Join(kind.types, " ")}
		rows = append(rows, append(row, estimate...))
	}
	return csv.NewWriter(out).WriteAll(rows)
}

func validEstimate(row []string) bool {
	var values [4]float64
	for i := range values {
		value, err := strconv.ParseFloat(row[i], 64)
		if err != nil || math.IsInf(value, 0) {
			return false
		}
		values[i] = value
	}
	costLow, costHigh, timeLow, timeHigh := values[0], values[1], values[2], values[3]
	return costLow >= 0 && costHigh >= costLow && timeLow > 0 && timeHigh >= timeLow && row[5] != "" &&
		(row[4] == "continuous" || row[4] == "weekly" || row[4] == "upgrade-only")
}
