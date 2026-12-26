package utils

import (
	"encoding/json"
	"reflect"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// JSONEqual reports whether a and b are valid JSON for the same value,
// whatever their key order, whitespace and escaping.
func JSONEqual(a, b string) bool {
	var va, vb any
	if json.Unmarshal([]byte(a), &va) != nil || json.Unmarshal([]byte(b), &vb) != nil {
		return false
	}
	return reflect.DeepEqual(va, vb)
}

// JSONFromAPI maps a decoded JSON value from NetBox to the string attribute that
// holds it. When current is the same JSON, current is returned, so that the
// formatting from the configuration stays in the state. It returns null for nil.
func JSONFromAPI(value any, current types.String) (types.String, error) {
	if value == nil {
		return types.StringNull(), nil
	}
	encoded, err := ToJSONString(value)
	if err != nil {
		return types.StringNull(), err
	}
	if IsSet(current) && JSONEqual(current.ValueString(), encoded) {
		return current, nil
	}
	return types.StringValue(encoded), nil
}

// ConditionsFromAPI returns an event rule's conditions, or nil when it has none.
// NetBox accepts "" and false as well as null for no conditions, and returns
// what it was given.
func ConditionsFromAPI(value any) any {
	if conditions, ok := value.(map[string]any); ok {
		return conditions
	}
	return nil
}
