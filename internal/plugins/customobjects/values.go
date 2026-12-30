package customobjects

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

// A value has three forms:
//
//   - the configured one, such as "5" or 5 for an object;
//   - the one that NetBox returns, such as {"id": 5, "name": ...};
//   - the normal one, which is the same for equal values of the other two.
//
// The values of a configuration are kept in the state as they are, unless NetBox
// has something else.

// The attributes of a reference in a field that accepts several types.
const (
	referenceType = "object_type"
	referenceID   = "object_id"
)

// elements returns the fields in the dynamic attribute. ok is false if it has
// something else, or isn't known.
func elements(value types.Dynamic) (fields map[string]attr.Value, ok bool) {
	if value.IsNull() || value.IsUnknown() {
		return nil, false
	}
	switch v := value.UnderlyingValue().(type) {
	case basetypes.ObjectValue:
		return v.Attributes(), !v.IsNull() && !v.IsUnknown()
	case basetypes.MapValue:
		return v.Elements(), !v.IsNull() && !v.IsUnknown()
	}
	return nil, false
}

// object is the reverse of elements.
func object(fields map[string]attr.Value) types.Dynamic {
	attributeTypes := make(map[string]attr.Type, len(fields))
	for name, value := range fields {
		attributeTypes[name] = value.Type(context.Background())
	}
	return types.DynamicValue(types.ObjectValueMust(attributeTypes, fields))
}

// fullyKnown reports whether a value contains nothing unknown.
func fullyKnown(value attr.Value) bool {
	if value.IsUnknown() {
		return false
	}
	switch v := value.(type) {
	case basetypes.DynamicValue:
		return v.IsNull() || fullyKnown(v.UnderlyingValue())
	case basetypes.ObjectValue:
		for _, element := range v.Attributes() {
			if !fullyKnown(element) {
				return false
			}
		}
	case basetypes.MapValue:
		for _, element := range v.Elements() {
			if !fullyKnown(element) {
				return false
			}
		}
	case interface{ Elements() []attr.Value }:
		return !slices.ContainsFunc(v.Elements(), func(element attr.Value) bool { return !fullyKnown(element) })
	}
	return true
}

// toJSON converts a Terraform value to what encoding/json decodes to.
func toJSON(value attr.Value) (any, error) {
	if value.IsNull() {
		return nil, nil
	}
	object := func(elements map[string]attr.Value) (any, error) {
		result := make(map[string]any, len(elements))
		for name, element := range elements {
			converted, err := toJSON(element)
			if err != nil {
				return nil, err
			}
			result[name] = converted
		}
		return result, nil
	}
	switch v := value.(type) {
	case basetypes.DynamicValue:
		return toJSON(v.UnderlyingValue())
	case basetypes.StringValue:
		return v.ValueString(), nil
	case basetypes.BoolValue:
		return v.ValueBool(), nil
	case basetypes.NumberValue:
		return json.Number(v.ValueBigFloat().Text('f', -1)), nil
	case basetypes.ObjectValue:
		return object(v.Attributes())
	case basetypes.MapValue:
		return object(v.Elements())
	case interface{ Elements() []attr.Value }:
		result := make([]any, 0, len(v.Elements()))
		for _, element := range v.Elements() {
			converted, err := toJSON(element)
			if err != nil {
				return nil, err
			}
			result = append(result, converted)
		}
		return result, nil
	}
	return nil, fmt.Errorf("unsupported type %T", value)
}

// fromJSON is the reverse of toJSON. It uses the types of literals in a
// configuration.
func fromJSON(value any) (attr.Value, error) {
	switch v := value.(type) {
	case nil:
		return types.DynamicNull(), nil
	case string:
		return types.StringValue(v), nil
	case bool:
		return types.BoolValue(v), nil
	case json.Number:
		number, _, err := big.ParseFloat(v.String(), 10, 512, big.ToNearestEven)
		if err != nil {
			return nil, err
		}
		return types.NumberValue(number), nil
	case []any:
		elements, elementTypes := make([]attr.Value, len(v)), make([]attr.Type, len(v))
		for i := range v {
			element, err := fromJSON(v[i])
			if err != nil {
				return nil, err
			}
			elements[i], elementTypes[i] = element, element.Type(context.Background())
		}
		return types.TupleValueMust(elementTypes, elements), nil
	case map[string]any:
		elements := make(map[string]attr.Value, len(v))
		for name := range v {
			element, err := fromJSON(v[name])
			if err != nil {
				return nil, err
			}
			elements[name] = element
		}
		return object(elements).UnderlyingValue(), nil
	}
	return nil, fmt.Errorf("unsupported JSON value %T", value)
}

// reference reads a reference to an object of one of several types, configured or
// from NetBox. The type is that of NetBox.
func (r *referenceTypes) reference(value any) (objectType, id string, err error) {
	fields, _ := value.(map[string]any)
	if name, ok := fields["_content_type"].(string); ok {
		return name, scalar(fields["id"]), nil
	}
	name, _ := fields[referenceType].(string)
	id = scalar(fields[referenceID])
	if name == "" || id == "" || len(fields) != 2 {
		return "", "", fmt.Errorf("a reference must be { %s = \"dcim.device\", %s = 1 }, because the field accepts several types of objects", referenceType, referenceID)
	}
	name, err = r.toTable(name)
	return name, id, err
}

