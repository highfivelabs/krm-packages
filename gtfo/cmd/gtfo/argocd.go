// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/argo"
)

// cmdArgoCD writes the Bundt documents that take over what Argo CD deploys from
// a repository. It fails when an Application or ApplicationSet is not converted.
func cmdArgoCD(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("argocd", flag.ContinueOnError)
	fs.SetOutput(stdout)
	opt := argo.Options{Checkouts: map[string]string{}, Charts: map[string]string{}, Environments: map[string]argo.Place{}}
	var out, clusters string
	var checkouts, charts, environments multiFlag
	fs.StringVar(&opt.Repo, "repo", "", "a checkout of the repository that holds the Applications")
	fs.StringVar(&opt.URL, "url", "", "its address, as the Applications name it")
	fs.StringVar(&opt.Path, "path", ".", "the folder below which the Applications are")
	fs.StringVar(&opt.Revision, "revision", "HEAD", "the commit, branch or tag to read them at")
	fs.StringVar(&out, "out", "", "a new folder for the import")
	fs.StringVar(&opt.Team, "team", "platform", "the Bundt Team that gets the apps")
	fs.StringVar(&opt.Version, "version", "0.1.0", "the version of the StackTemplates, and of a Package that has none")
	fs.BoolVar(&opt.Existing, "existing-environment", false, "Bundt has the Team, the Clusters and the Environments: write none")
	fs.StringVar(&clusters, "clusters", "", "the clusters Argo CD knows, a YAML list of name, server, labels and annotations: never its cluster Secrets")
	fs.Var(&checkouts, "checkout", "URL=DIR: a checkout of another repository the Applications name (repeatable)")
	fs.Var(&charts, "chart", "REPOSITORY/CHART@VERSION=REPOSITORY@sha256:DIGEST: where Bundt pulls a chart from (repeatable)")
	fs.Var(&environments, "environment", "DESTINATION=ENVIRONMENT@CLUSTER: where a destination of Argo CD, its name or its server, is in Bundt (repeatable)")
	if helpRequested(args) {
		fs.PrintDefaults()
		return nil
	}
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if opt.Repo == "" || opt.URL == "" || out == "" {
		return fmt.Errorf("--repo, --url and --out are required")
	}
	if err := pairs(checkouts, opt.Checkouts, "--checkout"); err != nil {
		return err
	}
	if err := pairs(charts, opt.Charts, "--chart"); err != nil {
		return err
	}
	places := map[string]string{}
	if err := pairs(environments, places, "--environment"); err != nil {
		return err
	}
	for destination, at := range places {
		env, cluster, ok := strings.Cut(at, "@")
		if !ok || env == "" || cluster == "" {
			return fmt.Errorf("--environment %s=%s: write ENVIRONMENT@CLUSTER", destination, at)
		}
		opt.Environments[destination] = argo.Place{Env: env, Cluster: cluster}
	}
	var err error
	if clusters != "" {
		if opt.Clusters, err = argo.ReadClusters(clusters); err != nil {
			return err
		}
	}
	res, err := argo.Import(opt)
	if err != nil {
		return err
	}
	if err := res.Write(out); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s: %d StackInstances, %d Packages and StackTemplates\n", out, len(res.Record), len(res.Catalog))
	for _, e := range res.Left() {
		fmt.Fprintf(stdout, "not converted: %s: %s\n", e.Object, e.Why)
	}
	if commands := res.Commands(out); len(commands) > 0 {
		fmt.Fprintf(stdout, "\nread %s/report.md, then plan it in Bundt; nothing changes until a plan is approved:\n\n%s\n", out, strings.Join(commands, "\n"))
	}
	for _, e := range res.Left() {
		if !strings.HasPrefix(e.Object, "AppProject/") {
			return errBlocked
		}
	}
	return nil
}
