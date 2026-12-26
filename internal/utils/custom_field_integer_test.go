package utils

import (
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// JSON numbers arrive as float64, which %v formats as 1e+06 from a million on.
func TestMapToCustomFieldModels_largeInteger(t *testing.T) {
	for _, value := range []string{"0", "-5", "999999", "1000000", "-1000000", "4294967295", "9007199254740991"} {
		t.Run(value, func(t *testing.T) {
			var fromAPI map[string]interface{}
			if err := json.Unmarshal([]byte(`{"count": `+value+`}`), &fromAPI); err != nil {
				t.Fatal(err)
			}
			state := []CustomFieldModel{{
				Name:  types.StringValue("count"),
				Type:  types.StringValue("integer"),
				Value: types.StringValue(value),
			}}
			got := MapToCustomFieldModels(fromAPI, state)
			if len(got) != 1 || got[0].Value.ValueString() != value {
				t.Errorf("got %v, want value %q", got, value)
			}
		})
	}
}
