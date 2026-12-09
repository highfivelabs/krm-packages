// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package coverage

import (
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2"
	"github.com/hashicorp/hcl/v2/hclsyntax"
)

// stringValues are made-up values for the variables examples most often
// require, by what the name holds, first match wins.
var stringValues = []struct{ holds, value string }{
	{"billing", "000000-000000-000000"},
	{"org", "123456789012"},
	{"folder", "folders/123456789012"},
	{"parent_id", "/subscriptions/00000000-0000-0000-0000-000000000002/resourceGroups/bench"},
	{"subscription", "00000000-0000-0000-0000-000000000002"},
	{"tenant", "00000000-0000-0000-0000-000000000001"},
	{"email", "bench@example.com"},
	{"member", "user:bench@example.com"},
	{"domain", "example.com"},
	{"zone", "us-central1-a"},
	{"region", "us-central1"},
	{"location", "us-central1"},
	{"cidr", "10.0.0.0/16"},
	{"project", "bench-project"},
	{"service_account", "bench@bench-project.iam.gserviceaccount.com"},
}

// inputs is a value for every variable of a root module that has no
// default, as the test file's variables block; "" when it needs none.
func inputs(sources []byte) string {
	f, _ := hclsyntax.ParseConfig(sources, "root.tf", hcl.InitialPos)
	if f == nil {
		return ""
	}
	body, ok := f.Body.(*hclsyntax.Body)
	if !ok {
		return ""
	}
	var b strings.Builder
	for _, block := range body.Blocks {
		if block.Type != "variable" || len(block.Labels) != 1 || block.Body.Attributes["default"] != nil {
			continue
		}
		typ := ""
		if a := block.Body.Attributes["type"]; a != nil {
			typ = string(a.Expr.Range().SliceBytes(sources))
		}
		name := block.Labels[0]
		fmt.Fprintf(&b, "  %s = %s\n", name, value(name, typ))
	}
	if b.Len() == 0 {
		return ""
	}
	return "variables {\n" + b.String() + "}\n"
}

func value(name, typ string) string {
	text := `"bench"`
	for _, v := range stringValues {
		if strings.Contains(name, v.holds) {
			text = fmt.Sprintf("%q", v.value)
			break
		}
	}
	switch {
	case strings.HasPrefix(typ, "list") || strings.HasPrefix(typ, "set"):
		return "[" + text + "]"
	case strings.HasPrefix(typ, "map") || strings.HasPrefix(typ, "object"):
		return "{}"
	case typ == "bool":
		return "false"
	case typ == "number":
		return "1"
	}
	return text
}
