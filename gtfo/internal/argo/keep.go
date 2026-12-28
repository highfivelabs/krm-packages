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
	// lastApplied is where kubectl keeps the whole object, a Secret's values too.
	lastApplied = "kubectl.kubernetes.io/last-applied-configuration"
	// skipped is the hook of an object that Argo CD never applies.
	skipped = "Skip"
)

func hookOf(o doc) string {
	return str(dig(o, "metadata", "annotations", hookAnnotation))
}

func isSecret(o doc) bool { return str(o["apiVersion"]) == "v1" && str(o["kind"]) == "Secret" }

// changes reports whether the objects can't go to Bundt as they are: one is a
// hook of Argo CD, holds a value that may be a password, or a text that Bundt
// would evaluate, or needs an id.
func changes(objects []doc) bool {
	if ids, err := nameless(objects); err != nil || len(ids) > 0 {
		return true
	}
	return slices.ContainsFunc(objects, func(o doc) bool {
		return hookOf(o) != "" || dig(o, "metadata", "annotations", lastApplied) != nil || isSecret(o) && len(asDoc(o["data"]))+len(asDoc(o["stringData"])) > 0 || len(connections(o)) > 0 || evaluated(o)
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

// connections are the keys of a ConfigMap whose text may be or hold a password.
func connections(o doc) []string {
	if str(o["kind"]) != "ConfigMap" {
		return nil
	}
	data := asDoc(o["data"])
	var out []string
	for _, k := range slices.Sorted(maps.Keys(data)) {
		if isCredential(k, data[k], outside) {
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
	ids, err := nameless(objects)
	if err != nil {
		return err
	}
	n.warn("Bundt keeps its objects as files. Read them for a password before you plan them")
	if len(ids) > 0 {
		n.warn("some of its objects of one kind have no %s: each of those gets one in the files", idAnnotation)
	}
	for i, o := range objects {
		called := str(o["kind"]) + "/" + nameOf(o)
		if hookOf(o) == skipped {
			n.warn("%s is left out: Argo CD never applies it (its hook is Skip)", called)
			continue
		}
		if h := hookOf(o); h != "" {
			n.warn("%s is a hook of Argo CD (%s) and is left out: Bundt would apply it as any other object, and so run it again", called, h)
			continue
		}
		o = copied(o).(doc)
		if annotations := asDoc(dig(o, "metadata", "annotations")); annotations != nil {
			delete(annotations, lastApplied)
		}
		if id := ids[i]; id != "" {
			meta := asDoc(o["metadata"])
			annotations := asDoc(meta["annotations"])
			if annotations == nil {
				annotations = doc{}
			}
			annotations[idAnnotation], meta["annotations"] = id, annotations
		}
		if isSecret(o) && len(asDoc(o["data"]))+len(asDoc(o["stringData"])) > 0 {
			delete(o, "data")
			delete(o, "stringData")
			n.warn("the values of %s are left out: the Cluster keeps its own", called)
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
		if where := written(o); where != "" {
			why := fmt.Errorf("%s may have a password written out, which would be in the files Bundt keeps: move it to a Secret (%s)", called, where)
			if len(ids) > 0 {
				why = fmt.Errorf("%w. Bundt keeps the files since some objects of one kind have no %s: once each has one in the repository, it may be able to read them there", why, idAnnotation)
			}
			return why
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

// digestOf is the digest of a folder's files. A link counts for what it gives.
func digestOf(dir string) (string, error) {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return digestIn(real, nil)
}

// digestIn is digestOf for a folder reached through those above it. A link back
// to one of them gives nothing new.
func digestIn(dir string, above []string) (string, error) {
	above = append(slices.Clone(above), dir)
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		name := strings.TrimPrefix(p, dir)
		if err != nil || e.IsDir() {
			return err
		}
		if isDir(p) {
			to, err := filepath.EvalSymlinks(p)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(append(slices.Clone(above), filepath.Dir(p)), func(a string) bool { return a == to || strings.HasPrefix(a, to+string(filepath.Separator)) }) {
				files[name] = "a link to a folder it is in"
				return nil
			}
			files[name], err = digestIn(to, append(slices.Clone(above), filepath.Dir(p)))
			return err
		}
		b, err := os.ReadFile(p)
		files[name] = string(b)
		return err
	})
	return digestText(files), err
}
