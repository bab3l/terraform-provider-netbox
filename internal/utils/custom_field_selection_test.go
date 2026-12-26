package utils

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The same custom fields as NetBox 4.6 and 4.7 return them. Only select and
// multiselect values differ.
const (
	customFieldsNetBox46 = `{
		"sel": "a", "multi": ["a", "b"], "empty_multi": [], "text": "hello", "int": 5, "dec": 1.5, "bool": true,
		"date": "2026-01-02", "obj": {"id": 3, "url": "http://nb/3/", "display": "S"}, "unset": null,
		"lookalike": {"value": "a", "label": "A"}, "lookalikes": [{"value": "a", "label": "A"}]
	}`
	customFieldsNetBox47 = `{
		"sel": {"value": "a", "label": "A"}, "multi": [{"value": "a", "label": "A"}, {"value": "b", "label": "B"}],
		"empty_multi": [], "text": "hello", "int": 5, "dec": 1.5, "bool": true,
		"date": "2026-01-02", "obj": {"id": 3, "url": "http://nb/3/", "display": "S"}, "unset": null,
		"lookalike": {"value": "a", "label": "A"}, "lookalikes": [{"value": "a", "label": "A"}]
	}`
)

func decodeCustomFields(t *testing.T, s string) map[string]interface{} {
	t.Helper()
	var m map[string]interface{}
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func modelsByName(models []CustomFieldModel) map[string][2]string {
	m := make(map[string][2]string, len(models))
	for _, cf := range models {
		m[cf.Name.ValueString()] = [2]string{cf.Type.ValueString(), cf.Value.ValueString()}
	}
	return m
}

func TestSelectionValuesWithKnownType(t *testing.T) {
	t.Parallel()
	for release, body := range map[string]string{"4.6": customFieldsNetBox46, "4.7": customFieldsNetBox47} {
		for _, want := range [][3]string{
			{"sel", "select", "a"},
			{"sel", "selection", "a"},
			{"sel", "text", "a"}, // worked before 4.7 for a select field, so it still must
			{"multi", "multiselect", "a,b"},
			{"multi", "multiple", "a,b"},
			{"empty_multi", "multiselect", ""},
			{"unset", "select", ""},
			{"text", "text", "hello"},
			{"int", "integer", "5"},
			{"bool", "boolean", "true"},
			{"date", "date", "2026-01-02"},
			{"lookalike", "json", `{"label":"A","value":"a"}`},
			{"lookalikes", "json", `[{"label":"A","value":"a"}]`},
		} {
			got := MapToCustomFieldModels(decodeCustomFields(t, body), []CustomFieldModel{{
				Name: types.StringValue(want[0]), Type: types.StringValue(want[1]),
			}})
			if len(got) != 1 || got[0].Type.ValueString() != want[1] || got[0].Value.ValueString() != want[2] {
				t.Errorf("NetBox %s, %s as %s: got %v, want %q", release, want[0], want[1], got, want[2])
			}
		}
	}
}

func TestSelectionValuesWithUnknownType(t *testing.T) {
	t.Parallel()
	fields := decodeCustomFields(t, customFieldsNetBox47)
	for mapper, got := range map[string]map[string][2]string{
		"data source": modelsByName(MapAllCustomFieldsToModels(fields)),
		"import":      modelsByName(BuildCustomFieldModelsFromAPI(fields)),
	} {
		for name, want := range map[string][2]string{
			"sel":   {"select", "a"},
			"multi": {"multiselect", "a,b"},
			"text":  {"text", "hello"},
			"obj":   {"json", `{"display":"S","id":3,"url":"http://nb/3/"}`},
			// A json field with exactly this content can't be told apart.
			"lookalike":  {"select", "a"},
			"lookalikes": {"multiselect", "a"},
		} {
			if got[name] != want {
				t.Errorf("%s: %s = %q, want %q", mapper, name, got[name], want)
			}
		}
		if _, ok := got["unset"]; ok {
			t.Errorf("%s: a field without a value is listed", mapper)
		}
	}
}

func TestSelectionShape(t *testing.T) {
	t.Parallel()
	for _, body := range []string{
		`"a"`, `5`, `null`, `[]`, `{}`, `["a"]`,
		`{"value": "a"}`, `{"label": "A"}`, `{"value": 1, "label": "A"}`, `{"value": "a", "label": null}`,
		`{"value": "a", "label": "A", "id": 1}`,
		`[{"value": "a", "label": "A"}, "b"]`,
	} {
		var v interface{}
		if err := json.Unmarshal([]byte(body), &v); err != nil {
			t.Fatal(err)
		}
		got, kind := unwrapSelection(v)
		if after, _ := json.Marshal(got); kind != "" || string(after) != mustCompact(t, v) {
			t.Errorf("%s was taken for a %s: %s", body, kind, after)
		}
	}
}

func mustCompact(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCustomFieldFiltersMatchSelectionsByValue(t *testing.T) {
	t.Parallel()
	for release, body := range map[string]string{"4.6": customFieldsNetBox46, "4.7": customFieldsNetBox47} {
		fields := decodeCustomFields(t, body)
		for filter, want := range map[string]bool{
			"sel=a": true, "sel=A": false, "sel=b": false, "multi=[a b]": true, "text=hello": true, "unset=": false, "missing=a": false,
		} {
			filters, diags := ParseCustomFieldValueFilters([]string{filter})
			if diags.HasError() {
				t.Fatal(diags)
			}
			if got := MatchesCustomFieldFilters(fields, nil, filters); got != want {
				t.Errorf("NetBox %s: filter %q matched = %v, want %v", release, filter, got, want)
			}
		}
	}
}

func TestURLSchemeAddedByNetBoxIsNotAChange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ configured, returned, want string }{
		{"example.com/a", "example.com/a", "example.com/a"},         // before 4.7
		{"example.com/a", "https://example.com/a", "example.com/a"}, // 4.7
		{"https://example.com", "https://example.com", "https://example.com"},
		{"http://example.com", "https://example.com", "https://example.com"},
		{"example.com", "http://example.com", "http://example.com"},
		{"example.com", "https://example.org", "https://example.org"},
		{"", "https://example.com", "https://example.com"},
	} {
		got := MapToCustomFieldModels(map[string]interface{}{"link": tc.returned}, []CustomFieldModel{{
			Name: types.StringValue("link"), Type: types.StringValue("url"), Value: types.StringValue(tc.configured),
		}})
		if got[0].Value.ValueString() != tc.want {
			t.Errorf("configured %q, returned %q: got %q, want %q", tc.configured, tc.returned, got[0].Value.ValueString(), tc.want)
		}
	}
}
