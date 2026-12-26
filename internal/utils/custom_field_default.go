package utils

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// A custom field's default is a string attribute, whatever the field's type.
// These functions convert it to and from the JSON value NetBox stores.

// CustomFieldDefaultForAPI returns the value to send for a default. Text is sent
// as it is, even if it looks like a number or has quotes. A default that isn't
// valid for its type is sent as text too, so that NetBox rejects it with its own
// error; an empty string, which NetBox accepts for every type, is one of these.
func CustomFieldDefaultForAPI(cfType, value string) interface{} {
	if value == "" {
		return value
	}
	switch cfType {
	case "integer":
		if i, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64); err == nil {
			return i
		}
	case cfTypeDecimal:
		return decimalForAPI(value)
	case "boolean":
		switch value {
		case "true":
			return true
		case "false":
			return false
		}
	case cfTypeJSON:
		if json.Valid([]byte(value)) {
			return json.RawMessage(value) // keeps every digit of large numbers
		}
	case cfTypeMultiselect:
		return parseChoices(value)
	case cfTypeObject:
		return objectIDForAPI(value)
	case cfTypeMultiobject:
		return objectIDsForAPI(value)
	}
	return value
}

// CustomFieldDefaultFromAPI maps a default from NetBox to the attribute. If
// current means the same, it is returned, so its spelling stays in the state.
func CustomFieldDefaultFromAPI(cfType string, value interface{}, current types.String) types.String {
	configured := current.ValueString()
	switch v := value.(type) {
	case nil:
		if cfType == cfTypeJSON && strings.TrimSpace(configured) == "null" {
			return current
		}
		return types.StringNull()
	case string:
		// Older provider versions stored every default as a string.
		switch {
		case v == "":
		case cfType == cfTypeDecimal:
			v = decimalFromAPI(v, configured)
		case cfType == cfTypeMultiselect && IsSet(current) && reflect.DeepEqual(parseChoices(configured), []string{v}):
			return current
		case cfType == cfTypeJSON:
			return types.StringValue(jsonFromAPI(v, configured))
		}
		return types.StringValue(v)
	}

	switch cfType {
	case cfTypeJSON:
		return types.StringValue(jsonFromAPI(value, configured))
	case cfTypeMultiselect:
		if choices, ok := stringList(value); ok && IsSet(current) && configured != "" && reflect.DeepEqual(parseChoices(configured), choices) {
			return current
		}
	case cfTypeObject:
		return types.StringValue(objectIDFromAPI(value, configured))
	case cfTypeMultiobject:
		return types.StringValue(objectIDsFromAPI(value, configured))
	}

	switch v := value.(type) {
	case float64:
		return types.StringValue(decimalFromAPI(v, configured))
	case bool:
		return types.StringValue(strconv.FormatBool(v))
	}
	return types.StringValue(jsonFromAPI(value, ""))
}

// SameCustomFieldDefault reports whether two spellings of a default mean the
// same for a field of this type.
func SameCustomFieldDefault(cfType string, a, b types.String) bool {
	if !IsSet(a) || !IsSet(b) {
		return a.Equal(b)
	}
	encoded, err := json.Marshal(CustomFieldDefaultForAPI(cfType, a.ValueString()))
	if err != nil {
		return false
	}
	var value interface{}
	if err := json.Unmarshal(encoded, &value); err != nil {
		return false
	}
	return CustomFieldDefaultFromAPI(cfType, value, b).Equal(b)
}

// jsonFromAPI returns a json field's default as JSON text. Text that isn't JSON
// is written without quotes, as it can be configured.
func jsonFromAPI(value interface{}, configured string) string {
	var parsed interface{}
	if err := json.Unmarshal([]byte(configured), &parsed); err == nil {
		if reflect.DeepEqual(parsed, value) {
			return configured
		}
	}
	if s, ok := value.(string); ok && !json.Valid([]byte(s)) {
		return s
	}
	text, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(text)
}

// parseChoices reads a list of choices: a JSON list, or separated by commas as
// in custom_fields.
func parseChoices(value string) []string {
	var choices []string
	if err := json.Unmarshal([]byte(value), &choices); err == nil && choices != nil {
		return choices
	}
	choices = strings.Split(value, ",")
	for i, choice := range choices {
		choices[i] = strings.TrimSpace(choice)
	}
	return choices
}

func stringList(value interface{}) ([]string, bool) {
	list, ok := value.([]interface{})
	if !ok {
		return nil, false
	}
	texts := make([]string, len(list))
	for i, item := range list {
		if texts[i], ok = item.(string); !ok {
			return nil, false
		}
	}
	return texts, true
}
