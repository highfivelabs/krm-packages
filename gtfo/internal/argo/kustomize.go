// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package argo

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
)

var kustomizations = []string{"kustomization.yaml", "kustomization.yml", "Kustomization"}

// kustomize renders a folder with the settings of the Application. Bundt runs
// kustomize itself where the folder alone gives the same; an overlay that
// reaches out of its folder is kept as what it gives.
func (im *importer) kustomize(p *part, s doc, dir, tree, clean string, git doc, n *notes) ([]doc, error) {
	settings := asDoc(s["kustomize"])
	if settings["version"] != nil {
		n.warn("kustomize.version has no counterpart: Bundt renders with its own")
	}
	built, err := buildWith(tree, dir, settings)
	if err != nil {
		return nil, err
	}
	children, own := parted(built)
	if len(children) > 0 {
		if len(own) > 0 {
			n.warn("the folder gives %d objects beside its Applications, which are not carried: %s", len(own), strings.Join(namesOf(own), ", "))
		}
		if tree == im.tree {
			im.buildsOn(p.app.id(), dir)
		}
		return children, nil
	}
	p.pkg = &pkg{name: leaf(clean, p.app.name), version: im.opt.Version, objects: own}
	n.waves(own)
	if len(settings) == 0 && !changes(own) {
		if one, err := standsAlone(dir); err == nil && reflect.DeepEqual(one, built) {
			p.pkg.engine, p.pkg.source = "kustomize", git
			return nil, nil
		}
	}
	return nil, im.kept(p, own, n)
}

