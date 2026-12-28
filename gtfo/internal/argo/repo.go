// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package argo reads Argo CD Applications and ApplicationSets from Git and
// writes the Bundt documents that take over what they deploy. It reads commits
// of repositories checked out here, and never a cluster, Argo CD or a network.
package argo

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Repo is a repository checked out here.
type Repo struct {
	URL string
	Dir string

	// trees are its commits, extracted.
	trees map[string]string
	// modules are the Git submodules of a commit, whose files it doesn\'t have.
	modules map[string][]string
}

// repos are the repositories an import may read, by their normal address.
type repos struct {
	by   map[string]*Repo
	work string
}

// normalURL is an address as two spellings of it share it: no user, scheme,
// .git or trailing slash, and a lower-case host.
func normalURL(s string) string {
	s = bare(s)
	if !strings.Contains(s, "://") {
		if user, rest, ok := strings.Cut(s, "@"); ok && !strings.Contains(user, "/") {
			host, p, _ := strings.Cut(rest, ":")
			s = "ssh://" + host + "/" + p
		} else {
			s = "https://" + s
		}
	}
	u, err := url.Parse(s)
	if err != nil {
		return s
	}
	host := strings.ToLower(u.Host)
	if slices.Contains([]string{"22", "80", "443"}, u.Port()) {
		host = strings.TrimSuffix(host, ":"+u.Port())
	}
	return host + strings.TrimSuffix(strings.TrimRight(u.Path, "/"), ".git")
}

func (r *repos) add(address, dir string) error {
	if split(address).unclear {
		return errUnclear
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if _, err := git(abs, "rev-parse", "--git-dir"); err != nil {
		return fmt.Errorf("%s is no Git checkout: %w", dir, err)
	}
	r.by[normalURL(address)] = &Repo{URL: bare(address), Dir: abs, trees: map[string]string{}, modules: map[string][]string{}}
	return nil
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	// A partial clone would fetch what it lacks.
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	out, err := cmd.Output()
	var failed *exec.ExitError
	if errors.As(err, &failed) {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(failed.Stderr)))
	}
	return strings.TrimSpace(string(out)), err
}

var errUnclear = fmt.Errorf("the address of its repository can't be told from a user or a password in it: write it without them")

// at is the commit a targetRevision names and the folder its files are in. HEAD
// is the commit that is checked out; a branch is the remote's, where the checkout
// knows it.
func (r *repos) at(address, revision string) (repo *Repo, commit, tree string, err error) {
	// Two that can't be read are not one.
	if split(address).unclear {
		return nil, "", "", errUnclear
	}
	repo, address = r.by[normalURL(address)], bare(address)
	if repo == nil {
		return nil, "", "", fmt.Errorf("the repository %s is not checked out here: give it with --checkout %s=DIR", address, address)
	}
	names := []string{"HEAD"}
	if revision != "" && revision != "HEAD" {
		names = []string{"refs/remotes/origin/" + revision, "refs/tags/" + revision, revision}
	}
	for _, name := range names {
		commit, err = git(repo.Dir, "rev-parse", "--verify", "--quiet", "--end-of-options", name+"^{commit}")
		if err == nil {
			break
		}
	}
	if err != nil {
		return nil, "", "", fmt.Errorf("the checkout of %s has no revision %s: fetch it, or name a commit, a branch or a tag", address, revision)
	}
	tree, err = repo.extract(commit, r.work)
	return repo, commit, tree, err
}

// extract writes a commit's files under work, once, as Git holds them: no
// attribute leaves one out or changes it, and no filter runs. A link that leads
// out of them is left out, so nothing else on this machine is read.
func (r *Repo) extract(commit, work string) (string, error) {
	if dir := r.trees[commit]; dir != "" {
		return dir, nil
	}
	dir, err := os.MkdirTemp(work, "tree-")
	if err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	list, err := git(r.Dir, "ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return "", err
	}
	type file struct{ mode, id, name string }
	var files []file
	var ids strings.Builder
	for line := range strings.SplitSeq(list, "\x00") {
		meta, name, _ := strings.Cut(line, "\t")
		// Helm may fetch what a schema of values refers to, and Bundt checks it.
		if path.Base(name) == "values.schema.json" {
			continue
		}
		if f := strings.Fields(meta); len(f) == 3 && f[1] == "commit" {
			r.modules[commit] = append(r.modules[commit], name)
		} else if len(f) == 3 && f[1] == "blob" {
			files = append(files, file{f[0], f[2], name})
			ids.WriteString(f[2] + "\n")
		}
	}
	cmd := exec.Command("git", "-C", r.Dir, "cat-file", "--batch")
	cmd.Stdin = strings.NewReader(ids.String())
	// A partial clone would fetch what it lacks.
	cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1")
	out, err := cmd.Output()
	incomplete := fmt.Errorf("the checkout of %s doesn't have all files of %s: clone it without --filter", r.URL, commit)
	if err != nil {
		return "", incomplete
	}
	in := bufio.NewReader(bytes.NewReader(out))
	var links []string
	for _, f := range files {
		head, err := in.ReadString('\n')
		if err != nil {
			return "", incomplete
		}
		words := strings.Fields(head)
		if len(words) != 3 {
			return "", incomplete
		}
		size, err := strconv.Atoi(words[2])
		if err != nil {
			return "", incomplete
		}
		text := make([]byte, size+1) // and the line end after it
		if _, err := io.ReadFull(in, text); err != nil {
			return "", incomplete
		}
		text = text[:size]
		if err := root.MkdirAll(path.Dir(f.name), 0o755); err != nil {
			return "", err
		}
		if f.mode == "120000" {
			links = append(links, f.name)
			err = root.Symlink(string(text), f.name)
		} else {
			err = root.WriteFile(f.name, text, 0o644)
		}
		if err != nil {
			return "", err
		}
	}
	// Each is followed to its end while all are there: one may lead out through
	// another.
	var astray []string
	for _, name := range links {
		if _, err := inside(dir, name); err != nil {
			astray = append(astray, name)
		}
	}
	for _, name := range astray {
		if err := root.Remove(name); err != nil {
			return "", err
		}
	}
	r.trees[commit] = dir
	return dir, nil
}

// inside is a path of a repository as a folder or file of its tree.
func inside(tree, p string) (string, error) {
	clean := path.Clean("/" + p)[1:]
	if clean == "" {
		clean = "."
	}
	if p != "" && strings.HasPrefix(path.Clean(p), "..") {
		return "", fmt.Errorf("the path %s leads out of the repository", p)
	}
	full, err := filepath.EvalSymlinks(filepath.Join(tree, clean))
	if err != nil {
		return "", fmt.Errorf("the repository has no %s at this revision", p)
	}
	real, err := filepath.EvalSymlinks(tree)
	if err != nil {
		return "", err
	}
	if full != real && !strings.HasPrefix(full, real+string(filepath.Separator)) {
		return "", fmt.Errorf("the path %s leads out of the repository", p)
	}
	return full, nil
}
