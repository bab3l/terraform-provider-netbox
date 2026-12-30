package customobjects

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func decode(t *testing.T, text string) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

// What NetBox 4.7.8 with version 1.0.1 of the plugin returns for a configured value.
func TestEqual(t *testing.T) {
	t.Parallel()
	const site = `{"_content_type": "dcim.site", "id": 5, "display": "A"}`
	for name, tt := range map[string]struct {
		field              field
		configured, netbox string
		want               bool
	}{
		"number":             {field{Kind: kindDecimal}, `1.50`, `1.5`, true},
		"number as string":   {field{Kind: kindInteger}, `"7200"`, `7200`, true},
		"number in a text":   {field{Kind: kindText}, `1.50`, `"1.5"`, true},
		"large number":       {field{Kind: kindInteger}, `1e3`, `1000`, true},
		"other number":       {field{Kind: kindInteger}, `1`, `2`, false},
		"trimmed text":       {field{Kind: "longtext"}, `"a\nb\n"`, `"a\nb"`, true},
		"empty text":         {field{Kind: "text"}, `""`, `null`, true},
		"false is not unset": {field{Kind: "boolean"}, `false`, `null`, false},
		"time zone":          {field{Kind: kindDatetime}, `"2026-01-02T03:04:05+08:00"`, `"2026-01-01T19:04:05Z"`, true},
		"MAC address":        {field{Kind: kindMAC}, `"001a.2b3c.4d5e"`, `"00:1A:2B:3C:4D:5E"`, true},
		"selection":          {field{Kind: kindSelect}, `"a"`, `{"value": "a", "label": "A"}`, true},
		"selections":         {field{Kind: kindMultiselect}, `["b", "a"]`, `[{"value": "a", "label": "A"}, {"value": "b", "label": "B"}]`, true},
		"no selections":      {field{Kind: kindMultiselect}, `[]`, `null`, true},
		"fewer selections":   {field{Kind: kindMultiselect}, `["b", "a"]`, `[{"value": "a", "label": "A"}]`, false},
		"object":             {field{Kind: kindObject}, `"5"`, `{"id": 5, "name": "A"}`, true},
		"objects":            {field{Kind: kindMultiobject}, `[5, "6"]`, `[{"id": 6}, {"id": 5}]`, true},
		"typed object":       {field{Kind: kindObject, Polymorphic: true}, `{"object_type": "dcim.site", "object_id": "5"}`, site, true},
		"other type":         {field{Kind: kindObject, Polymorphic: true}, `{"object_type": "dcim.rack", "object_id": 5}`, site, false},
		"typed objects":      {field{Kind: kindMultiobject, Polymorphic: true}, `[{"object_type": "dcim.site", "object_id": 5}]`, "[" + site + "]", true},
		"list order":         {field{Kind: kindArray, Element: kindInteger}, `[1, 2]`, `[2, 1]`, false},
		"tuples":             {field{Kind: kindArray, Element: kindDecimal}, `[[1.0, 2]]`, `[[1, 2.0]]`, true},
		"JSON":               {field{Kind: kindJSON}, `{"value": "a", "label": "b", "n": [1.0]}`, `{"label": "b", "n": [1], "value": "a"}`, true},
		"JSON keeps types":   {field{Kind: kindJSON}, `{"n": "1"}`, `{"n": 1}`, false},
		"empty JSON":         {field{Kind: kindJSON}, `[]`, `null`, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := newReferenceTypes(context.Background(), nil).equal(tt.field, decode(t, tt.configured), decode(t, tt.netbox))
			if err != nil || got != tt.want {
				t.Errorf("equal = %v (%v), want %v", got, err, tt.want)
			}
		})
	}
}

func TestJSONConversion(t *testing.T) {
	t.Parallel()
	const text = `{"a":[1,2.5,null,{"b":true}],"big":9007199254740993,"c":"x"}`
	value, err := fromJSON(decode(t, text))
	if err != nil {
		t.Fatal(err)
	}
	back, err := toJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(back); string(got) != text {
		t.Errorf("got %s, want %s", got, text)
	}
}

func TestFullyKnown(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]attr.Value{
		"in an object": object(map[string]attr.Value{"a": types.StringUnknown()}),
		"in a list":    object(map[string]attr.Value{"a": types.TupleValueMust([]attr.Type{types.StringType}, []attr.Value{types.StringUnknown()})}),
		"in a map":     types.DynamicValue(types.MapValueMust(types.StringType, map[string]attr.Value{"a": types.StringUnknown()})),
	} {
		if fullyKnown(value) {
			t.Errorf("a value %s is unknown, but fullyKnown is true", name)
		}
	}
	if !fullyKnown(object(map[string]attr.Value{"a": types.DynamicNull()})) {
		t.Error("null is known")
	}
}
