// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

// Package coverage measures how much of the most used public Terraform
// converts: it plans each public module's examples with every provider
// mocked, so no cloud and no credentials are involved and nothing is ever
// applied, converts the planned resources with gtfo, and counts.
package coverage

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/highfivelabs/catalog/gtfo/internal/gtfo"
)

// Ceilings is the newest release of each hashicorp provider a plan may run.
type Ceilings map[string]string

var lockProvider = regexp.MustCompile(`(?ms)^provider "([^"]+)" \{.*?^\s*version\s*=\s*"([^"]+)"`)

// locked is each provider source address and version a lock file selects.
func locked(lock []byte) map[string]string {
	out := map[string]string{}
	for _, m := range lockProvider.FindAllSubmatch(lock, -1) {
		out[string(m[1])] = string(m[2])
	}
	return out
}

// over lists the hashicorp providers of a lock file that may not run, by
// name: those above their ceiling, and those with none ("").
func (c Ceilings) over(providers map[string]string) map[string]string {
	out := map[string]string{}
	for src, v := range providers {
		parts := strings.Split(src, "/")
		if len(parts) < 2 || parts[len(parts)-2] != "hashicorp" {
			continue
		}
		name := parts[len(parts)-1]
		max, ok := c[name]
		if !ok || newer(v, max) {
			out[name] = max
		}
	}
	return out
}

// newer reports whether version a is after version b.
func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(x) || i < len(y); i++ {
		var n, m int
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n > m
		}
	}
	return false
}

// mockData is what a mocked data source returns where a made-up value would
// stop a module's own expressions.
var mockData = map[string]map[string]string{
	"external": {
		"external": `result = { filename = "bench.zip", build_plan = "[]", build_plan_filename = "bench.plan.json", timestamp = "0", was_missing = "false" }`,
	},
	"aws": {
		"aws_availability_zones":  `names = ["us-east-1a", "us-east-1b", "us-east-1c", "us-east-1d"]` + "\n      " + `zone_ids = ["use1-az1", "use1-az2", "use1-az3", "use1-az4"]`,
		"aws_partition":           `partition = "aws"` + "\n      " + `dns_suffix = "amazonaws.com"` + "\n      " + `reverse_dns_prefix = "com.amazonaws"`,
		"aws_caller_identity":     `account_id = "123456789012"` + "\n      " + `arn = "arn:aws:iam::123456789012:role/bench"`,
		"aws_region":              `name = "us-east-1"` + "\n      " + `region = "us-east-1"`,
		"aws_iam_policy_document": `json = "{\"Version\":\"2012-10-17\",\"Statement\":[]}"`,
		"aws_iam_session_context": `issuer_arn = "arn:aws:iam::123456789012:role/bench"`,
	},
	"google": {
		"google_compute_zones":                   `names = ["us-central1-a", "us-central1-b", "us-central1-c"]`,
		"google_project":                         `number = "123456789012"`,
		"google_container_engine_versions":       `latest_master_version = "1.34.1-gke.1000"` + "\n      " + `latest_node_version = "1.34.1-gke.1000"` + "\n      " + `release_channel_default_version = { REGULAR = "1.34.1-gke.1000" }` + "\n      " + `release_channel_latest_version = { REGULAR = "1.34.1-gke.1000" }` + "\n      " + `valid_master_versions = ["1.34.1-gke.1000"]` + "\n      " + `valid_node_versions = ["1.34.1-gke.1000"]`,
		"google_compute_regions":                 `names = ["us-central1", "us-east1"]`,
		"google_organization":                    `org_id = "123456789012"`,
		"google_client_openid_userinfo":          `email = "bench@example.com"`,
		"google_storage_project_service_account": `email_address = "service-123456789012@gs-project-accounts.iam.gserviceaccount.com"`,
	},
	"azurerm": {
		"azurerm_client_config": `tenant_id = "00000000-0000-0000-0000-000000000001"` + "\n      " + `subscription_id = "00000000-0000-0000-0000-000000000002"` + "\n      " + `object_id = "00000000-0000-0000-0000-000000000003"` + "\n      " + `client_id = "00000000-0000-0000-0000-000000000004"`,
		"azurerm_subscription":  `id = "/subscriptions/00000000-0000-0000-0000-000000000002"` + "\n      " + `subscription_id = "00000000-0000-0000-0000-000000000002"` + "\n      " + `tenant_id = "00000000-0000-0000-0000-000000000001"`,
	},
	"azapi": {
		"azapi_client_config": `tenant_id = "00000000-0000-0000-0000-000000000001"` + "\n      " + `subscription_id = "00000000-0000-0000-0000-000000000002"` + "\n      " + `subscription_resource_id = "/subscriptions/00000000-0000-0000-0000-000000000002"` + "\n      " + `object_id = "00000000-0000-0000-0000-000000000003"`,
	},
}