// buildsOn notes the files that a kustomization takes its objects from, in itself
// and in those it builds on.
func (im *importer) buildsOn(id, dir string) {
	real, err := filepath.EvalSymlinks(im.tree)
	if err != nil {
		return
	}
	seen := map[string]bool{}
	var read func(dir string)
	read = func(dir string) {
		if seen[dir] {
			return
		}
		seen[dir] = true
		for _, name := range kustomizations {
			text, err := os.ReadFile(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			k, err := decodeMap(text)
			if err != nil {
				continue // it was built, so it is none that kustomize reads
			}
			files := slices.Concat(asList(k["resources"]), asList(k["bases"]), asList(k["components"]), asList(k["patchesStrategicMerge"]))
			for _, one := range slices.Concat(asList(k["patches"]), asList(k["patchesJson6902"])) {
				files = append(files, dig(one, "path"))
			}
			for _, one := range files {
				if str(one) == "" {
					continue
				}
				at, err := filepath.EvalSymlinks(filepath.Join(dir, str(one)))
				if err != nil {
					continue // a patch written in its place
				}
				if isDir(at) {
					read(at)
				} else if rel, err := filepath.Rel(real, at); err == nil {
					im.builds[rel] = append(im.builds[rel], id)
				}
			}
		}
	}
	read(dir)
}

// standsAlone builds a copy of the folder, with nothing beside it.
func standsAlone(dir string) ([]doc, error) {
	alone, err := os.MkdirTemp("", "gtfo-alone-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(alone)
	if alone, err = filepath.EvalSymlinks(alone); err != nil {
		return nil, err
	}
	if err := os.CopyFS(filepath.Join(alone, "x"), os.DirFS(dir)); err != nil {
		return nil, err
	}
	return build(alone, filepath.Join(alone, "x"))
}

func build(tree, dir string) ([]doc, error) {
	if err := local(tree, dir, map[string]bool{}); err != nil {
		return nil, err
	}
	out, err := run("kubectl", "kustomize", dir)
	if err != nil {
		return nil, fmt.Errorf("kubectl kustomize fails on its folder: run it there to see why")
	}
	return readDocs(out)
}

// kustomizationKeys are the fields gtfo lets a kustomization have. kustomize
// reads a field in any case, so one that is spelled otherwise is refused.
// generators, transformers and validators are not among them: they can fetch.
var kustomizationKeys = []string{
	"apiVersion", "kind", "metadata", "resources", "bases", "components", "crds", "namePrefix", "nameSuffix", "namespace", "commonLabels", "commonAnnotations", "labels",
	"patches", "patchesStrategicMerge", "patchesJson6902", "images", "replicas", "replacements", "vars", "configurations", "configMapGenerator", "secretGenerator", "generatorOptions",
	"openapi", "sortOptions", "buildMetadata",
}

// inPlace are the fields, at any depth, that hold text and no path.
var inPlace = []string{"literals", "patch", "commonLabels", "commonAnnotations", "labels", "annotations", "metadata", "images", "options", "generatorOptions", "target", "select", "vars", "value"}

// nestedKeys are those below that name a file.
var nestedKeys = []string{"path", "files", "file", "envs", "env"}

// repository is how kustomize spells a repository to clone.
var repository = regexp.MustCompile(`(?i)://|^[\w.-]+@[\w.-]+[:/]|^(git::|gh:|github\.com[/:])|\.git\b|_git/|\?(ref|version|submodules|timeout)=`)

// local refuses a kustomization that would fetch something or read out of its
// repository, in itself or in one it builds on.
func local(tree, dir string, seen map[string]bool) error {
	if seen[dir] {
		return nil
	}
	seen[dir] = true
	for _, name := range kustomizations {
		text, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		k, err := decodeMap(text)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		for _, field := range slices.Sorted(maps.Keys(k)) {
			switch {
			case field == "helmCharts" || field == "helmChartInflationGenerator" || field == "helmGlobals":
				return fmt.Errorf("its kustomization renders a Helm chart, which gtfo doesn't: point the Application at the chart")
			case !slices.Contains(kustomizationKeys, field):
				return fmt.Errorf("its kustomization has the field %q, which gtfo doesn't read", field)
			case slices.Contains(inPlace, field):
				continue
			}
			if err := staysHere(k[field]); err != nil {
				return err
			}
		}
		for _, field := range []string{"resources", "bases", "components", "crds"} {
			for _, one := range asList(k[field]) {
				rel, err := filepath.Rel(tree, filepath.Join(dir, str(one)))
				if err != nil {
					return err
				}
				at, err := inside(tree, filepath.ToSlash(rel))
				if err != nil {
					return fmt.Errorf("its kustomization names %s: %w", bare(str(one)), err)
				}
				if isDir(at) {
					if err := local(tree, at, seen); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// staysHere refuses a path that kustomize would fetch.
func staysHere(v any) error {
	switch v := v.(type) {
	case string:
		if !strings.Contains(v, "\n") && repository.MatchString(v) {
			return fmt.Errorf("its kustomization fetches %s: gtfo reads only what is checked out here", bare(v))
		}
	case []any:
		for _, x := range v {
			if err := staysHere(x); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if i := slices.IndexFunc(slices.Concat(inPlace, nestedKeys), func(w string) bool { return strings.EqualFold(w, k) && w != k }); i >= 0 {
				return fmt.Errorf("its kustomization has the field %q, which gtfo doesn't read", k)
			}
			if slices.Contains(inPlace, k) {
				continue
			}
			if err := staysHere(v[k]); err != nil {
				return err
			}
		}
	}
	return nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// buildWith builds a folder with what an Application sets, written into the
// folder's own kustomization for that time, as Argo CD does.
func buildWith(tree, dir string, settings doc) ([]doc, error) {
	tree, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return nil, err
	}
	if len(settings) == 0 {
		return build(tree, dir)
	}
	var file string
	for _, name := range kustomizations {
		if exists(dir, name) {
			file = filepath.Join(dir, name)
		}
	}
	if file == "" {
		return nil, fmt.Errorf("its folder has no kustomization")
	}
	was, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	k, err := decodeMap(was)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	if err := setOn(k, settings); err != nil {
		return nil, err
	}
	text, err := json.Marshal(k)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(file, text, 0o644); err != nil {
		return nil, err
	}
	out, err := build(tree, dir)
	return out, errors.Join(err, os.WriteFile(file, was, 0o644))
}

// setOn changes a kustomization as kustomize edit does for Argo CD.
func setOn(k, settings doc) error {
	for _, field := range []string{"images", "commonLabels", "commonAnnotations"} {
		if text, err := json.Marshal(settings[field]); err != nil || strings.Contains(string(text), "$") {
			return fmt.Errorf("its kustomize.%s use a variable of Argo CD's build, which gtfo doesn't fill in: write its value", field)
		}
	}
	for _, field := range slices.Sorted(maps.Keys(settings)) {
		v := settings[field]
		switch field {
		case "namePrefix", "nameSuffix", "namespace":
			k[field] = v
		case "commonLabels", "commonAnnotations":
			all := doc{}
			maps.Copy(all, asDoc(k[field]))
			maps.Copy(all, asDoc(v))
			k[field] = all
		case "patches":
			k[field] = slices.Concat(asList(k[field]), asList(v))
		case "replicas":
			for _, one := range asList(v) {
				k[field] = placed(asList(k[field]), asDoc(one))
			}
		case "images":
			for _, one := range asList(v) {
				new := image(str(one))
				if len(new) == 1 {
					return fmt.Errorf("its kustomize.images has %s, which says neither another name nor a tag or digest: kustomize refuses it", scrubbed(str(one)))
				}
				k[field] = placed(asList(k[field]), new)
			}
		case "version":
		default:
			return fmt.Errorf("its kustomize.%s is not read", field)
		}
	}
	return nil
}

// placed puts an entry in the place of the one with its name. A star in an image
// keeps what that one has there.
func placed(list []any, one doc) []any {
	i := slices.IndexFunc(list, func(x any) bool { return dig(x, "name") == one["name"] })
	for _, k := range []string{"newName", "newTag", "digest"} {
		if one[k] != "*" {
			continue
		}
		delete(one, k)
		if i >= 0 && dig(list[i], k) != nil {
			one[k] = dig(list[i], k)
		}
	}
	list = slices.Clone(list)
	if i < 0 {
		return append(list, one)
	}
	list[i] = one
	return list
}

// image is an image of an Application, [old=]new[:tag][@digest], as a
// kustomization has it.
func image(s string) doc {
	out := doc{}
	name, to, both := strings.Cut(s, "=")
	if !both {
		name, to = "", name
	}
	if at := strings.LastIndex(to, "@"); at >= 0 {
		out["digest"], to = to[at+1:], to[:at]
	}
	if at := strings.LastIndex(to, ":"); at > strings.LastIndex(to, "/") {
		out["newTag"], to = to[at+1:], to[:at]
	}
	if out["name"] = to; both {
		out["name"], out["newName"] = name, to
	}
	return out
}
