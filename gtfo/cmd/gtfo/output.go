// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"sigs.k8s.io/yaml"
)

const estateHelp = "directory of a tree of Terragrunt, Terraform or OpenTofu roots, any subtree from one unit to a whole repository"

const cliDocs = "https://github.com/highfivelabs/krm-packages/tree/main/gtfo#readme"

type commandOutput struct {
	format string
	json   bool
	dryRun bool
	quiet  bool
}

func (o *commandOutput) register(fs *flag.FlagSet, description, example string) {
	fs.SetOutput(io.Discard)
	fs.Usage = func() {
		fmt.Fprintln(os.Stdout, description)
		fmt.Fprintln(os.Stdout, "\nExample: "+example+"\n\nFlags:")
		fs.SetOutput(os.Stdout)
		fs.PrintDefaults()
		fmt.Fprintf(os.Stdout, "\nExit codes: 0 success, 1 findings or checks that did not pass, 2 command failed or usage error.\n%s\n", cliDocs)
	}
	fs.StringVar(&o.format, "output", "text", "result format: text, json or yaml")
	fs.StringVar(&o.format, "o", "text", "shorthand for --output")
	fs.BoolVar(&o.json, "json", false, "shorthand for --output=json")
	fs.BoolVar(&o.dryRun, "dry-run", false, "show what would be written without changing the destination")
	fs.BoolVar(&o.quiet, "quiet", false, "in text output, show only the result")
}

func helpRequested(args []string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case "-h", "--help":
			return true
		}
	}
	return false
}

func (o *commandOutput) parse(fs *flag.FlagSet, args []string) error {
	err := parseFlags(fs, args)
	if err != nil {
		// A malformed or unknown flag can stop flag.Parse before it sees the
		// caller's output preference. Honor it on failure as well.
		for i, arg := range args {
			if arg == "--" {
				break
			}
			name, value, inline := strings.Cut(arg, "=")
			switch name {
			case "--json", "-json":
				o.json = !inline || value == "true"
			case "--output", "-output", "-o", "--o":
				if !inline && i+1 < len(args) {
					value = args[i+1]
				}
				o.format = value
			}
		}
	}
	if o.json {
		o.format = "json"
	}
	switch o.format {
	case "text", "json", "yaml":
		return err
	default:
		return fmt.Errorf("--output %q: choose text, json or yaml", o.format)
	}
}

func (o commandOutput) structured() bool { return o.format == "json" || o.format == "yaml" }

func (o commandOutput) write(out io.Writer, fields map[string]any) error {
	fields["format_version"] = 1
	if o.format == "json" {
		e := json.NewEncoder(out)
		e.SetIndent("", "  ")
		return e.Encode(fields)
	}
	b, err := yaml.Marshal(fields)
	if err != nil {
		return err
	}
	_, err = out.Write(b)
	return err
}

// failure writes one structured result on an error before the command can
// produce its normal result. Findings use the command's result schema.
func (o *commandOutput) failure(out io.Writer, fs *flag.FlagSet, err *error) {
	if *err == nil || errors.Is(*err, errBlocked) || !o.structured() {
		return
	}
	message := (*err).Error()
	field := "input"
	if first, _, _ := strings.Cut(message, " "); strings.HasPrefix(first, "--") {
		field = first
	}
	e := o.write(out, map[string]any{
		"error": map[string]string{"code": "command_failed", "field": field, "message": message,
			"next_step": "Check the named input and run gtfo help " + fs.Name() + " for usage."},
	})
	if e != nil {
		*err = errors.Join(*err, e)
	}
}

func pairs(values []string, dest map[string]string, flagName string) error {
	for _, v := range values {
		key, value, ok := strings.Cut(v, "=")
		if !ok || key == "" {
			return fmt.Errorf("%s %q: supply NAME=VALUE", flagName, v)
		}
		dest[key] = value
	}
	return nil
}

func identityFields(team, env string, teamStandIn, envStandIn bool) map[string]any {
	return map[string]any{
		"team": team, "environment": env, "namespace": team + "-" + env,
		"team_stand_in": teamStandIn, "environment_stand_in": envStandIn,
	}
}

func printIdentity(out io.Writer, team, env string, teamStandIn, envStandIn bool) {
	printScope(out, team, env, team+"-"+env, teamStandIn, envStandIn)
}

func printScope(out io.Writer, team, env, namespace string, teamStandIn, envStandIn bool) {
	standIn := func(v bool) string {
		if v {
			return " (stand-in)"
		}
		return ""
	}
	fmt.Fprintf(out, "Team %s%s, Environment %s%s, namespace %s\n", team, standIn(teamStandIn), env, standIn(envStandIn), namespace)
}
