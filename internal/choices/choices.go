// Package choices turns go-netbox's lists of allowed values into validators and
// documentation, so that neither repeats the values by hand.
//
// go-netbox generates one list per choice field from the API schema of the
// newest NetBox release the provider supports, for example
// netbox.AllowedCableStatusValueEnumValues. A value that is newer than the
// connected server passes the validator, and NetBox rejects it.
//
// Administrators can add values to many of NetBox's choice sets with its
// FIELD_CHOICES setting (the ChoiceSet classes with a key in its source), and no
// generated list knows those. The attributes for them must not use OneOf, but can
// document their values with ExtensibleList. NetBox rejects wrong ones.
package choices

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Value is the underlying type of a go-netbox choice field.
type Value interface {
	~string | ~int32
}

// OneOf returns a validator that accepts the allowed values, and the extra ones.
//
// The lists of fields that can be cleared contain an empty string. It is only
// accepted if extra contains it, because not every attribute supports "".
// Other extra values are ones that List should not document, such as values
// that only some servers accept.
func OneOf[T Value](allowed []T, extra ...string) validator.String {
	return stringvalidator.OneOf(append(texts(allowed), extra...)...)
}

// Int64OneOf is OneOf for a number attribute.
func Int64OneOf[T ~int32](allowed []T) validator.Int64 {
	values := make([]int64, 0, len(allowed))
	for _, v := range allowed {
		values = append(values, int64(v))
	}
	return int64validator.OneOf(values...)
}

// List returns the allowed values as Markdown, for a description:
// "`a`, `b`, `c`".
func List[T Value](allowed []T) string {
	return "`" + strings.Join(texts(allowed), "`, `") + "`"
}

// ExtensibleList is List for a field whose values administrators can extend.
func ExtensibleList[T Value](allowed []T) string {
	return List(allowed) + ", and any value that an administrator added with NetBox's `FIELD_CHOICES` setting"
}

// Ranges is List for a long list of numbers. It shortens three or more
// consecutive numbers: "`1`, `2`, `5`, `14` to `34`".
func Ranges[T ~int32](allowed []T) string {
	var items []string
	for i := 0; i < len(allowed); {
		end := i
		for end+1 < len(allowed) && allowed[end+1] == allowed[end]+1 {
			end++
		}
		if end-i < 2 {
			end = i
			items = append(items, fmt.Sprintf("`%d`", allowed[i]))
		} else {
			items = append(items, fmt.Sprintf("`%d` to `%d`", allowed[i], allowed[end]))
		}
		i = end + 1
	}
	return strings.Join(items, ", ")
}

// texts returns the values as strings, without the empty one.
func texts[T Value](allowed []T) []string {
	values := make([]string, 0, len(allowed))
	for _, v := range allowed {
		values = append(values, fmt.Sprint(v))
	}
	return slices.DeleteFunc(values, func(v string) bool { return v == "" })
}