// request returns what to send to NetBox for a configured value.
func (r *referenceTypes) request(f field, value any) (any, error) {
	if value == nil {
		return empty(f), nil
	}
	if !f.Polymorphic {
		return value, nil
	}
	one := func(value any) (any, error) {
		name, id, err := r.reference(value)
		app, model, _ := strings.Cut(name, ".")
		return map[string]any{"app_label": app, "model": model, "object_id": id}, err
	}
	if f.Kind == kindObject {
		return one(value)
	}
	return each(value, one)
}

// configured returns a value from NetBox in the form for configurations.
func (r *referenceTypes) configured(f field, value any) (any, error) {
	one := func(value any) (any, error) { return value, nil }
	switch f.Kind {
	case kindSelect, kindMultiselect:
		one = func(value any) (any, error) { return choice(value), nil }
	case kindObject, kindMultiobject:
		one = func(value any) (any, error) {
			if !f.Polymorphic {
				return objectID(value), nil
			}
			name, id, err := r.reference(value)
			if err == nil {
				name, err = r.fromTable(name)
			}
			return map[string]any{referenceType: name, referenceID: id}, err
		}
	}
	switch {
	case value == nil:
		return nil, nil
	case f.Kind == kindMultiselect || f.Kind == kindMultiobject:
		return each(value, one)
	}
	return one(value)
}

// normal returns the normal form of a value, configured or from NetBox.
func (r *referenceTypes) normal(f field, value any) (any, error) {
	switch v := value.(type) {
	case nil:
		return nil, nil
	case string:
		if v == "" && f.Kind != kindJSON {
			return nil, nil
		}
	case []any:
		if len(v) == 0 && f.Kind != kindJSON {
			return nil, nil
		}
	}
	switch f.Kind {
	case kindJSON:
		return normalNumbers(value), nil
	case kindSelect:
		return scalar(choice(value)), nil
	case kindObject:
		if !f.Polymorphic {
			return scalar(objectID(value)), nil
		}
		name, id, err := r.reference(value)
		return name + "/" + id, err
	case kindMultiselect, kindMultiobject:
		// NetBox has no order for these, or one of its own.
		single := field{Kind: map[string]string{kindMultiselect: kindSelect, kindMultiobject: kindObject}[f.Kind], Polymorphic: f.Polymorphic}
		list, err := each(value, func(value any) (any, error) { return r.normal(single, value) })
		if err != nil {
			return nil, err
		}
		names := make([]string, 0, len(list))
		for _, element := range list {
			names = append(names, fmt.Sprint(element))
		}
		slices.Sort(names)
		return slices.Compact(names), nil
	case kindArray:
		element := field{Kind: f.Element}
		var one func(value any) (any, error)
		one = func(value any) (any, error) {
			if _, ok := value.([]any); ok {
				return each(value, one)
			}
			return r.normal(element, value)
		}
		return one(value)
	case kindDatetime:
		if t, err := time.Parse(time.RFC3339, scalar(value)); err == nil {
			return t.UTC().Format(time.RFC3339Nano), nil
		}
	case kindMAC:
		return strings.ToLower(strings.NewReplacer(":", "", "-", "", ".", "").Replace(scalar(value))), nil
	case kindInteger, kindDecimal, kindCoordinate:
		return normalNumber(scalar(value)), nil
	case kindColor:
		return strings.ToLower(scalar(value)), nil
	}
	// NetBox accepts "5" for 5, and removes white space around text.
	return strings.TrimSpace(scalar(value)), nil
}

// equal reports whether a configured value is what NetBox returned.
func (r *referenceTypes) equal(f field, a, b any) (bool, error) {
	x, err := r.normal(f, a)
	if err != nil {
		return false, err
	}
	y, err := r.normal(f, b)
	return err == nil && reflect.DeepEqual(x, y), err
}

// empty returns what clears a field.
func empty(f field) any {
	switch f.Kind {
	case kindMultiobject:
		return []any{}
	case kindTitle:
		return ""
	}
	return nil
}

func each(value any, convert func(any) (any, error)) ([]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, fmt.Errorf("the value must be a list")
	}
	result := make([]any, 0, len(list))
	for _, element := range list {
		converted, err := convert(element)
		if err != nil {
			return nil, err
		}
		result = append(result, converted)
	}
	return result, nil
}

// choice returns the value of a choice that NetBox returned with its label.
func choice(value any) any {
	if fields, ok := value.(map[string]any); ok {
		return fields["value"]
	}
	return value
}

// objectID returns the ID of an object that NetBox returned with its name, as a
// string, as every ID in this provider.
func objectID(value any) any {
	if fields, ok := value.(map[string]any); ok {
		return scalar(fields["id"])
	}
	return value
}

// scalar returns the same text for a number or a boolean and for a string that
// contains it.
func scalar(value any) string {
	if value == nil {
		return ""
	}
	text := fmt.Sprint(value)
	if _, isNumber := value.(json.Number); isNumber {
		return normalNumber(text)
	}
	return text
}

func normalNumber(text string) string {
	if number, ok := new(big.Rat).SetString(text); ok {
		if digits, exact := number.FloatPrec(); exact {
			return number.FloatString(digits)
		}
	}
	return text
}

func normalNumbers(value any) any {
	switch v := value.(type) {
	case json.Number:
		return json.Number(normalNumber(v.String()))
	case []any:
		result := make([]any, len(v))
		for i := range v {
			result[i] = normalNumbers(v[i])
		}
		return result
	case map[string]any:
		result := make(map[string]any, len(v))
		for name := range v {
			result[name] = normalNumbers(v[name])
		}
		return result
	}
	return value
}
