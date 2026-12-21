// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// runCheck recreates the selected artifacts in an empty directory. In
// particular, no proof cache or edits to the destination can affect replay.
func runCheck(args []string, out io.Writer) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	estate := flags.String("estate", "", estateHelp)
	mapPath := flags.String("map", "import/map.yaml", "the generated map to check")
	base := flags.String("base-dir", "", "the base used to generate the map")
	diagram := flags.Bool("diagram", false, "check the Excalidraw and SVG files beside the map")
	strictOwners := flags.Bool("strict-codeowners", false, "fail on CODEOWNERS mismatches at .gtfo.yaml StackInstance boundaries")
	unitDir := flags.String("units", "", "check all generated unit artifacts in this directory")
	kcc := flags.String("kcc", "", "Config Connector checkout used to generate the unit artifacts")
	states := flags.String("states", "", "directory holding states at <unit path>/terraform.tfstate")
	version := flags.String("version", "", "version passed to gtfo units")
	var getenv, sources, state, crds, ledgers multiFlag
	flags.Var(&getenv, "getenv", "NAME=VALUE for get_env (repeatable)")
	flags.Var(&sources, "source-map", "URL=DIR for an offline module checkout (repeatable)")
	flags.Var(&state, "state", "UNIT=FILE for a state file (repeatable)")
	flags.Var(&crds, "crds", "directory of Config Connector extensions CRDs (repeatable)")
	flags.Var(&ledgers, "ledger", "[UNIT=]ledger.json diagram input (repeatable)")
	if helpRequested(args) {
		flags.SetOutput(out)
		flags.PrintDefaults()
		return nil
	}
	if err := parseFlags(flags, args); err != nil {
		return err
	}
	if *estate == "" || *unitDir != "" && *kcc == "" {
		return fmt.Errorf("--estate is required, and --units requires --kcc")
	}
	shared := []string{"--estate", *estate}
	shared = appendRepeated(shared, "--getenv", getenv)
	shared = appendRepeated(shared, "--source-map", sources)
	structure := append(append([]string{}, shared...), "--out", *mapPath)
	if *base != "" {
		structure = append(structure, "--base-dir", *base)
	}
	var replayed structureReplay
	if err := structureTo(structure, io.Discard, &replayed); err != nil {
		return err
	}
	mapResult := replayed.result
	ownership := mapResult.CodeOwnerFindings(replayed.repository)
	severity := "Warning:"
	if *strictOwners {
		severity = "Error:"
	}
	for _, finding := range ownership {
		fmt.Fprintln(out, severity, finding)
	}
	encoded, err := mapResult.Encode()
	if err != nil {
		return err
	}
	var drift bool
	compare := func(name string, expected []byte) error {
		actual, err := os.ReadFile(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintln(out, "Missing:", name)
		case err != nil:
			return err
		case !bytes.Equal(actual, expected):
			fmt.Fprintln(out, "Changed:", name)
		default:
			return nil
		}
		drift = true
		return nil
	}
	if err := compare(*mapPath, encoded); err != nil {
		return err
	}
	if *diagram || *unitDir != "" {
		scratch, err := os.MkdirTemp("", "gtfo-check-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(scratch)
		mapFile := filepath.Join(scratch, "map.yaml")
		root, err := mapBase(mapResult, *mapPath)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(scratch, root)
		if err != nil {
			return err
		}
		mapResult.Base = filepath.ToSlash(relative)
		b, err := mapResult.Encode()
		if err != nil {
			return err
		}
		if err := os.WriteFile(mapFile, b, 0o600); err != nil {
			return err
		}
		replay := append(shared, "--map", mapFile)
		replay = appendRepeated(replay, "--state", state)
		if *states != "" {
			replay = append(replay, "--states", *states)
		}
		if *diagram {
			if err := cmdDiagram(appendRepeated(append([]string{}, replay...), "--ledger", ledgers), io.Discard); err != nil {
				return err
			}
			for _, ext := range []string{".excalidraw", ".svg"} {
				b, err := os.ReadFile(filepath.Join(scratch, "map"+ext))
				if err != nil {
					return err
				}
				if err := compare(strings.TrimSuffix(*mapPath, filepath.Ext(*mapPath))+ext, b); err != nil {
					return err
				}
			}
		}
		if *unitDir != "" {
			dest := filepath.Join(scratch, "units")
			unitArgs := append(replay, "--kcc", *kcc, "--out", dest)
			unitArgs = appendRepeated(unitArgs, "--crds", crds)
			if *version != "" {
				unitArgs = append(unitArgs, "--version", *version)
			}
			// Partial drafts still produce byte-checkable reports and artifacts.
			if _, err := unitsTo(unitArgs, io.Discard, *unitDir); err != nil {
				return err
			}
			extra, err := checkTree(dest, *unitDir, out, compare)
			if err != nil {
				return err
			}
			drift = drift || extra
		}
	}
	if drift || *strictOwners && len(ownership) != 0 {
		return errBlocked
	}
	fmt.Fprintln(out, "Generated artifacts match.")
	return nil
}

func appendRepeated(args []string, name string, values []string) []string {
	for _, value := range values {
		args = append(args, name, value)
	}
	return args
}

func checkTree(expected, existing string, out io.Writer, compare func(string, []byte) error) (bool, error) {
	want := map[string]bool{}
	if err := filepath.WalkDir(expected, func(p string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(expected, p)
		if err != nil {
			return err
		}
		want[rel] = true
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return compare(filepath.Join(existing, rel), b)
	}); err != nil {
		return false, err
	}
	extra := false
	err := filepath.WalkDir(existing, func(p string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == existing {
			return nil // Missing expected files were already reported.
		}
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(existing, p)
		if err != nil {
			return err
		}
		if !want[rel] {
			fmt.Fprintln(out, "Extra:", p)
			extra = true
		}
		return nil
	})
	return extra, err
}