// mockResources is what a mocked resource computes where a made-up value
// would fail a provider's or a module's own check.
var mockResources = func() map[string]map[string]string {
	aws := map[string]string{
		"aws_vpc_ipam_preview_next_cidr": `cidr = "10.0.0.0/16"`,
		"aws_vpc_ipam_pool_cidr":         `cidr = "10.0.0.0/16"`,
		"aws_vpc":                        `arn = "arn:aws:ec2:us-east-1:123456789012:vpc/vpc-0123456789abcdef0"`,
	}
	for typ, arn := range map[string]string{
		"aws_acm_certificate":             "acm:us-east-1:123456789012:certificate/bench",
		"aws_cloudwatch_log_group":        "logs:us-east-1:123456789012:log-group:bench",
		"aws_iam_openid_connect_provider": "iam::123456789012:oidc-provider/bench",
		"aws_iam_policy":                  "iam::123456789012:policy/bench",
		"aws_iam_role":                    "iam::123456789012:role/bench",
		"aws_kms_key":                     "kms:us-east-1:123456789012:key/bench",
		"aws_lambda_function":             "lambda:us-east-1:123456789012:function:bench",
		"aws_lambda_layer_version":        "lambda:us-east-1:123456789012:layer:bench:1",
		"aws_lb":                          "elasticloadbalancing:us-east-1:123456789012:loadbalancer/app/bench/0",
		"aws_lb_target_group":             "elasticloadbalancing:us-east-1:123456789012:targetgroup/bench/0",
		"aws_s3_bucket":                   "s3:::bench",
		"aws_sns_topic":                   "sns:us-east-1:123456789012:bench",
		"aws_sqs_queue":                   "sqs:us-east-1:123456789012:bench",
	} {
		aws[typ] = `arn = "arn:aws:` + arn + `"`
	}
	const group = "/subscriptions/00000000-0000-0000-0000-000000000002/resourceGroups/bench"
	azurerm := map[string]string{}
	for typ, path := range map[string]string{
		"azurerm_resource_group":          "",
		"azurerm_virtual_network":         "/providers/Microsoft.Network/virtualNetworks/bench",
		"azurerm_subnet":                  "/providers/Microsoft.Network/virtualNetworks/bench/subnets/bench",
		"azurerm_network_security_group":  "/providers/Microsoft.Network/networkSecurityGroups/bench",
		"azurerm_public_ip":               "/providers/Microsoft.Network/publicIPAddresses/bench",
		"azurerm_network_interface":       "/providers/Microsoft.Network/networkInterfaces/bench",
		"azurerm_private_dns_zone":        "/providers/Microsoft.Network/privateDnsZones/bench",
		"azurerm_storage_account":         "/providers/Microsoft.Storage/storageAccounts/bench",
		"azurerm_key_vault":               "/providers/Microsoft.KeyVault/vaults/bench",
		"azurerm_user_assigned_identity":  "/providers/Microsoft.ManagedIdentity/userAssignedIdentities/bench",
		"azurerm_log_analytics_workspace": "/providers/Microsoft.OperationalInsights/workspaces/bench",
		"azurerm_recovery_services_vault": "/providers/Microsoft.RecoveryServices/vaults/bench",
		"azurerm_service_plan":            "/providers/Microsoft.Web/serverFarms/bench",
		"azurerm_application_insights":    "/providers/Microsoft.Insights/components/bench",
		"azurerm_container_registry":      "/providers/Microsoft.ContainerRegistry/registries/bench",
	} {
		azurerm[typ] = `id = "` + group + path + `"`
	}
	azapi := map[string]string{"azapi_resource": `id = "` + group + `"`}
	const account = "bench@bench-project.iam.gserviceaccount.com"
	google := map[string]string{
		"google_compute_subnetwork":  `ip_cidr_range = "10.0.0.0/16"`,
		"google_service_account":     `email = "` + account + `"` + "\n      " + `member = "serviceAccount:` + account + `"` + "\n      " + `name = "projects/bench-project/serviceAccounts/` + account + `"`,
		"google_service_account_key": `private_key = "e30="` + "\n      " + `public_key = "e30="`,
	}
	return map[string]map[string]string{"aws": aws, "azurerm": azurerm, "azapi": azapi, "google": google}
}()

