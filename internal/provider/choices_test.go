package provider

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// TestAcceptedValuesAreKept checks that every value a validator accepted when
// the hand-written lists were replaced is still accepted. The usual reason for a
// failure is a go-netbox update that dropped a value: if a supported NetBox
// release still has it, pass it to choices.OneOf as an extra value. Remove it
// from testdata/accepted_values.json only when no supported release does.
// Values that are added don't have to be recorded.
func TestAcceptedValuesAreKept(t *testing.T) {
	data, err := os.ReadFile("testdata/accepted_values.json")
	if err != nil {
		t.Fatal(err)
	}
	var accepted map[string][]string
	if err := json.Unmarshal(data, &accepted); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	attributes := resourceAttributes()

	for name, values := range accepted {
		for _, value := range values {
			switch attribute := attributes[name].(type) {
			case schema.StringAttribute:
				for _, v := range attribute.Validators {
					var resp validator.StringResponse
					v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
					if resp.Diagnostics.HasError() {
						t.Errorf("%s no longer accepts %q: %s", name, value, v.Description(ctx))
					}
				}
			case schema.Int64Attribute:
				number, err := strconv.ParseInt(value, 10, 64)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, v := range attribute.Validators {
					var resp validator.Int64Response
					v.ValidateInt64(ctx, validator.Int64Request{ConfigValue: types.Int64Value(number)}, &resp)
					if resp.Diagnostics.HasError() {
						t.Errorf("%s no longer accepts %s: %s", name, value, v.Description(ctx))
					}
				}
			default:
				t.Errorf("%s: the schema has no string or integer attribute of this name (%T)", name, attribute)
			}
		}
	}
}

// resourceAttributes returns the top-level attributes of all resources by
// "netbox_type.attribute".
func resourceAttributes() map[string]schema.Attribute {
	ctx := context.Background()
	attributes := map[string]schema.Attribute{}
	for _, newResource := range (&NetboxProvider{}).Resources(ctx) {
		r := newResource()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "netbox"}, &meta)
		var resp resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &resp)
		for name, attribute := range resp.Schema.Attributes {
			attributes[meta.TypeName+"."+name] = attribute
		}
	}
	return attributes
}

// TestExtensibleChoicesHaveNoValueList covers every string attribute whose NetBox
// choice set has a key, which lets administrators add values to it with
// FIELD_CHOICES. The provider can't know those values, so it must not reject any.
// Whether it accepts an empty string is recorded because that must not change.
func TestExtensibleChoicesHaveNoValueList(t *testing.T) {
	ctx := context.Background()
	attributes := resourceAttributes()
	for name, acceptsEmpty := range map[string]bool{
		"netbox_circuit.status":                    false,
		"netbox_circuit_group_assignment.priority": true,
		"netbox_cluster.status":                    true,
		"netbox_device.airflow":                    true,
		"netbox_device.status":                     false,
		"netbox_device_type.airflow":               true,
		"netbox_ip_address.status":                 true,
		"netbox_ip_range.status":                   true,
		"netbox_journal_entry.kind":                true,
		"netbox_location.status":                   false,
		"netbox_module.status":                     true,
		"netbox_module_type.airflow":               true,
		"netbox_power_feed.status":                 true,
		"netbox_prefix.status":                     true,
		"netbox_rack.airflow":                      false,
		"netbox_rack.status":                       false,
		"netbox_site.status":                       false,
		"netbox_tunnel.status":                     false,
		"netbox_virtual_circuit.status":            false,
		"netbox_virtual_device_context.status":     false,
		"netbox_virtual_machine.status":            true,
		"netbox_vlan.status":                       true,
		"netbox_wireless_lan.status":               true,
	} {
		attribute, ok := attributes[name].(schema.StringAttribute)
		if !ok {
			t.Errorf("%s: the schema has no string attribute of this name", name)
			continue
		}
		for value, want := range map[string]bool{"added-by-an-administrator": true, "": acceptsEmpty} {
			accepted := true
			for _, v := range attribute.Validators {
				var resp validator.StringResponse
				v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
				accepted = accepted && !resp.Diagnostics.HasError()
			}
			if accepted != want {
				t.Errorf("%s accepts %q: %v, want %v", name, value, accepted, want)
			}
		}
	}
}

// handWrittenValues are the attributes whose values go-netbox has no list for.
// NetBox declares object types as plain strings in its API schema.
var handWrittenValues = map[string]bool{
	"assigned_object_type": true,
	"interface_type":       true,
	"member_type":          true,
	"parent_object_type":   true,
	"scope_type":           true,
	"termination_type":     true,
	// The type of a custom field value also accepts the provider's legacy names.
	"attributes.go:type": true,
}

// "Valid values: `a`" in one string literal, as opposed to
// "Valid values: " + choices.List(...).
var writtenOutValues = regexp.MustCompile("(?i)valid values( are| include)?:? *[`']|valid values: *\\w")

// TestChoiceValuesAreNotWrittenByHand finds validators and descriptions that
// list values themselves, where package choices should provide them.
func TestChoiceValuesAreNotWrittenByHand(t *testing.T) {
	for _, dir := range []string{"resources", "datasources", "schema"} {
		files, err := filepath.Glob(filepath.Join("..", dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no source files in %s: %v", dir, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			fset := token.NewFileSet()
			parsed, err := parser.ParseFile(fset, file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			ast.Walk(handWrittenFinder{t: t, fset: fset, file: filepath.Base(file)}, parsed)
		}
	}
}

// handWrittenFinder reports hand-written values, and knows the attribute it is in.
type handWrittenFinder struct {
	t         *testing.T
	fset      *token.FileSet
	file      string
	attribute string
}

func (f handWrittenFinder) Visit(node ast.Node) ast.Visitor {
	switch n := node.(type) {
	case *ast.KeyValueExpr:
		if key, ok := n.Key.(*ast.BasicLit); ok && key.Kind == token.STRING {
			f.attribute, _ = strconv.Unquote(key.Value)
		}
	case *ast.SelectorExpr:
		pkg, ok := n.X.(*ast.Ident)
		if ok && n.Sel.Name == "OneOf" && strings.HasSuffix(pkg.Name, "validator") {
			f.report(n, pkg.Name+".OneOf")
		}
	case *ast.BasicLit:
		if n.Kind == token.STRING {
			if text, err := strconv.Unquote(n.Value); err == nil && writtenOutValues.MatchString(text) {
				f.report(n, "description")
			}
		}
	}
	return f
}

func (f handWrittenFinder) report(node ast.Node, what string) {
	if handWrittenValues[f.attribute] || handWrittenValues[f.file+":"+f.attribute] {
		return
	}
	f.t.Errorf("%s: %s of %q lists its values by hand. Use choices.OneOf and choices.List with go-netbox's list, "+
		"or add the attribute to handWrittenValues if it isn't a choice field in NetBox's API.",
		f.fset.Position(node.Pos()), what, f.attribute)
}
