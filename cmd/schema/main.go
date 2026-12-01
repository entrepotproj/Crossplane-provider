// Command schema writes the Entrepot Terraform provider's schema in the
// format of `terraform providers schema -json`, which Upjet generates the
// Crossplane APIs from. It reads the schema from the provider in-process,
// so no Terraform CLI is needed.
//
//	go run ./cmd/schema config/schema.json
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/entrepotproj/crossplane-provider/internal/tfprovider"
)

// source is the provider's address in the Terraform registry.
const source = "registry.terraform.io/entrepotproj/entrepot"

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: schema <output.json>")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "schema:", err)
		os.Exit(1)
	}
}

func run(out string) error {
	srv, err := providerserver.NewProtocol6WithError(tfprovider.New())()
	if err != nil {
		return err
	}
	resp, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		return err
	}
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			return fmt.Errorf("%s: %s", d.Summary, d.Detail)
		}
	}
	res, ds := map[string]any{}, map[string]any{}
	for name, s := range resp.ResourceSchemas {
		res[name] = schemaJSON(s)
	}
	for name, s := range resp.DataSourceSchemas {
		ds[name] = schemaJSON(s)
	}
	doc := map[string]any{"format_version": "1.0", "provider_schemas": map[string]any{
		source: map[string]any{"provider": schemaJSON(resp.Provider), "resource_schemas": res, "data_source_schemas": ds},
	}}
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(out, append(b, '\n'), 0o644)
}

func schemaJSON(s *tfprotov6.Schema) map[string]any {
	return map[string]any{"version": s.Version, "block": blockJSON(s.Block)}
}

func blockJSON(b *tfprotov6.SchemaBlock) map[string]any {
	out := map[string]any{"description_kind": kind(b.DescriptionKind)}
	if b.Description != "" {
		out["description"] = b.Description
	}
	if b.Deprecated {
		out["deprecated"] = true
	}
	if len(b.Attributes) > 0 {
		attrs := map[string]any{}
		for _, a := range b.Attributes {
			attrs[a.Name] = attrJSON(a)
		}
		out["attributes"] = attrs
	}
	if len(b.BlockTypes) > 0 {
		bts := map[string]any{}
		for _, bt := range b.BlockTypes {
			m := map[string]any{"nesting_mode": blockNesting[bt.Nesting], "block": blockJSON(bt.Block)}
			if bt.MinItems > 0 {
				m["min_items"] = bt.MinItems
			}
			if bt.MaxItems > 0 {
				m["max_items"] = bt.MaxItems
			}
			bts[bt.TypeName] = m
		}
		out["block_types"] = bts
	}
	return out
}

var blockNesting = map[tfprotov6.SchemaNestedBlockNestingMode]string{
	tfprotov6.SchemaNestedBlockNestingModeSingle: "single", tfprotov6.SchemaNestedBlockNestingModeList: "list",
	tfprotov6.SchemaNestedBlockNestingModeSet: "set", tfprotov6.SchemaNestedBlockNestingModeMap: "map",
	tfprotov6.SchemaNestedBlockNestingModeGroup: "group",
}

var objectNesting = map[tfprotov6.SchemaObjectNestingMode]string{
	tfprotov6.SchemaObjectNestingModeSingle: "single", tfprotov6.SchemaObjectNestingModeList: "list",
	tfprotov6.SchemaObjectNestingModeSet: "set", tfprotov6.SchemaObjectNestingModeMap: "map",
}

func attrJSON(a *tfprotov6.SchemaAttribute) map[string]any {
	out := map[string]any{"description_kind": kind(a.DescriptionKind)}
	if a.Description != "" {
		out["description"] = a.Description
	}
	if a.NestedType != nil {
		attrs := map[string]any{}
		for _, na := range a.NestedType.Attributes {
			attrs[na.Name] = attrJSON(na)
		}
		out["nested_type"] = map[string]any{"attributes": attrs, "nesting_mode": objectNesting[a.NestedType.Nesting]}
	} else {
		out["type"] = ctyType(a.Type)
	}
	for k, v := range map[string]bool{"required": a.Required, "optional": a.Optional, "computed": a.Computed,
		"sensitive": a.Sensitive, "deprecated": a.Deprecated, "write_only": a.WriteOnly} {
		if v {
			out[k] = true
		}
	}
	return out
}

func kind(k tfprotov6.StringKind) string {
	if k == tfprotov6.StringKindMarkdown {
		return "markdown"
	}
	return "plain"
}

// ctyType renders a type in Terraform's JSON type syntax.
func ctyType(t tftypes.Type) any {
	switch v := t.(type) {
	case tftypes.List:
		return []any{"list", ctyType(v.ElementType)}
	case tftypes.Set:
		return []any{"set", ctyType(v.ElementType)}
	case tftypes.Map:
		return []any{"map", ctyType(v.ElementType)}
	case tftypes.Object:
		attrs := map[string]any{}
		for k, at := range v.AttributeTypes {
			attrs[k] = ctyType(at)
		}
		if len(v.OptionalAttributes) > 0 {
			opt := make([]string, 0, len(v.OptionalAttributes))
			for k := range v.OptionalAttributes {
				opt = append(opt, k)
			}
			return []any{"object", attrs, opt}
		}
		return []any{"object", attrs}
	case tftypes.Tuple:
		elems := make([]any, 0, len(v.ElementTypes))
		for _, e := range v.ElementTypes {
			elems = append(elems, ctyType(e))
		}
		return []any{"tuple", elems}
	}
	switch {
	case t.Equal(tftypes.String):
		return "string"
	case t.Equal(tftypes.Number):
		return "number"
	case t.Equal(tftypes.Bool):
		return "bool"
	case t.Equal(tftypes.DynamicPseudoType):
		return "dynamic"
	}
	panic(fmt.Sprintf("unsupported type %v", t))
}