var (
	providerBlock = regexp.MustCompile(`(?ms)^provider\s+"([^"]+)"\s*\{(.*?)^\}`)
	aliasLine     = regexp.MustCompile(`(?m)^\s*alias\s*=\s*"([^"]+)"`)
)

// local is the providers that compute on this machine and reach nothing, so
// a plan runs them as they are: mocked, their made-up values would fail a
// module's own checks. external is not one: it runs a module's program.
var local = map[string]bool{"archive": true, "cloudinit": true, "local": true, "null": true, "random": true, "time": true, "tls": true}

// testFile is the test that plans a root module with every provider mocked:
// names are the providers', sources the root's .tf files, whose aliased
// provider blocks need a mock each.
func testFile(names []string, sources []byte) string {
	aliases := map[string][]string{}
	for _, m := range providerBlock.FindAllSubmatch(sources, -1) {
		if a := aliasLine.FindSubmatch(m[2]); a != nil {
			aliases[string(m[1])] = append(aliases[string(m[1])], string(a[1]))
		}
	}
	var b strings.Builder
	for _, name := range names {
		if local[name] {
			continue
		}
		for _, alias := range append([]string{""}, aliases[name]...) {
			fmt.Fprintf(&b, "mock_provider %q {\n", name)
			if alias != "" {
				fmt.Fprintf(&b, "  alias = %q\n", alias)
			}
			for _, mocks := range []struct {
				block string
				of    map[string]map[string]string
			}{{"mock_data", mockData}, {"mock_resource", mockResources}} {
				values := mocks.of[strings.TrimSuffix(name, "-beta")]
				keys := make([]string, 0, len(values))
				for k := range values {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					fmt.Fprintf(&b, "  %s %q {\n    defaults = {\n      %s\n    }\n  }\n", mocks.block, k, values[k])
				}
			}
			b.WriteString("}\n")
		}
	}
	b.WriteString(inputs(sources))
	b.WriteString("run \"bench\" {\n  command = plan\n}\n")
	return b.String()
}

