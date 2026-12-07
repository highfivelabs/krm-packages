// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package offramp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/hcl/v2/ext/tryfunc"
	"github.com/zclconf/go-cty/cty/function"

	"github.com/zclconf/go-cty/cty"
	"github.com/zclconf/go-cty/cty/convert"
	ctyjson "github.com/zclconf/go-cty/cty/json"
)

// ctyToAny is ctyToGo, with nil for what is unknown.
func ctyToAny(v cty.Value) any {
	g, err := ctyToGo(v)
	if err != nil {
		return nil
	}
	return g
}

// anyToCty turns plain JSON-shaped Go into a value of type t
// (cty.DynamicPseudoType: the type the value implies).
func anyToCty(x any, t cty.Type) (cty.Value, error) {
	if x == nil {
		return cty.NullVal(t), nil
	}
	b, err := json.Marshal(x)
	if err != nil {
		return cty.NilVal, err
	}
	it, err := ctyjson.ImpliedType(b)
	if err != nil {
		return cty.NilVal, err
	}
	v, err := ctyjson.Unmarshal(b, it)
	if err != nil {
		return cty.NilVal, err
	}
	if t == cty.DynamicPseudoType {
		return v, nil
	}
	return convertTo(v, t)
}

func convertTo(v cty.Value, t cty.Type) (cty.Value, error) {
	out, err := convert.Convert(v, t)
	if err != nil {
		return cty.NilVal, fmt.Errorf("not a %s: %w", t.FriendlyName(), err)
	}
	return out, nil
}

// jsonSchemaType is a Terraform type as a JSON schema type ("" for any).
func jsonSchemaType(t cty.Type) string {
	switch {
	case t == cty.String:
		return "string"
	case t == cty.Number:
		return "number"
	case t == cty.Bool:
		return "boolean"
	case t.IsListType(), t.IsSetType(), t.IsTupleType():
		return "array"
	case t.IsMapType(), t.IsObjectType():
		return "object"
	}
	return ""
}

// modFuncs are the functions a module's expressions evaluate with:
// tfFuncs, but can and try as Terraform has them (they catch the error of
// their argument expression, not just of its value), plus the few
// Terraform functions modules commonly use in names and conditions.
var modFuncs = func() map[string]function.Function {
	fs := map[string]function.Function{}
	for k, v := range tfFuncs {
		fs[k] = v
	}
	fs["can"] = tryfunc.CanFunc
	fs["try"] = tryfunc.TryFunc
	str2 := func(f func(s, x string) bool) function.Function {
		return function.New(&function.Spec{
			Params: []function.Parameter{{Name: "str", Type: cty.String}, {Name: "x", Type: cty.String}},
			Type:   function.StaticReturnType(cty.Bool),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				return cty.BoolVal(f(args[0].AsString(), args[1].AsString())), nil
			},
		})
	}
	fs["startswith"] = str2(strings.HasPrefix)
	fs["endswith"] = str2(strings.HasSuffix)
	fs["strcontains"] = str2(strings.Contains)
	bools := func(all bool) function.Function {
		return function.New(&function.Spec{
			Params: []function.Parameter{{Name: "list", Type: cty.List(cty.Bool)}},
			Type:   function.StaticReturnType(cty.Bool),
			Impl: func(args []cty.Value, _ cty.Type) (cty.Value, error) {
				for it := args[0].ElementIterator(); it.Next(); {
					_, v := it.Element()
					if v.IsNull() {
						continue
					}
					if v.True() != all {
						return cty.BoolVal(!all), nil
					}
				}
				return cty.BoolVal(all), nil
			},
		})
	}
	fs["alltrue"] = bools(true)
	fs["anytrue"] = bools(false)
	return fs
}()

func jsonUnmarshalStr(s string, v any) error { return json.Unmarshal([]byte(s), v) }

// jsonText is a value as compact JSON, for reports.
func jsonText(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}
