package utils

import (
	"encoding/json"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCustomFieldValueSent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ cfType, value, want string }{
		{"decimal", "1.50", "1.5"},
		{"decimal", "2.0", "2"},
		{"decimal", "x", `"x"`},
		{"decimal", "NaN", `"NaN"`},
		{"datetime", "2026-01-02 03:04:05", `"2026-01-02 03:04:05"`},
		{"object", "5", "5"},
		{"object", "core", `"core"`},
		{"object", "", "null"},
		{"multiobject", "[2,1]", "[2,1]"},
		{"multiobject", `["2", "1"]`, "[2,1]"},
		{"multiobject", "[]", "[]"},
		{"multiobject", "", "null"},
		{"multiobject", "2,1", `"2,1"`},
		{"multiobject", "null", `"null"`},
		{"multiobject", "[1.5]", `"[1.5]"`},
	} {
		sent := CustomFieldsToMap([]CustomFieldModel{{
			Name: types.StringValue("f"), Type: types.StringValue(tc.cfType), Value: types.StringValue(tc.value),
		}})
		got, err := json.Marshal(sent["f"])
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%s %q: sent %s, want %s", tc.cfType, tc.value, got, tc.want)
		}
	}
}

func TestCustomFieldValueRead(t *testing.T) {
	t.Parallel()
	const objects = `[{"id": 1, "url": "http://nb/1/", "display": "a"}, {"id": 2, "url": "http://nb/2/", "display": "z"}]`
	for _, tc := range []struct{ cfType, configured, returned, want string }{
		{"decimal", "1.50", `1.5`, "1.50"},
		{"decimal", "2.0", `2`, "2.0"},
		{"decimal", "", `0.1`, "0.1"}, // import
		{"decimal", "", `10000000000000000`, "10000000000000000"},
		{"decimal", "1.5", `1.6`, "1.6"},
		{"decimal", "1.50", `"1.5"`, "1.50"}, // written earlier with type text
		{"decimal", "", `"1.50"`, "1.5"},
		{"decimal", "1.5", `null`, ""},
		{"datetime", "2026-01-02 03:04:05", `"2026-01-02T03:04:05"`, "2026-01-02 03:04:05"},
		{"datetime", "2026-01-02T03:04:05+00:00", `"2026-01-02T03:04:05Z"`, "2026-01-02T03:04:05+00:00"},
		{"datetime", "2026-01-02T03:04:05.5", `"2026-01-02T03:04:05.500000"`, "2026-01-02T03:04:05.5"},
		{"datetime", "2026-01-02T03:04", `"2026-01-02T03:04:00"`, "2026-01-02T03:04"},
		{"datetime", "2026-01-02", `"2026-01-02T00:00:00"`, "2026-01-02"},
		{"datetime", "2026-01-02T03:04:05", `"2026-01-02T03:04:05Z"`, "2026-01-02T03:04:05Z"}, // offset added
		{"datetime", "2026-01-02T03:04:05", `"2026-01-02T03:04:06"`, "2026-01-02T03:04:06"},
		{"datetime", "", `"2026-01-02T03:04:05"`, "2026-01-02T03:04:05"},
		{"object", "1", `{"id": 1, "url": "http://nb/1/", "display": "a"}`, "1"},
		{"object", "2", `{"id": 1, "url": "http://nb/1/", "display": "a"}`, "1"},
		{"object", "", `{"id": 12345678, "url": "http://nb/1/", "display": "a"}`, "12345678"},
		{"object", "1", `null`, ""},
		{"multiobject", "[2,1]", objects, "[2,1]"},
		{"multiobject", `["2","1"]`, objects, `["2","1"]`},
		{"multiobject", "[1,2,2]", objects, "[1,2,2]"},
		{"multiobject", "[1]", objects, "[1,2]"},
		{"multiobject", "", objects, "[1,2]"},
		{"multiobject", "[]", `[]`, "[]"},
		{"multiobject", "[1]", `[]`, "[]"},
	} {
		var value interface{}
		if err := json.Unmarshal([]byte(tc.returned), &value); err != nil {
			t.Fatal(err)
		}
		got := MapToCustomFieldModels(map[string]interface{}{"f": value}, []CustomFieldModel{{
			Name: types.StringValue("f"), Type: types.StringValue(tc.cfType), Value: types.StringValue(tc.configured),
		}})
		if got[0].Value.ValueString() != tc.want {
			t.Errorf("%s %q, returned %s: got %q, want %q", tc.cfType, tc.configured, tc.returned, got[0].Value.ValueString(), tc.want)
		}
	}
}

func TestCustomFieldValueInDataSource(t *testing.T) {
	t.Parallel()
	for returned, want := range map[string][2]string{
		// As before.
		`5`:            {"integer", "5"},
		`2.0`:          {"integer", "2"},
		`-3`:           {"integer", "-3"},
		`123456789012`: {"integer", "123456789012"},
		`"hello"`:      {"text", "hello"},
		`"2026-01-02"`: {"text", "2026-01-02"},
		`["a", "b"]`:   {"multiselect", "a,b"},
		`[]`:           {"multiselect", ""},
		`{"id": 1, "url": "http://nb/1/", "display": "a"}`: {"json", `{"display":"a","id":1,"url":"http://nb/1/"}`},
		// The fraction used to be rounded away.
		`1.5`:  {"decimal", "1.5"},
		`-0.1`: {"decimal", "-0.1"},
		// These used to be a multiselect of Go-formatted text.
		`[{"id": 1, "display": "a"}]`: {"json", `[{"display":"a","id":1}]`},
		`["a", 1]`:                    {"json", `["a",1]`},
	} {
		var value interface{}
		if err := json.Unmarshal([]byte(returned), &value); err != nil {
			t.Fatal(err)
		}
		got := MapAllCustomFieldsToModels(map[string]interface{}{"f": value})[0]
		if got.Type.ValueString() != want[0] || got.Value.ValueString() != want[1] {
			t.Errorf("%s: got %s %q, want %s %q", returned, got.Type.ValueString(), got.Value.ValueString(), want[0], want[1])
		}
	}
}

func TestImportHintsAcceptEveryFieldType(t *testing.T) {
	t.Parallel()
	for _, cfType := range netbox.AllowedCustomFieldTypeValueEnumValues {
		var diags diag.Diagnostics
		got := ParseCustomFieldIdentityEntries([]string{"f:" + string(cfType)}, &diags)
		if diags.HasError() || len(got) != 1 || got[0].Type.ValueString() != string(cfType) {
			t.Errorf("%s: got %v, %v", cfType, got, diags)
		}
	}
}

func TestLargeIntegerValueHasNoExponent(t *testing.T) {
	t.Parallel()
	got := MapToCustomFieldModels(map[string]interface{}{"f": 4200000001.0}, []CustomFieldModel{{
		Name: types.StringValue("f"), Type: types.StringValue("integer"), Value: types.StringValue("4200000001"),
	}})
	if got[0].Value.ValueString() != "4200000001" {
		t.Errorf("got %s", got[0].Value)
	}
}