// planState is the planned resources of `tofu test -json -verbose` output,
// as `show -json` writes a state.
func planState(out []byte) ([]byte, error) {
	var errs []string
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<28)
	for sc.Scan() {
		var line struct {
			Type       string `json:"type"`
			Diagnostic struct {
				Severity string `json:"severity"`
				Summary  string `json:"summary"`
				Detail   string `json:"detail"`
			} `json:"diagnostic"`
			Plan *struct {
				FormatVersion string          `json:"format_version"`
				PlannedValues json.RawMessage `json:"planned_values"`
				Errored       bool            `json:"errored"`
			} `json:"test_plan"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil {
			continue
		}
		if line.Diagnostic.Severity == "error" {
			errs = append(errs, strings.TrimSpace(line.Diagnostic.Summary+": "+line.Diagnostic.Detail))
		}
		if line.Plan != nil && !line.Plan.Errored && len(errs) == 0 && len(line.Plan.PlannedValues) > 0 {
			return json.Marshal(map[string]any{"format_version": line.Plan.FormatVersion, "values": line.Plan.PlannedValues})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(errs) > 0 {
		return nil, errors.New(errs[0])
	}
	return nil, errors.New("no plan in the test's output")
}

// A mock fills what a provider would compute with random text, which would
// count as configuration the converter left behind. A value that differs
// between two plans of the same example is one.

// mockStrings are the strings OpenTofu's mocks give a resource type, in the
// order they are drawn: each type's generator is seeded with the FNV-32 hash
// of its name (internal/tofu/provider_for_test_framework.go,
// internal/configs/hcl2shim/mock_value_composer.go, MPL-2.0; the algorithm
// restated here). A resource takes one for each string it leaves unset.
func mockStrings(tfType string) []string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ1234567890"
	h := fnv.New32()
	h.Write([]byte(tfType))
	r := rand.New(rand.NewSource(int64(h.Sum32())))
	out := make([]string, 1000)
	for i := range out {
		b := make([]byte, r.Intn(12)+4)
		for j := range b {
			b[j] = chars[r.Intn(len(chars))]
		}
		out[i] = string(b)
	}
	return out
}

// identity says an attribute names its resource. Every real state holds such a
// value, so a mocked one stands for it: a bucket's "bucket", a function's
// "function_name".
func identity(tfType, attr string) bool {
	return attr == "id" || attr == "arn" || attr == "name" || attr == "identifier" ||
		strings.HasSuffix(attr, "_name") || strings.HasSuffix(tfType, "_"+attr)
}

// written is a planned state without the values the mocks made up, wherever
// they were carried to. What identifies a resource stays, and so does any
// value that is one of those: it is how one resource refers to another.
func written(state []byte) ([]byte, error) {
	var st map[string]any
	if err := json.Unmarshal(state, &st); err != nil {
		return nil, err
	}
	made, types, named := map[string]bool{}, map[string]bool{}, map[string]bool{}
	eachResource(st, func(_, tfType string, attrs map[string]any) {
		if !types[tfType] {
			types[tfType] = true
			for _, s := range mockStrings(tfType) {
				made[s] = true
			}
		}
		for k, v := range attrs {
			if s, ok := v.(string); ok && identity(tfType, k) {
				named[s] = true
			}
		}
	})
	// A name a module builds from a value no plan knows is absent; a state
	// always holds one, so one stands in.
	unnamed := 0
	eachResource(st, func(_, tfType string, attrs map[string]any) {
		if gtfo.Named(tfType) && (attrs["name"] == nil || attrs["name"] == "") {
			unnamed++
			attrs["name"] = fmt.Sprintf("planned-%d", unnamed)
		}
		for k, v := range attrs {
			if !identity(tfType, k) {
				attrs[k] = unmocked(v, made, named)
			}
		}
	})
	return json.Marshal(st)
}

func unmocked(v any, made, named map[string]bool) any {
	switch x := v.(type) {
	case string:
		if made[x] && !named[x] {
			return nil
		}
	case map[string]any:
		for k := range x {
			x[k] = unmocked(x[k], made, named)
		}
	case []any:
		for i := range x {
			x[i] = unmocked(x[i], made, named)
		}
	}
	return v
}

// eachResource visits every resource of a state's modules.
func eachResource(state map[string]any, f func(address, tfType string, attrs map[string]any)) {
	var walk func(module any)
	walk = func(module any) {
		m, _ := module.(map[string]any)
		resources, _ := m["resources"].([]any)
		for _, r := range resources {
			res, _ := r.(map[string]any)
			address, _ := res["address"].(string)
			tfType, _ := res["type"].(string)
			if attrs, ok := res["values"].(map[string]any); ok {
				f(address, tfType, attrs)
			}
		}
		children, _ := m["child_modules"].([]any)
		for _, c := range children {
			walk(c)
		}
	}
	values, _ := state["values"].(map[string]any)
	walk(values["root_module"])
}

// Planner plans examples.
type Planner struct {
	Tofu     string
	Ceilings Ceilings
	// Cache is the plugin cache every init shares.
	Cache   string
	Timeout time.Duration
}

func (p Planner) run(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, p.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, p.Tofu, args...)
	cmd.Dir = dir
	// No credentials reach a plan: the environment is rebuilt, not copied.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + p.Cache, "TF_PLUGIN_CACHE_DIR=" + p.Cache, "TF_IN_AUTOMATION=1"}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return out.Bytes(), fmt.Errorf("timed out after %s", p.Timeout)
	}
	return out.Bytes(), err
}

const (
	benchDir = "gtfo_bench"
	override = "gtfo_bench_override.tf"
)

// undeclared is the required_providers entries a test needs for providers a
// lock file holds that the root module's own sources do not name: a mock of
// an unnamed provider would be taken for hashicorp's.
func undeclared(lock map[string]string, sources []byte) []string {
	var out []string
	lower := bytes.ToLower(sources)
	for src := range lock {
		parts := strings.Split(src, "/")
		if len(parts) < 2 || parts[len(parts)-2] == "hashicorp" {
			continue
		}
		ns, name := parts[len(parts)-2], parts[len(parts)-1]
		if !bytes.Contains(lower, []byte(strings.ToLower(ns+"/"+name+`"`))) {
			out = append(out, fmt.Sprintf("    %s = {\n      source = \"%s/%s\"\n    }\n", name, ns, name))
		}
	}
	sort.Strings(out)
	return out
}

