// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package gtfo

import (
	"os"
	"path/filepath"
	"testing"
)

// A rerun into the same directory leaves none of an earlier run's manifests
// behind, and removes nothing gtfo did not write.
func TestWriteDropsAnEarlierRunsFiles(t *testing.T) {
	obj := func(name string) *Object {
		return &Object{Kind: "StorageBucket", Obj: map[string]any{"apiVersion": "v1", "kind": "StorageBucket", "metadata": map[string]any{"name": name}}}
	}
	bundle := func(names ...string) *Bundle {
		b := &Bundle{}
		for _, n := range names {
			b.Components = append(b.Components, &Component{Name: n, Package: n, Objects: []*Object{obj(n)}})
		}
		return b
	}
	dir := t.TempDir()
	if err := Write(dir, &Result{}, bundle("a", "b"), ""); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(dir, "packages", "b", "manifests", "mine.yaml")
	if err := os.WriteFile(mine, []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := bundle("a")
	if err := Write(dir, &Result{}, second, ""); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(dir, "packages", "b", "manifests", "000-storagebucket-b.yaml")
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("the dropped object is still in its Package: %v", err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Errorf("a file gtfo did not write is gone: %v", err)
	}
	if len(second.Removed) != 1 {
		t.Errorf("removed %v", second.Removed)
	}

	// An output an earlier gtfo wrote has no record of its files.
	if err := Write(dir, &Result{}, bundle("a", "c"), ""); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, writtenRecord)); err != nil {
		t.Fatal(err)
	}
	if err := Write(dir, &Result{}, bundle("a"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "packages", "c")); !os.IsNotExist(err) {
		t.Errorf("the older run's Package is still there: %v", err)
	}
}
