package choices

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type color string

type group int32

var (
	colors = []color{"red", "green", ""}
	groups = []group{1, 2, 5, 14, 15, 16, 20}
)

func accepts(v validator.String, value string) bool {
	var resp validator.StringResponse
	v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
	return !resp.Diagnostics.HasError()
}

func TestOneOf(t *testing.T) {
	for _, tc := range []struct {
		name      string
		validator validator.String
		value     string
		want      bool
	}{
		{"allowed", OneOf(colors), "red", true},
		{"unknown", OneOf(colors), "blue", false},
		{"empty is not accepted by default", OneOf(colors), "", false},
		{"empty as extra", OneOf(colors, ""), "", true},
		{"other extra", OneOf(colors, "", "blue"), "blue", true},
		{"number as string", OneOf(groups), "14", true},
		{"unknown number as string", OneOf(groups), "3", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := accepts(tc.validator, tc.value); got != tc.want {
				t.Errorf("accepts(%q) = %v, want %v", tc.value, got, tc.want)
			}
		})
	}
}

func TestInt64OneOf(t *testing.T) {
	for value, want := range map[int64]bool{14: true, 3: false} {
		var resp validator.Int64Response
		Int64OneOf(groups).ValidateInt64(context.Background(), validator.Int64Request{ConfigValue: types.Int64Value(value)}, &resp)
		if got := !resp.Diagnostics.HasError(); got != want {
			t.Errorf("accepts(%d) = %v, want %v", value, got, want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{List(colors), "`red`, `green`"},
		{ExtensibleList(colors), "`red`, `green`, and any value that an administrator added with NetBox's `FIELD_CHOICES` setting"},
		{List(groups[:3]), "`1`, `2`, `5`"},
		{Ranges(groups), "`1`, `2`, `5`, `14` to `16`, `20`"},
		{Ranges(groups[:2]), "`1`, `2`"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %s, want %s", tc.got, tc.want)
		}
	}
}
