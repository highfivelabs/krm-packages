// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

const (
	hookAnnotation = "argocd.argoproj.io/hook"
	waveAnnotation = "argocd.argoproj.io/sync-wave"
	sensitiveMark  = "hfl.dev/sensitive-fields"
)

func hookOf(o doc) string {
	h := str(dig(o, "metadata", "annotations", hookAnnotation))
	if h == "Skip" {
		return ""
	}
	return h
}

func isSecret(o doc) bool { return str(o["apiVersion"]) == "v1" && str(o["kind"]) == "Secret" }

// changes reports whether the objects can't go to Bundt as they are: one is a
// hook of Argo CD, holds a value that may be a password, or a text that Bundt
// would evaluate.
func changes(objects []doc) bool {
	return slices.ContainsFunc(objects, func(o doc) bool {
		return hookOf(o) != "" || isSecret(o) && len(asDoc(o["data"]))+len(asDoc(o["stringData"])) > 0 || len(connections(o)) > 0 || evaluated(o)
	})
}

func evaluated(v any) bool {
	switch v := v.(type) {
	case string:
		return strings.Contains(v, "${")
	case map[string]any:
		for k, x := range v {
			if evaluated(k) || evaluated(x) {
				return true
			}
		}
	case []any:
		return slices.ContainsFunc(v, evaluated)
	}
	return false
}

// written is the name of an environment variable of an object that has a
// password written out.
func written(v any) string {
	switch v := v.(type) {
	case map[string]any:
		if name := inEnv(v); name != "" {
			return name
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if name := written(v[k]); name != "" {
				return name
			}
		}
	case []any:
		for _, x := range v {
			if name := written(x); name != "" {
				return name
			}
		}
	}
	return ""
}

// connections are the keys of a ConfigMap whose text may be or hold a password.
func connections(o doc) []string {
	if str(o["kind"]) != "ConfigMap" {
		return nil
	}
	data := asDoc(o["data"])
	var out []string
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if isCredential(k, data[k], false) {
			out = append(out, k)
		}
	}
	return out
}

// kept has Bundt keep what a source gives, as files: without the values of its
// Secrets, which stay on the cluster, and without Argo CD's hooks, which would
// run once more.
func (im *importer) kept(p *part, objects []doc, n *notes) error {
	p.pkg.engine, p.pkg.source, p.pkg.files = "manifests", doc{"stored": true}, map[string]string{}
	p.pkg.objects = nil
	for _, o := range objects {
		called := str(o["kind"]) + "/" + nameOf(o)
		if h := hookOf(o); h != "" {
			n.warn("%s is a hook of Argo CD (%s) and is left out: Bundt would apply it as any other object, and so run it again", called, h)
			continue
		}
		if isSecret(o) && len(asDoc(o["data"]))+len(asDoc(o["stringData"])) > 0 {
			o = maps.Clone(o)
			delete(o, "data")
			delete(o, "stringData")
			n.warn("the values of %s are left out: the Cluster keeps its own", called)
		}
		if name := written(o); name != "" {
			return fmt.Errorf("%s has a password written out in the environment variable %s: move it to a Secret", called, name)
		}
		if keys := connections(o); len(keys) > 0 {
			data, meta := maps.Clone(asDoc(o["data"])), maps.Clone(asDoc(o["metadata"]))
			var marks []string
			for _, k := range keys {
				if strings.ContainsAny(k, `.,[]" `) {
					return fmt.Errorf("%s holds a password in %s, whose name can't be marked sensitive: move it to a Secret", called, k)
				}
				delete(data, k)
				marks = append(marks, "data."+k)
			}
			annotations := doc{}
			maps.Copy(annotations, asDoc(meta["annotations"]))
			if had := str(annotations[sensitiveMark]); had != "" {
				marks = append(strings.Split(had, ","), marks...)
			}
			annotations[sensitiveMark] = strings.Join(marks, ",")
			o = maps.Clone(o)
			meta["annotations"], o["data"], o["metadata"] = annotations, data, meta
			n.warn("%s holds a password in %s, which is left out: the Cluster keeps its own", called, strings.Join(keys, ", "))
		}
		text, err := gtfo.MarshalDocs([]map[string]any{gtfo.Literal(o)})
		if err != nil {
			return err
		}
		name := strings.Trim(notName.ReplaceAllString(strings.ToLower(str(o["kind"])+"-"+nameOf(o)), "-"), "-.")
		for i := 2; p.pkg.files[name+".yaml"] != ""; i++ {
			name = fmt.Sprintf("%s-%d", strings.TrimSuffix(name, fmt.Sprintf("-%d", i-1)), i)
		}
		p.pkg.files[name+".yaml"] = string(text)
		p.pkg.objects = append(p.pkg.objects, o)
	}
	if len(p.pkg.files) == 0 {
		return fmt.Errorf("it gives nothing but hooks of Argo CD")
	}
	p.pkg.tree = digestText(p.pkg.files)
	return nil
}

func digestText(files map[string]string) string {
	h := sha256.New()
	for _, k := range slices.Sorted(maps.Keys(files)) {
		fmt.Fprintf(h, "%d %s %d %s", len(k), k, len(files[k]), files[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// digestOf is the digest of a folder's files.
func digestOf(dir string) (string, error) {
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() {
			return err
		}
		b, err := os.ReadFile(p)
		files[strings.TrimPrefix(p, dir)] = string(b)
		return err
	})
	return digestText(files), err
}
