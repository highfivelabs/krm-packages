// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type doc = map[string]any

// app is one Application, written or generated.
type app struct {
	name, namespace string
	// parent is the app of apps or ApplicationSet it comes from, and file the
	// file it was read in.
	parent, file string
	spec         doc
	annotations  doc
	// within is the destination of the app of apps it comes from, where that is
	// another cluster: to the Argo CD there, its own cluster is that one.
	within doc
}

func (a app) id() string { return called("Application", a.namespace, a.name) }

// called is a document as the ledger names it.
func called(words ...string) string {
	return strings.Join(slices.DeleteFunc(words, func(s string) bool { return s == "" }), "/")
}

// declared are the documents of Argo CD in a tree.
type declared struct {
	apps, sets, others []doc
	file               map[string]string
	// twice are those that another file declares too.
	twice []Entry
}

func kindOf(d doc) string {
	if strings.HasPrefix(str(d["apiVersion"]), "argoproj.io/") {
		return str(d["kind"])
	}
	return ""
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func asDoc(v any) doc {
	d, _ := v.(map[string]any)
	return d
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func dig(v any, keys ...string) any {
	for _, k := range keys {
		v = asDoc(v)[k]
	}
	return v
}

func nameOf(d doc) string      { return str(dig(d, "metadata", "name")) }
func namespaceOf(d doc) string { return str(dig(d, "metadata", "namespace")) }

func isYAML(name string) bool {
	return slices.Contains([]string{".yaml", ".yml", ".json"}, strings.ToLower(filepath.Ext(name)))
}

// scan finds the documents of Argo CD in the files below a folder. A chart's
// templates are no YAML, and what they give is read where an Application points
// at the chart.
func scan(tree, under string) (declared, error) {
	out := declared{file: map[string]string{}}
	root, err := inside(tree, under)
	if err != nil {
		return out, err
	}
	base, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return out, err
	}
	err = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(filepath.Dir(p), "Chart.yaml")); err == nil && e.Name() == "templates" {
				return fs.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || !isYAML(p) {
			return nil
		}
		text, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !bytes.Contains(text, []byte("argoproj.io/")) {
			return nil
		}
		docs, err := readDocs(text)
		rel, relErr := filepath.Rel(base, p)
		if relErr != nil {
			return relErr
		}
		if err != nil {
			out.others = append(out.others, doc{"kind": "File", "metadata": doc{"name": rel}, "why": err.Error()})
		}
		out.sort(docs, rel)
		return nil
	})
	return out, err
}

func (d *declared) sort(docs []doc, file string) {
	for _, one := range docs {
		if kindOf(one) == "" {
			continue
		}
		id := called(str(one["kind"]), namespaceOf(one), nameOf(one))
		if first := d.file[id]; first != "" {
			d.twice = append(d.twice, Entry{Object: id, File: file, Why: "its name is taken by the one in " + first + ", which is read: import the folder of one of them with --path"})
			continue
		}
		d.file[id] = file
		switch kindOf(one) {
		case "Application":
			d.apps = append(d.apps, one)
		case "ApplicationSet":
			d.sets = append(d.sets, one)
		default:
			d.others = append(d.others, one)
		}
	}
}
