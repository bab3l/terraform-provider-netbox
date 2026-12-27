package resources

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// An invalid quantity must be reported when the request is built, even though
// validation normally catches it first.
func TestNumericStringAttributes(t *testing.T) {
	t.Parallel()
	parse := map[string]func(types.String, *diag.Diagnostics) (got float64, ok bool){
		"int32": func(v types.String, diags *diag.Diagnostics) (float64, bool) {
			if n := int32Attribute("quantity", v, diags); n != nil {
				return float64(*n), true
			}
			return 0, false
		},
		"decimal": func(v types.String, diags *diag.Diagnostics) (float64, bool) {
			if f := decimalAttribute("quantity", v, diags); f != nil {
				return *f, true
			}
			return 0, false
		},
		"width": func(v types.String, diags *diag.Diagnostics) (float64, bool) {
			if w := rackWidth(v, diags); w != nil {
				return float64(*w), true
			}
			return 0, false
		},
	}
	for _, tc := range []struct {
		kind    string
		value   types.String
		want    float64
		wantErr bool
	}{
		{"int32", types.StringValue("2147483647"), 2147483647, false},
		{"int32", types.StringValue("2147483648"), 0, true},
		{"int32", types.StringValue("100GB"), 0, true},
		{"int32", types.StringValue("4.5"), 0, true},
		{"int32", types.StringValue(""), 0, true},
		{"decimal", types.StringValue("12.5"), 12.5, false},
		{"decimal", types.StringValue("12.5kg"), 0, true},
		{"width", types.StringValue("19"), 19, false},
		{"width", types.StringValue("20"), 0, true},
		{"width", types.StringValue("19in"), 0, true},
	} {
		var diags diag.Diagnostics
		got, ok := parse[tc.kind](tc.value, &diags)
		if ok == tc.wantErr || got != tc.want || diags.HasError() != tc.wantErr {
			t.Errorf("%s %s: got %v, %v, %v", tc.kind, tc.value, got, ok, diags)
		}
		for _, d := range diags {
			if !strings.Contains(d.Detail(), "quantity") && !strings.Contains(d.Detail(), "width") || !strings.Contains(d.Detail(), tc.value.ValueString()) {
				t.Errorf("%s %s: the error doesn't name the attribute and value: %s", tc.kind, tc.value, d.Detail())
			}
		}
	}
	for kind, f := range parse {
		for _, value := range []types.String{types.StringNull(), types.StringUnknown()} {
			var diags diag.Diagnostics
			if _, ok := f(value, &diags); ok || len(diags) > 0 {
				t.Errorf("%s %s: got a value or %v, want neither", kind, value, diags)
			}
		}
	}
}
