// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Command gtfo turns a Terraform state, or a scan of what is in Google
// Cloud, into Config Connector objects that adopt the resources as they
// are, and into the Bundt documents that hold them. See gtfo/README.md.
//
//	gtfo state  --kcc DIR --state terraform.tfstate --out DIR [bundt flags]
//	gtfo terragrunt --kcc DIR --estate DIR --states DIR --out DIR [bundt flags]
//	gtfo krm    --krm DIR|FILE --out DIR [bundt flags]
//	gtfo argocd --repo DIR --url URL --out DIR
//	gtfo names  --assets assets.json
//	gtfo compare A.yaml B.yaml
//	gtfo compose --kcc DIR --state terraform.tfstate --out DIR
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	args := os.Args[1:]
	if args[0] == "help" && len(args) > 1 {
		args = append([]string{args[1]}, args[2:]...)
		i := 1
		if args[0] == "structure" && len(args) > 1 && args[1] == "diagram" {
			i++
		}
		args = args[:i]
		args = append(args, "--help")
	}
	var err error
	switch args[0] {
	case "state":
		err = cmdState(args[1:])
	case "terragrunt":
		err = cmdTerragrunt(args[1:])
	case "structure":
		err = cmdStructure(args[1:])
	case "bundle":
		err = runBundle(args[1:], os.Stdout)
	case "check":
		err = runCheck(args[1:], os.Stdout)
	case "units":
		var bad int
		if bad, err = cmdUnits(args[1:]); err == nil && bad > 0 {
			os.Exit(1)
		}
	case "ledger":
		err = cmdLedger(args[1:])
	case "krm":
		err = cmdKRM(args[1:])
	case "argocd":
		err = cmdArgoCD(args[1:], os.Stdout)
	case "names":
		err = cmdNames(args[1:])
	case "synth":
		err = cmdSynth(args[1:])
	case "compose":
		var bad int
		bad, err = cmdCompose(args[1:])
		if err == nil && bad > 0 {
			os.Exit(1)
		}
	case "compare":
		var n int
		n, err = cmdCompare(args[1:])
		if err == nil && n > 0 {
			os.Exit(1)
		}
	default:
		usage()
	}
	if errors.Is(err, errBlocked) {
		os.Exit(1)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gtfo:", err)
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  gtfo state   --kcc DIR --state FILE --out DIR [--root DIR --tfvars FILE --catalog DIR --modules-json FILE] [--name N --team T --env E --target T --namespace NS --version V --kcc-version V]
  gtfo terragrunt --kcc DIR --estate DIR [--states DIR] [--state UNIT=FILE] [--source-map URL=DIR] [--getenv NAME=VALUE] [--modules-json UNIT=FILE] --out DIR [same Bundt flags]
                     (a Terragrunt estate, read statically: each unit's state, its module calls graduated to catalog charts)
  gtfo structure --estate DIR [--map FILE] [--out FILE] [--base-dir DIR] [--getenv NAME=VALUE]
                     (import a unit or a tree, read statically, into import/map.yaml: a Component per unit, a Package per
                      module source, a StackTemplate and StackInstance per stack. The map is the import's state: run again on
                      another unit or a parent directory and it grows, keeping your edits and applying its overrides;
                      exit 1 when a finding is left)
  gtfo structure diagram [--map FILE] [--out PATH] [--estate DIR] [--states DIR] [--state UNIT=FILE] [--source-map URL=DIR]
                     [--ledger [UNIT=]FILE] [--getenv NAME=VALUE] [--json]
                     (the map as PATH.excalidraw and PATH.svg, beside the map by default; each unit's resources come from its
                     state, with live IDs, else from --ledger, else from the module --estate finds; --json prints the same structure)
  gtfo bundle --estate DIR --out DIR [--kcc DIR --states DIR --state UNIT=FILE --diagram]
                     (generate a versioned import bundle from source and .gtfo.yaml files)
  gtfo check --estate DIR [--map FILE] [--diagram] [--units DIR --kcc DIR] [--strict-codeowners]
                     (regenerate the map and selected outputs from source and .gtfo.yaml files; exit 1 on drift)
  gtfo krm     --krm DIR|FILE --out DIR [same Bundt flags]
  gtfo argocd  --repo DIR --url URL --out DIR [--path DIR --revision REV --clusters FILE --checkout URL=DIR --chart CHART@VERSION=REPOSITORY@DIGEST
                     --environment DESTINATION=ENVIRONMENT@CLUSTER --team T --version V --existing-environment]
                     (Argo CD Applications and ApplicationSets, read from commits in Git: a StackTemplate for each app of apps
                      and ApplicationSet, a Component for each Application; exit 1 when one is not converted)
  gtfo synth   --root DIR --tfvars FILE --out STATE [--terraform BIN --project P]
                     (a synthetic state: Terraform plans the root module offline, repeatedly)
  gtfo names   --assets FILE      (full resource names for config-connector export)
  gtfo compare A.yaml B.yaml      (exit 1 when they differ)
  gtfo units --kcc DIR --map FILE [--estate DIR] [--states DIR] [--state UNIT=FILE] [--source-map URL=DIR] [--getenv NAME=VALUE] [--version V] --out DIR
                     (one chart per Package of the map, proved against each unit's state: values from the module's variables, secrets as references, the module's outputs;
                      and bundt/<stack>.yaml, a StackTemplate wired between Components and a StackInstance of literals, with bundt/wiring/<stack>.yaml to drop the literals)
  gtfo ledger --kcc DIR --map FILE [--states DIR] [--state UNIT=FILE] [--charts DIR] --out DIR
                     (the estate's ledger: every instance of every unit's state, its Component in the map, and its place in the Package's chart)
  gtfo compose --kcc DIR --state FILE --out DIR [--single NAME] [--call C]... [--prefix P --env E --code-name M --version V]
  gtfo compose --kcc DIR (--fleet MANIFEST | --state FILE --state FILE...) --out DIR [--provider-schema FILE]... [--min-instances N] [--single NAME] [--call C]...
  gtfo compose --kcc DIR [--fleet MANIFEST | --state FILE...] --source MODULE_DIR --out DIR   (the module's source as evidence; with no states, from the source alone)
                     (author a chart per call from the state: ChartSpec, chart, and a zero-diff check; exit 1 when one is not proven)`)
	os.Exit(2)
}

type bundtFlags struct {
	opt       gtfo.BundtOptions
	out       string
	abandon   bool
	providers multiFlag
	// azurePolicy is --azure-reconcile-policy.
	azurePolicy string
}

func (b *bundtFlags) register(fs *flag.FlagSet, team, env string) {
	fs.StringVar(&b.out, "out", "", "output directory")
	fs.StringVar(&b.opt.Name, "name", "", "the StackTemplate's and StackInstance's name (default: the state file's directory)")
	fs.StringVar(&b.opt.Team, "team", team, "the Team that owns the StackInstance and the Environment")
	fs.StringVar(&b.opt.Env, "env", env, "the Environment")
	fs.StringVar(&b.opt.Target, "target", "infra", "the Environment's Cluster, the one running Config Connector")
	fs.StringVar(&b.opt.Namespace, "namespace", "", "the Environment's namespace (default: <team>-<env>)")
	fs.StringVar(&b.opt.Version, "version", "0.1.0", "the Packages' and the StackTemplate's version")
	fs.StringVar(&b.opt.KCCVersion, "kcc-version", "1.160.0", "the Config Connector version the Environment pins")
	fs.BoolVar(&b.opt.Existing, "existing-environment", false, "Bundt has the Environment, its Team and its Cluster already (hosted Bundt always does): write none of them, and pin no provider; needs --namespace, one that Environment owns")
	fs.Var(&b.providers, "provider", "NAME=VERSION: another provider the Environment pins, by Bundt's name (hfl.kcc-extensions, aws.ack-organizations, hfl.ack-extensions; repeatable)")
	fs.BoolVar(&b.abandon, "abandon", true, "write deletion-policy abandon on every object")
	fs.StringVar(&b.azurePolicy, "azure-reconcile-policy", "", "ASO's reconcile policy on every Azure object: skip (read only: no write, no delete), detach-on-delete (the default with --abandon) or manage (the default without)")
}

func (b *bundtFlags) finish(defaultName string) error {
	if b.out == "" {
		return fmt.Errorf("--out is required")
	}
	if b.opt.Name == "" {
		b.opt.Name = defaultName
	}
	b.opt.Name = strings.Trim(strings.ToLower(b.opt.Name), "-")
	if b.opt.Existing && b.opt.Namespace == "" {
		return fmt.Errorf("--existing-environment needs --namespace: one that Environment %s/%s owns", b.opt.Team, b.opt.Env)
	}
	if b.opt.Namespace == "" {
		b.opt.Namespace = b.opt.Team + "-" + b.opt.Env
	}
	switch b.azurePolicy {
	case "", "skip", "detach-on-delete", "manage":
	default:
		return fmt.Errorf("--azure-reconcile-policy %q: want skip, detach-on-delete or manage", b.azurePolicy)
	}
	b.opt.Providers = map[string]string{}
	for _, p := range b.providers {
		n, v, ok := strings.Cut(p, "=")
		if !ok || n == "" || v == "" {
			return fmt.Errorf("--provider %q: want NAME=VERSION", p)
		}
		b.opt.Providers[n] = v
	}
	return nil
}

func (b *bundtFlags) convOpt() gtfo.Options {
	o := gtfo.Options{DeletionPolicy: "delete", AzureReconcilePolicy: b.azurePolicy}
	if b.abandon {
		o.DeletionPolicy = "abandon"
	}
	return o
}

func cmdState(args []string) error {
	fs := flag.NewFlagSet("state", flag.ExitOnError)
	var kccDir, statePath, root, catalog, modulesJSON string
	var tfvars, crds multiFlag
	fs.Var(&crds, "crds", "a directory of config-connector-extensions CRDs (its config/crds), for the kinds Config Connector lacks (repeatable; default: the catalog's crds/config-connector-extensions)")
	fs.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	fs.StringVar(&statePath, "state", "", "a Terraform state, format 4 (terraform state pull)")
	fs.StringVar(&root, "root", "", "the root module's directory: its module calls graduate to components of the catalog's charts where one ports the module and its render matches the state")
	fs.Var(&tfvars, "tfvars", "a tfvars file with the root module's variables (repeatable)")
	fs.StringVar(&catalog, "catalog", "", "the catalog repository's root (default: the directory above gtfo/, found from the working directory)")
	fs.StringVar(&modulesJSON, "modules-json", "", "terraform init's .terraform/modules/modules.json (default: under --root when there)")
	var b bundtFlags
	b.register(fs, "platform", "imported")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if kccDir == "" || statePath == "" {
		return fmt.Errorf("--kcc and --state are required")
	}
	abs, _ := filepath.Abs(statePath)
	if err := b.finish(filepath.Base(filepath.Dir(abs))); err != nil {
		return err
	}
	k, err := loadKCC(kccDir, crds)
	if err != nil {
		return err
	}
	st, err := gtfo.ReadState(statePath)
	if err != nil {
		return err
	}
	res := gtfo.ConvertState(st, k, b.convOpt())
	if root != "" {
		if catalog == "" {
			catalog = findCatalog()
		}
		g, err := gtfo.Graduate(res, st, gtfo.GraduateOptions{Catalog: catalog, Root: root, Tfvars: tfvars, ModulesJSON: modulesJSON, Namespace: b.opt.Namespace})
		if err != nil {
			return err
		}
		b.opt.Graduation = g
	}
	bundle := gtfo.Group(res.Objects, b.opt)
	hdr := fmt.Sprintf("From the Terraform state `%s` (Terraform %s), with Config Connector's kinds from `%s`.", statePath, st.TerraformVersion, kccDir)
	if err := gtfo.Write(b.out, res, bundle, hdr); err != nil {
		return err
	}
	// One state, one Component: the ledger's partition is the trivial one.
	led := gtfo.BuildLedger(st, res, filepath.Base(statePath))
	led.Assign(&gtfo.StructureMap{Stacks: []*gtfo.MapStack{{Name: b.opt.Name, Environment: b.opt.Env,
		Components: []*gtfo.MapComponent{{Name: "root", Units: []string{filepath.Base(statePath)}}}}}})
	if err := gtfo.WriteLedger(b.out, led); err != nil {
		return err
	}
	return b.planned(os.Stdout, res, bundle)
}

func cmdKRM(args []string) error {
	fs := flag.NewFlagSet("krm", flag.ExitOnError)
	var in string
	fs.StringVar(&in, "krm", "", "Config Connector YAML: config-connector export's or bulk-export's output")
	var b bundtFlags
	b.register(fs, "platform", "imported")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if in == "" {
		return fmt.Errorf("--krm is required")
	}
	if err := b.finish("scanned"); err != nil {
		return err
	}
	docs, err := gtfo.ReadKRM(in)
	if err != nil {
		return err
	}
	res := gtfo.ConvertKRM(docs, b.convOpt())
	bundle := gtfo.Group(res.Objects, b.opt)
	if err := gtfo.Write(b.out, res, bundle, fmt.Sprintf("From Config Connector's export of a scan, `%s`.", in)); err != nil {
		return err
	}
	return b.planned(os.Stdout, res, bundle)
}

func cmdTerragrunt(args []string) error { return runTerragrunt(args, os.Stdout) }

func runTerragrunt(args []string, stdout io.Writer) (err error) {
	fs := flag.NewFlagSet("terragrunt", flag.ContinueOnError)
	var output commandOutput
	output.register(fs, "Convert roots and their states into adoption manifests.", "gtfo terragrunt --estate live/dev --states states --kcc kcc --out import")
	defer output.failure(stdout, fs, &err)
	var kccDir, estate, catalog string
	var states, sourceMap, env, modulesJSON, crds multiFlag
	opt := gtfo.EstateOptions{States: map[string]string{}, ModulesJSON: map[string]string{}}
	opt.TG.SourceMap, opt.TG.Env = map[string]string{}, map[string]string{}
	fs.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	fs.Var(&crds, "crds", "a directory of config-connector-extensions CRDs (its config/crds), for the kinds Config Connector lacks (repeatable; default: the catalog's crds/config-connector-extensions)")
	fs.StringVar(&estate, "estate", "", estateHelp)
	fs.StringVar(&opt.StateDir, "states", "", "a directory holding each unit's state as <unit path>/terraform.tfstate (terragrunt state pull)")
	fs.Var(&states, "state", "UNIT=FILE: one unit's state, by its path in the estate (repeatable)")
	fs.Var(&sourceMap, "source-map", "URL=DIR: a remote module source (up to its double slash) checked out locally, for the team's own modules (repeatable)")
	fs.Var(&env, "getenv", "NAME=VALUE: an environment variable get_env reads (repeatable); unset ones take their default")
	fs.Var(&modulesJSON, "modules-json", "UNIT=FILE: terraform init's modules.json for a wrapper unit (repeatable)")
	fs.StringVar(&catalog, "catalog", "", "the catalog repository's root (default: found from the working directory)")
	var b bundtFlags
	b.register(fs, "", "")
	if helpRequested(args) {
		fs.Usage()
		return nil
	}
	if err := output.parse(fs, args); err != nil {
		return err
	}
	if kccDir == "" || estate == "" || b.out == "" {
		return fmt.Errorf("--kcc, --estate and --out are required")
	}
	if b.out == "-" {
		return fmt.Errorf("--out requires a directory: use --output to read the result on standard output")
	}
	abs, err := filepath.Abs(estate)
	if err != nil {
		return err
	}
	for _, kv := range []struct {
		f multiFlag
		m map[string]string
	}{{states, opt.States}, {sourceMap, opt.TG.SourceMap}, {env, opt.TG.Env}, {modulesJSON, opt.ModulesJSON}} {
		for _, s := range kv.f {
			k, v, ok := strings.Cut(s, "=")
			if !ok {
				return fmt.Errorf("%q: want NAME=VALUE", s)
			}
			kv.m[k] = v
		}
	}
	if catalog == "" {
		catalog = findCatalog()
	}
	units, err := gtfo.ReadEstate(abs, opt.TG)
	if err != nil {
		return err
	}
	identity := gtfo.ImportIdentity{Team: b.opt.Team, Environment: b.opt.Env}
	identity.Resolve(abs, gitRoot(abs), units)
	b.opt.Team, b.opt.Env = identity.Team, identity.Environment
	if err := b.finish(filepath.Base(abs)); err != nil {
		return err
	}
	opt.Catalog, opt.Namespace, opt.Convert = catalog, b.opt.Namespace, b.convOpt()
	k, err := loadKCC(kccDir, crds)
	if err != nil {
		return err
	}
	e, err := gtfo.ConvertEstate(units, k, opt)
	if err != nil {
		return err
	}
	b.opt.Graduation, b.opt.DependsOn = e.Graduation, e.DependsOn
	bundle := gtfo.Group(e.Result.Objects, b.opt)
	hdr := fmt.Sprintf("From the Terragrunt estate `%s`, read statically (neither Terragrunt nor Terraform ran), with Config Connector's kinds from `%s`.\n\n%s", estate, kccDir, gtfo.UnitsReport(e))
	if !output.dryRun {
		if err := gtfo.Write(b.out, e.Result, bundle, hdr); err != nil {
			return err
		}
	}
	if output.structured() {
		fields := identityFields(identity.Team, identity.Environment, identity.TeamStandIn, identity.EnvironmentStandIn)
		fields["namespace"] = b.opt.Namespace
		fields["output_dir"], fields["dry_run"] = b.out, output.dryRun
		fields["objects"], fields["components"] = len(e.Result.Objects), len(bundle.Components)
		fields["findings"], fields["blocked"], fields["removed"] = e.Result.Findings, bundle.Blocked, bundle.Removed
		if err := output.write(stdout, fields); err != nil {
			return err
		}
		if len(bundle.Blocked) > 0 {
			return errBlocked
		}
		return nil
	}
	if output.dryRun {
		fmt.Fprintf(stdout, "Would write adoption manifests under %s\n", b.out)
	}
	printScope(stdout, identity.Team, identity.Environment, b.opt.Namespace, identity.TeamStandIn, identity.EnvironmentStandIn)
	if output.dryRun {
		return summarizeTo(stdout, e.Result, bundle)
	}
	return b.planned(stdout, e.Result, bundle)
}

// parseFlags parses a command's flags and refuses any argument left over, so
// that nothing on the line is silently ignored.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q: %s takes flags only; nothing was done", fs.Arg(0), fs.Name())
	}
	return nil
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

// findCatalog walks up from the working directory to the catalog's root
// (the directory holding upstream/modules.yaml).
func findCatalog() string {
	d, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(d, "upstream", "modules.yaml")); err == nil {
			return d
		}
		p := filepath.Dir(d)
		if p == d {
			return "."
		}
		d = p
	}
}

// errBlocked says the bundle cannot be planned; main exits 1 for it.
var errBlocked = errors.New("blocked")

// planned summarizes what was written and prints the command that plans it.
func (b *bundtFlags) planned(w io.Writer, res *gtfo.Result, bundle *gtfo.Bundle) error {
	if err := summarizeTo(w, res, bundle); err != nil {
		return err
	}
	if !b.opt.Existing {
		fmt.Fprintf(w, "\nFirst plan Team %s, Cluster %s and Environment %s/%s, without any that Bundt has (--existing-environment writes none of them):\n\n%s\n", b.opt.Team, b.opt.Target, b.opt.Team, b.opt.Env, gtfo.PrereqsCommand(b.out))
		fmt.Fprintf(w, "\nOnce the Cluster has joined and runs the providers, plan the import. It changes nothing until the plan is approved:\n\n")
	} else {
		fmt.Fprintf(w, "\nTo plan the import in Bundt, which changes nothing until the plan is approved:\n\n")
	}
	fmt.Fprintln(w, gtfo.PlanCommand(b.out, bundle, b.opt.Version))
	return nil
}

func summarizeTo(w io.Writer, res *gtfo.Result, b *gtfo.Bundle) error {
	counts := map[string]int{}
	for _, f := range res.Findings {
		counts[f.Class]++
	}
	fmt.Fprintf(w, "%d objects, %d components", len(res.Objects), len(b.Components))
	if b.Graduation != nil {
		grad := 0
		for _, c := range b.Components {
			if c.Graduated != nil {
				grad++
			}
		}
		fmt.Fprintf(w, " (%d graduated to catalog charts)", grad)
	}
	for _, c := range []string{"refused", "gap", "in-cluster", "terraform-only", "unevaluated", "unmapped", "note"} {
		if counts[c] > 0 {
			fmt.Fprintf(w, ", %d %s", counts[c], c)
		}
	}
	fmt.Fprintln(w)
	if len(b.Removed) > 0 {
		fmt.Fprintf(w, "removed %d files an earlier run wrote and this one did not: %s\n", len(b.Removed), strings.Join(b.Removed, ", "))
	}
	for _, s := range b.Blocked {
		fmt.Fprintln(w, "blocked: "+s)
	}
	if len(b.Blocked) > 0 {
		return errBlocked
	}
	return nil
}

func cmdNames(args []string) error {
	fs := flag.NewFlagSet("names", flag.ExitOnError)
	var assets string
	fs.StringVar(&assets, "assets", "", "a JSON array of Cloud Asset Inventory assets")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	as, err := gtfo.ReadAssets(assets)
	if err != nil {
		return err
	}
	names, skipped := gtfo.ExportNames(as)
	for _, n := range names {
		fmt.Println(n)
	}
	for _, s := range skipped {
		fmt.Fprintf(os.Stderr, "skipped %s (%s): %s\n", s.Source, s.Type, s.Reason)
	}
	return nil
}

func cmdCompare(args []string) (int, error) {
	if len(args) != 2 {
		return 0, fmt.Errorf("compare takes two files")
	}
	a, err := gtfo.ReadKRM(args[0])
	if err != nil {
		return 0, err
	}
	b, err := gtfo.ReadKRM(args[1])
	if err != nil {
		return 0, err
	}
	diffs := gtfo.Compare(a, b)
	for _, d := range diffs {
		fmt.Println(d)
	}
	if len(diffs) == 0 {
		fmt.Println("no differences")
	}
	return len(diffs), nil
}

func cmdSynth(args []string) error {
	fs := flag.NewFlagSet("synth", flag.ExitOnError)
	var opt gtfo.SynthOptions
	var tfvars multiFlag
	var out string
	fs.StringVar(&opt.Root, "root", "", "the root module's directory")
	fs.Var(&tfvars, "tfvars", "a tfvars file (repeatable)")
	fs.StringVar(&opt.Terraform, "terraform", "terraform", "the terraform binary (1.12 or later for fabric's modules)")
	fs.StringVar(&opt.Project, "project", "", "the provider's default project, for resources whose project the plan leaves unknown")
	fs.StringVar(&out, "out", "", "where to write the synthetic state")
	fs.StringVar(&opt.Work, "work", "", "a scratch directory to plan in (default: a new temporary one)")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if opt.Root == "" || out == "" {
		return fmt.Errorf("--root and --out are required")
	}
	opt.Tfvars = tfvars
	opt.Log = func(s string) { fmt.Fprintln(os.Stderr, "synth:", s) }
	st, b, err := gtfo.Synthesize(opt)
	if err != nil {
		return err
	}
	if err := os.WriteFile(out, b, 0o644); err != nil {
		return err
	}
	n := 0
	for _, r := range st.Resources {
		n += len(r.Instances)
	}
	fmt.Printf("synthetic state: %d resource instances\n", n)
	return nil
}

func cmdCompose(args []string) (int, error) {
	fs := flag.NewFlagSet("compose", flag.ExitOnError)
	var kccDir, fleet, source string
	var calls, crds, states, schemas multiFlag
	var minInstances int
	var o gtfo.ComposeStateOptions
	fs.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	fs.Var(&crds, "crds", "a directory of config-connector-extensions CRDs (its config/crds), for the kinds Config Connector lacks (repeatable; default: the catalog's crds/config-connector-extensions)")
	fs.Var(&states, "state", "a Terraform or OpenTofu state (raw, or show -json); repeat it for a fleet: every state of one root module")
	fs.StringVar(&fleet, "fleet", "", "a fleet manifest: every state of one root module, with its module source and ref (docs/compose.md)")
	fs.Var(&schemas, "provider-schema", "`terraform providers schema -json` (or tofu's) output, telling computed fields (fleet mode; repeatable)")
	fs.StringVar(&source, "source", "", "the root module's source directory (its .tf files), read as evidence beside the states; with no --state or --fleet, the chart is composed from the source alone")
	fs.IntVar(&minInstances, "min-instances", 3, "fleet mode: instances a flavor needs before a field the same in all of them counts as fixed without asking")
	fs.StringVar(&o.Out, "out", "", "output directory: one chart per directory")
	fs.StringVar(&o.Single, "single", "", "compose the whole state into one chart with this name")
	fs.Var(&calls, "call", "compose only this root module call (repeatable; root for the root module)")
	fs.StringVar(&o.Prefix, "prefix", "", "prepended to each chart's name")
	fs.StringVar(&o.Environment, "env", "", "the environment's name as it appears in names and labels (prod), when it does")
	fs.StringVar(&o.CodeName, "codeName", "", "the stack codename the names start with (default: derived from the names)")
	fs.StringVar(&o.Version, "version", "0.1.0", "the charts' version")
	if err := parseFlags(fs, args); err != nil {
		return 0, err
	}
	if kccDir == "" || len(states) == 0 && fleet == "" && source == "" || o.Out == "" {
		return 0, fmt.Errorf("--kcc, --state (or --fleet, or --source) and --out are required")
	}
	o.Calls = calls
	k, err := loadKCC(kccDir, crds)
	if err != nil {
		return 0, err
	}
	var mod *gtfo.Module
	if source != "" {
		if mod, err = gtfo.ReadModule(source); err != nil {
			return 0, err
		}
	}
	if fleet != "" || len(states) > 1 || mod != nil {
		return composeFleet(k, fleet, states, schemas, minInstances, mod, o)
	}
	statePath := states[0]
	o.StatePath = statePath
	st, err := gtfo.ReadState(statePath)
	if err != nil {
		return 0, err
	}
	res := gtfo.ConvertState(st, k, gtfo.Options{DeletionPolicy: "abandon"})
	cs, err := gtfo.ComposeState(res, st, o)
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(o.Out, "report.md"), []byte(gtfo.ComposeReport(cs, res)), 0o644); err != nil {
		return 0, err
	}
	bad := 0
	for _, c := range cs {
		mark := "ok"
		if !c.Verify.OK() {
			mark = "NOT PROVEN"
			bad++
		}
		fmt.Printf("%-40s %3d resources %3d values  diff %d  collisions %d  %s\n", c.Spec.Chart.Name, len(c.Spec.Resources), len(c.Spec.Values), len(c.Verify.Differences), len(c.Verify.Collisions), mark)
	}
	return bad, nil
}

// composeFleet composes one chart per flavor of a fleet of states.
func composeFleet(k *gtfo.KCC, manifest string, states, schemas []string, minInstances int, mod *gtfo.Module, o gtfo.ComposeStateOptions) (int, error) {
	var insts []*gtfo.FleetInstance
	var err error
	switch {
	case manifest == "" && len(states) == 0:
		// The source alone: representative inputs, evaluated.
	case manifest != "":
		if len(states) > 0 {
			return 0, fmt.Errorf("give --fleet or --state, not both")
		}
		insts, err = gtfo.ReadFleetManifest(manifest)
	default:
		insts, err = gtfo.FleetFromStates(states)
	}
	if err != nil {
		return 0, err
	}
	opt := gtfo.FleetOptions{Out: o.Out, Single: o.Single, Calls: o.Calls, Prefix: o.Prefix, Environment: o.Environment, Version: o.Version, MinInstances: minInstances}
	if len(schemas) > 0 {
		if opt.Schema, err = gtfo.LoadProviderSchema(schemas); err != nil {
			return 0, err
		}
	}
	if o.CodeName != "" {
		return 0, fmt.Errorf("--codeName names one instance: give each instance's codeName in the fleet manifest")
	}
	var r *gtfo.FleetResult
	switch {
	case mod != nil && insts == nil:
		r, err = gtfo.ComposeFromSource(mod, k, opt)
	default:
		opt.Source = mod
		r, err = gtfo.ComposeFleet(insts, k, opt)
	}
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(o.Out, "report.md"), []byte(gtfo.FleetReport(r)), 0o644); err != nil {
		return 0, err
	}
	b, err := json.MarshalIndent(r.Summary(), "", "  ")
	if err != nil {
		return 0, err
	}
	if err := os.WriteFile(filepath.Join(o.Out, "fleet.json"), append(b, '\n'), 0o644); err != nil {
		return 0, err
	}
	bad := len(r.Blocked)
	for _, x := range r.Blocked {
		fmt.Println("blocked: " + x)
	}
	for _, c := range r.Charts {
		mark := "ok"
		if !c.Verify.OK() {
			mark = "NOT PROVEN"
			bad++
		}
		fmt.Printf("%-40s %2d instances %3d resources %3d values %2d questions  %s\n", c.Spec.Chart.Name, len(c.Spec.Fleet.Instances), len(c.Spec.Resources), len(c.Spec.Values), len(c.Spec.Questions), mark)
	}
	return bad, nil
}

// loadKCC loads Config Connector's kinds and, from each --crds directory
// (default: the catalog's crds/config-connector-extensions),
// config-connector-extensions' kinds.
func loadKCC(dir string, crds []string) (*gtfo.KCC, error) {
	k, err := gtfo.LoadKCC(dir)
	if err != nil {
		return nil, err
	}
	if len(crds) == 0 {
		// The catalog vendors config-connector-extensions' CRDs.
		if d := filepath.Join(findCatalog(), "crds", "config-connector-extensions"); isDir(d) {
			crds = []string{d}
		}
	}
	for _, d := range crds {
		if err := k.LoadExtensions(d); err != nil {
			return nil, err
		}
	}
	return k, nil
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// cmdUnits composes one chart per Package of the structure map.
func cmdUnits(args []string) (int, error) { return runUnits(args, os.Stdout) }

func runUnits(args []string, stdout io.Writer) (int, error) {
	return unitsTo(args, stdout, "")
}

func unitsTo(args []string, stdout io.Writer, replayOut string) (bad int, err error) {
	fs := flag.NewFlagSet("units", flag.ContinueOnError)
	var output commandOutput
	output.register(fs, "Compose and verify unit charts and write the Bundt stack documents.", "gtfo units --map import/map.yaml --states states --kcc kcc --out charts")
	defer output.failure(stdout, fs, &err)
	var kccDir, estate, mapPath string
	var states, sourceMap, env, crds multiFlag
	opt := gtfo.UnitChartOptions{ReplayOut: replayOut}
	fs.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	fs.Var(&crds, "crds", "a directory of config-connector-extensions CRDs (repeatable)")
	fs.StringVar(&estate, "estate", "", estateHelp)
	fs.StringVar(&mapPath, "map", "", "the structure map (gtfo structure)")
	fs.StringVar(&opt.StateDir, "states", "", "a directory holding each unit's state as <unit path>/terraform.tfstate")
	fs.Var(&states, "state", "UNIT=FILE: one unit's state (repeatable)")
	fs.Var(&sourceMap, "source-map", "URL=DIR: read a remote module source from a checkout (repeatable)")
	fs.Var(&env, "getenv", "NAME=VALUE for get_env (repeatable)")
	fs.StringVar(&opt.Version, "version", "0.1.0", "the charts' and StackTemplates' version")
	var team string
	fs.StringVar(&team, "team", "", "Team for a legacy map that records no Team")
	fs.StringVar(&opt.Out, "out", "", "output directory: one chart per Package, and bundt/ documents")
	if helpRequested(args) {
		fs.Usage()
		return 0, nil
	}
	if err := output.parse(fs, args); err != nil {
		return 0, err
	}
	if kccDir == "" || mapPath == "" || opt.Out == "" {
		return 0, fmt.Errorf("--kcc, --map and --out are required")
	}
	if opt.Out == "-" || mapPath == "-" {
		return 0, fmt.Errorf("--out requires a directory and --map requires a file path")
	}
	tg := gtfo.TerragruntOptions{Env: map[string]string{}}
	opt.States, opt.SourceMap = map[string]string{}, map[string]string{}
	for _, kv := range []struct {
		in  multiFlag
		out map[string]string
	}{{states, opt.States}, {sourceMap, opt.SourceMap}, {env, tg.Env}} {
		for _, s := range kv.in {
			k, v, ok := strings.Cut(s, "=")
			if !ok {
				return 0, fmt.Errorf("%q: want NAME=VALUE", s)
			}
			kv.out[k] = v
		}
	}
	tg.SourceMap = opt.SourceMap
	k, err := loadKCC(kccDir, crds)
	if err != nil {
		return 0, err
	}
	m, err := gtfo.ReadMap(mapPath)
	if err != nil {
		return 0, err
	}
	units, err := readMapUnits(m, mapPath, estate, tg)
	if err != nil {
		return 0, err
	}
	if team != "" && m.Team != "" && team != m.Team {
		return 0, fmt.Errorf("--team conflicts with the Team recorded in --map: edit the map before the first apply")
	}
	identity := m.ImportIdentity
	if identity.Team == "" {
		identity.Team, identity.TeamStandIn = orElse(team, gtfo.DefaultTeam), team == ""
	}
	if identity.Environment == "" {
		identity.Environment = gtfo.ImportedEnvironment
		identity.EnvironmentStandIn = true
		if len(m.Stacks) > 0 {
			identity.Environment = m.Stacks[0].Environment
			for _, s := range m.Stacks[1:] {
				if s.Environment != identity.Environment {
					identity.Environment = ""
					break
				}
			}
			identity.EnvironmentStandIn = identity.Environment == gtfo.ImportedEnvironment
		}
	}
	out := opt.Out
	if output.dryRun {
		opt.Out, err = os.MkdirTemp("", "gtfo-units-")
		if err != nil {
			return 0, err
		}
		defer os.RemoveAll(opt.Out)
	}
	r, err := gtfo.ComposeUnits(m, units, k, opt)
	if err != nil {
		return 0, err
	}
	report := gtfo.FleetReport(&r.FleetResult)
	for _, n := range r.Notes {
		report += "\n- " + n + "\n"
	}
	w := gtfo.Wire(m, units, r, gtfo.WiringOptions{Team: identity.Team, Version: opt.Version})
	if !output.dryRun {
		if err := os.MkdirAll(opt.Out, 0o755); err != nil {
			return 0, err
		}
		if err := os.WriteFile(filepath.Join(opt.Out, "report.md"), []byte(report), 0o644); err != nil {
			return 0, err
		}
		if err := w.Write(opt.Out); err != nil {
			return 0, err
		}
	}
	count := map[string]int{}
	for _, e := range w.Edges {
		count[e.Status]++
	}
	bad = len(r.Blocked) + len(w.Blocked)
	type chartResult struct {
		Name        string `json:"name"`
		Units       int    `json:"units"`
		Resources   int    `json:"resources"`
		Values      int    `json:"values"`
		Outputs     int    `json:"outputs"`
		Proven      bool   `json:"proven"`
		ProofReused bool   `json:"proof_reused"`
	}
	charts := make([]chartResult, 0, len(r.Charts))
	for _, c := range r.Charts {
		proven := c.Verify.OK()
		if !proven {
			bad++
		}
		charts = append(charts, chartResult{
			Name: c.Spec.Chart.Name, Units: len(c.Spec.Fleet.Instances), Resources: len(c.Spec.Resources),
			Values: len(c.Spec.Values), Outputs: len(c.Spec.Outputs), Proven: proven, ProofReused: r.Reused[c.Dir],
		})
	}
	blocked := append(w.Blocked, r.Blocked...)
	if output.structured() {
		fields := identityFields(identity.Team, identity.Environment, identity.TeamStandIn, identity.EnvironmentStandIn)
		if identity.Environment == "" {
			delete(fields, "environment")
			delete(fields, "namespace")
		}
		fields["output_dir"], fields["dry_run"] = out, output.dryRun
		fields["stacks"], fields["wiring_plans"] = len(w.Import), len(w.Plan)
		fields["captured"], fields["literal"], fields["pinned_external"] = count[gtfo.WireCaptured], count[gtfo.WireLiteral], count[gtfo.WirePinned]
		fields["charts"], fields["blocked"], fields["notes"], fields["failed_checks"] = charts, blocked, r.Notes, bad
		return bad, output.write(stdout, fields)
	}
	if identity.Environment == "" {
		standIn := ""
		if identity.TeamStandIn {
			standIn = " (stand-in)"
		}
		fmt.Fprintf(stdout, "Team %s%s, Environments recorded per stack in the legacy map\n", identity.Team, standIn)
	} else {
		printIdentity(stdout, identity.Team, identity.Environment, identity.TeamStandIn, identity.EnvironmentStandIn)
	}
	if output.dryRun {
		fmt.Fprintf(stdout, "Would write charts, proofs, a ledger, Bundt documents and report.md under %s\n", out)
	}
	fmt.Fprintf(stdout, "%d stacks, %d wiring plans; inputs: %d captured, %d literal, %d pinned-external\n", len(w.Import), len(w.Plan), count[gtfo.WireCaptured], count[gtfo.WireLiteral], count[gtfo.WirePinned])
	for _, c := range charts {
		mark := "ok"
		if !c.Proven {
			mark = "NOT PROVEN"
		} else if c.ProofReused {
			mark = "ok, proof reused"
		}
		fmt.Fprintf(stdout, "%-40s %2d units %3d resources %3d values %2d outputs  %s\n", c.Name, c.Units, c.Resources, c.Values, c.Outputs, mark)
	}
	for _, b := range blocked {
		fmt.Fprintln(os.Stderr, "blocked: "+b)
	}
	if !output.quiet {
		for _, n := range r.Notes {
			fmt.Fprintln(os.Stderr, "note: "+n)
		}
	}
	return bad, nil
}

// cmdLedger writes the estate's ledger from the structure map.
func cmdLedger(args []string) error {
	fs := flag.NewFlagSet("ledger", flag.ExitOnError)
	var kccDir, mapPath, charts, out string
	var states, crds multiFlag
	var opt gtfo.EstateLedgerOptions
	fs.StringVar(&kccDir, "kcc", "", "a Config Connector checkout (config/crds/resources and config/servicemappings)")
	fs.Var(&crds, "crds", "a directory of config-connector-extensions CRDs (repeatable)")
	fs.StringVar(&mapPath, "map", "", "the structure map (gtfo structure)")
	fs.StringVar(&opt.StateDir, "states", "", "a directory holding each unit's state as <unit path>/terraform.tfstate")
	fs.Var(&states, "state", "UNIT=FILE: one unit's state (repeatable)")
	fs.StringVar(&charts, "charts", "", "the composed charts' directory (*/chartspec.yaml); a chart is named for its Package")
	fs.StringVar(&out, "out", "", "where ledger.json is written")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	if kccDir == "" || mapPath == "" || out == "" {
		return fmt.Errorf("--kcc, --map and --out are required")
	}
	opt.States = map[string]string{}
	for _, s := range states {
		u, p, ok := strings.Cut(s, "=")
		if !ok {
			return fmt.Errorf("%q: want UNIT=FILE", s)
		}
		opt.States[u] = p
	}
	k, err := loadKCC(kccDir, crds)
	if err != nil {
		return err
	}
	m, err := gtfo.ReadMap(mapPath)
	if err != nil {
		return err
	}
	if charts != "" {
		if opt.Charts, err = gtfo.ReadChartSpecs(charts); err != nil {
			return err
		}
	}
	l, err := gtfo.BuildEstateLedger(m, k, opt)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := gtfo.WriteLedger(out, l); err != nil {
		return err
	}
	v := l.Check(nil)
	fmt.Printf("%s: %d rows; accounting %s, mapping %s, state_no_op %s, live_no_op %s\n", filepath.Join(out, "ledger.json"), len(l.Rows), v.Accounting.Status, v.Mapping.Status, v.StateNoOp.Status, v.LiveNoOp.Status)
	for _, x := range []gtfo.Verdict{v.Accounting, v.Mapping} {
		if x.Reason != "" {
			fmt.Println("  " + x.Reason)
		}
	}
	if v.Accounting.Status == gtfo.Fail || v.Mapping.Status == gtfo.Fail {
		return errBlocked
	}
	return nil
}
