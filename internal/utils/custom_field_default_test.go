package utils

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCustomFieldDefaultForAPI(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ cfType, value, want string }{
		{"text", "42", `"42"`},
		{"text", "true", `"true"`},
		{"text", `"quoted"`, `"\"quoted\""`},
		{"longtext", `{"a": 1}`, `"{\"a\": 1}"`},
		{"date", "2026-01-02", `"2026-01-02"`},
		{"datetime", "2026-01-02 03:04:05", `"2026-01-02 03:04:05"`},
		{"url", "https://example.com", `"https://example.com"`},
		{"select", "1", `"1"`},
		{"integer", "42", `42`},
		{"integer", "9007199254740993", `9007199254740993`},
		{"integer", "x", `"x"`},
		{"integer", "", `""`},
		{"decimal", "1.50", `1.5`},
		{"boolean", "true", `true`},
		{"boolean", "false", `false`},
		{"boolean", "yes", `"yes"`},
		{"json", `{ "b": 9007199254740993, "a": [1, null] }`, `{"b":9007199254740993,"a":[1,null]}`},
		{"json", `"text"`, `"text"`},
		{"json", `null`, `null`},
		{"json", `plain`, `"plain"`},
		{"multiselect", `["a", "b"]`, `["a","b"]`},
		{"multiselect", `a, b`, `["a","b"]`},
		{"multiselect", `[]`, `[]`},
		{"multiselect", ``, `""`},
		{"object", "5", `5`},
		{"multiobject", `["2", 1]`, `[2,1]`},
	} {
		got, err := json.Marshal(CustomFieldDefaultForAPI(tc.cfType, tc.value))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tc.want {
			t.Errorf("%s %q: sent %s, want %s", tc.cfType, tc.value, got, tc.want)
		}
	}
}

func TestCustomFieldDefaultFromAPI(t *testing.T) {
	t.Parallel()
	null := types.StringNull()
	s := types.StringValue
	for _, tc := range []struct {
		cfType, returned string
		current, want    types.String
	}{
		// Defaults that provider 0.1.1 could set, with the state it wrote.
		{"text", `"42"`, s("42"), s("42")},
		{"text", `"\"quoted\""`, s(`"quoted"`), s(`"quoted"`)},
		{"longtext", `"{\"a\": 1}"`, s(`{"a": 1}`), s(`{"a": 1}`)},
		{"date", `"2026-01-02"`, s("2026-01-02"), s("2026-01-02")},
		{"datetime", `"2026-01-02 03:04:05"`, s("2026-01-02 03:04:05"), s("2026-01-02 03:04:05")},
		{"select", `"a"`, s("a"), s("a")},
		{"decimal", `"1.50"`, s("1.50"), s("1.50")},
		{"multiselect", `"a"`, s("a"), s("a")},
		{"json", `"plain"`, s("plain"), s("plain")},
		{"integer", `""`, s(""), s("")},
		{"multiselect", `""`, s(""), s("")},
		{"json", `""`, s(""), s("")},

		// 0.1.1 stored the text instead of the object: a difference to repair.
		{"json", `"{\"a\": 1}"`, s(`{"a": 1}`), s(`"{\"a\": 1}"`)},

		// The same value in another spelling.
		{"integer", `42`, s("42"), s("42")},
		{"decimal", `1.5`, s("1.50"), s("1.50")},
		{"boolean", `true`, s("true"), s("true")},
		{"json", `{"a": 1, "b": "<"}`, s(`{ "b": "<", "a": 1.0 }`), s(`{ "b": "<", "a": 1.0 }`)},
		{"json", `null`, s("null"), s("null")},
		{"json", `"plain"`, s(`"plain"`), s(`"plain"`)},
		{"multiselect", `["a", "b"]`, s("a,b"), s("a,b")},
		{"multiselect", `["a", "b"]`, s(`[ "a", "b" ]`), s(`[ "a", "b" ]`)},
		{"object", `5`, s("5"), s("5")},
		{"multiobject", `[2, 1]`, s(`["1","2"]`), s(`["1","2"]`)},
		{"text", `42`, s("42"), s("42")},

		// Changed or removed in NetBox.
		{"text", `"b"`, s("a"), s("b")},
		{"integer", `1000000`, s("42"), s("1000000")},
		{"boolean", `false`, s("true"), s("false")},
		{"json", `{"a": 2}`, s(`{"a": 1}`), s(`{"a":2}`)},
		{"json", `[]`, s(`{}`), s(`[]`)},
		{"multiselect", `["b"]`, s("a,b"), s(`["b"]`)},
		{"object", `6`, s("5"), s("6")},
		{"multiobject", `[1]`, s("[1,2]"), s("[1]")},
		{"text", `null`, s("a"), null},
		{"json", `null`, s(`{"a": 1}`), null},

		// Import and data source.
		{"integer", `42`, null, s("42")},
		{"decimal", `0.1`, null, s("0.1")},
		{"boolean", `true`, null, s("true")},
		{"json", `{"b": 1, "a": null}`, null, s(`{"a":null,"b":1}`)},
		{"multiselect", `["a", "b"]`, null, s(`["a","b"]`)},
		{"multiobject", `[1, 2]`, null, s("[1,2]")},
		{"text", `null`, null, null},
	} {
		var value interface{}
		if err := json.Unmarshal([]byte(tc.returned), &value); err != nil {
			t.Fatal(err)
		}
		if got := CustomFieldDefaultFromAPI(tc.cfType, value, tc.current); !got.Equal(tc.want) {
			t.Errorf("%s %s with state %s: got %s, want %s", tc.cfType, tc.returned, tc.current, got, tc.want)
		}
	}
}

func TestSameCustomFieldDefault(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cfType, a, b string
		want         bool
	}{
		{"json", `{"a": 1, "b": 2}`, `{"b":2,"a":1}`, true},
		{"json", `{"a": 1}`, `{"a": 2}`, false},
		{"json", `{"a": 1}`, `"{\"a\": 1}"`, false},
		{"text", `{"a": 1}`, `{"a":1}`, false},
		{"text", `1.0`, `1`, false},
		{"decimal", `1.0`, `1`, true},
		{"multiselect", `a,b`, `["a","b"]`, true},
		{"multiobject", `[1,2]`, `["2","1"]`, true},
		{"integer", "1", "2", false},
	} {
		if got := SameCustomFieldDefault(tc.cfType, types.StringValue(tc.a), types.StringValue(tc.b)); got != tc.want {
			t.Errorf("%s: %s and %s: got %v, want %v", tc.cfType, tc.a, tc.b, got, tc.want)
		}
	}
	if SameCustomFieldDefault("json", types.StringNull(), types.StringValue("null")) {
		t.Error("removing the default isn't a change")
	}
}
