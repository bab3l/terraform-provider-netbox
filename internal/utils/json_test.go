package utils

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestJSONFromAPI(t *testing.T) {
	t.Parallel()

	value := map[string]any{"a": 1.0, "b": []any{"x<y", true}}
	const encoded = `{"a":1,"b":["x\u003cy",true]}`
	tests := map[string]struct {
		value         any
		current, want types.String
	}{
		"key order and whitespace": {value, types.StringValue(`{ "b": ["x<y", true], "a": 1.0 }`), types.StringValue(`{ "b": ["x<y", true], "a": 1.0 }`)},
		"changed in NetBox":        {value, types.StringValue(`{"a":2}`), types.StringValue(encoded)},
		"list order matters":       {value, types.StringValue(`{"a":1,"b":[true,"x<y"]}`), types.StringValue(encoded)},
		"import":                   {value, types.StringNull(), types.StringValue(encoded)},
		"unknown":                  {value, types.StringUnknown(), types.StringValue(encoded)},
		"state is not JSON":        {value, types.StringValue("{"), types.StringValue(encoded)},
		"empty object":             {map[string]any{}, types.StringNull(), types.StringValue("{}")},
		"removed in NetBox":        {nil, types.StringValue(`{"a":1}`), types.StringNull()},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := JSONFromAPI(tt.value, tt.current)
			if err != nil {
				t.Fatal(err)
			}
			if !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestConditionsFromAPI(t *testing.T) {
	t.Parallel()
	for _, none := range []any{nil, "", false} {
		if got := ConditionsFromAPI(none); got != nil {
			t.Errorf("ConditionsFromAPI(%#v) = %#v, want nil", none, got)
		}
	}
	if got := ConditionsFromAPI(map[string]any{}); got == nil {
		t.Error("an empty object became nil")
	}
}