// override writes the required_providers entries a plan adds to the root.
func overrideProviders(dir string, entries []string) error {
	content := "terraform {\n  required_providers {\n" + strings.Join(entries, "") + "  }\n}\n"
	return os.WriteFile(filepath.Join(dir, override), []byte(content), 0o644)
}

// Plan plans the root module in dir and returns its planned resources as a
// show -json state. It never applies: the test's one run only plans, and
// every provider is a mock.
func (p Planner) Plan(ctx context.Context, dir string) ([]byte, error) {
	initArgs := []string{"init", "-backend=false", "-input=false", "-no-color", "-test-directory=" + benchDir}
	out, err := p.run(ctx, dir, initArgs...)
	// A registry that does not answer is tried again; a module's own fault
	// fails the same way each time.
	for try := 1; err != nil && try < 3 && strings.Contains(string(out), "request"); try++ {
		time.Sleep(time.Duration(try) * 10 * time.Second)
		out, err = p.run(ctx, dir, initArgs...)
	}
	if err != nil {
		return nil, fmt.Errorf("init: %s", firstError(out, err))
	}
	lock, err := os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	// init only downloads: nothing of a provider has run yet. One above its
	// ceiling is held to it, and nothing is planned until all are under.
	files, err := filepath.Glob(filepath.Join(dir, "*.tf"))
	if err != nil {
		return nil, err
	}
	var sources []byte
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		sources = append(sources, b...)
		sources = append(sources, '\n')
	}
	entries := undeclared(locked(lock), sources)
	over := p.Ceilings.over(locked(lock))
	var capped []string
	for name, max := range over {
		if max == "" {
			return nil, fmt.Errorf("hashicorp/%s has no ceiling: not planned", name)
		}
		capped = append(capped, fmt.Sprintf("    %s = {\n      source  = \"hashicorp/%s\"\n      version = \"<= %s\"\n    }\n", name, name, max))
	}
	sort.Strings(capped)
	if entries = append(entries, capped...); len(entries) > 0 {
		if err := overrideProviders(dir, entries); err != nil {
			return nil, err
		}
		if out, err := p.run(ctx, dir, append(initArgs, "-upgrade")...); err != nil {
			return nil, fmt.Errorf("init with the plan's providers: %s", firstError(out, err))
		}
		if lock, err = os.ReadFile(filepath.Join(dir, ".terraform.lock.hcl")); err != nil {
			return nil, err
		}
		if still := p.Ceilings.over(locked(lock)); len(still) > 0 {
			return nil, fmt.Errorf("a hashicorp provider stayed above its ceiling: not planned")
		}
	}
	var names []string
	for src := range locked(lock) {
		parts := strings.Split(src, "/")
		names = append(names, parts[len(parts)-1])
	}
	sort.Strings(names)
	if err := os.MkdirAll(filepath.Join(dir, benchDir), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(dir, benchDir, "bench.tftest.hcl"), []byte(testFile(names, sources)), 0o644); err != nil {
		return nil, err
	}
	// The exit status says less than the output: an error names its cause
	// in a diagnostic.
	out, runErr := p.run(ctx, dir, "test", "-json", "-verbose", "-test-directory="+benchDir)
	st, err := planState(out)
	if err != nil {
		if runErr != nil {
			err = fmt.Errorf("%w (%v)", err, runErr)
		}
		return nil, err
	}
	return written(st)
}

// firstError is the line of a command's output that says what went wrong.
func firstError(out []byte, err error) string {
	lines := strings.Split(string(out), "\n")
	for i, l := range lines {
		if _, msg, ok := strings.Cut(l, "Error: "); ok {
			for _, next := range lines[i+1:] {
				next = strings.Trim(next, "│ \t")
				if next != "" && !strings.HasPrefix(next, "on ") && !strings.Contains(next, ": ") {
					return msg + ": " + next
				}
			}
			return msg
		}
	}
	return err.Error()
}
