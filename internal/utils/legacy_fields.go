package utils

// Fields go-netbox does not declare.
//
// go-netbox is generated from the newest NetBox API it supports, so its models
// lack the fields NetBox removed on the way there (for example a prefix's site,
// replaced by a scope in NetBox 4.2). Older NetBox releases still return and
// accept them. Every model keeps undeclared response fields in its
// AdditionalProperties map, and serializes that map alongside its declared
// fields, so these helpers read and write such fields there.

// LegacyObject is a related object read from an undeclared response field.
type LegacyObject struct {
	attributes map[string]interface{}
}

// NewLegacyObject wraps an object go-netbox declares without a type, such as the
// target of a generic relation. Anything but an object, including null, gives an
// object without attributes.
func NewLegacyObject(value interface{}) *LegacyObject {
	attributes, _ := value.(map[string]interface{})
	return &LegacyObject{attributes: attributes}
}

// GetId returns the object's primary key, or 0 if the response has none.
func (o *LegacyObject) GetId() int64 {
	id, _ := GetLegacyInt64(o.attributes, "id")
	return id
}

// GetName returns the object's name, or "" if it has none.
func (o *LegacyObject) GetName() string { return o.GetString("name") }

// GetSlug returns the object's slug, or "" if it has none.
func (o *LegacyObject) GetSlug() string { return o.GetString("slug") }

// GetString returns any other string attribute of the object, or "".
func (o *LegacyObject) GetString(attribute string) string {
	s, _ := GetLegacyString(o.attributes, attribute)
	return s
}

// GetLegacyObject reads a related object from a response's AdditionalProperties.
// It returns nil if the field is absent or null.
func GetLegacyObject(properties map[string]interface{}, field string) *LegacyObject {
	attributes, ok := properties[field].(map[string]interface{})
	if !ok || attributes == nil {
		return nil
	}
	return &LegacyObject{attributes: attributes}
}

// GetLegacyString reads a string from a response's AdditionalProperties. The
// second result is false if the field is absent or null.
func GetLegacyString(properties map[string]interface{}, field string) (string, bool) {
	s, ok := properties[field].(string)
	return s, ok
}

// GetLegacyBool is GetLegacyString for a boolean.
func GetLegacyBool(properties map[string]interface{}, field string) (bool, bool) {
	b, ok := properties[field].(bool)
	return b, ok
}

// GetLegacyInt64 is GetLegacyString for an integer.
func GetLegacyInt64(properties map[string]interface{}, field string) (int64, bool) {
	// encoding/json decodes every number in an untyped map as a float64.
	n, ok := properties[field].(float64)
	return int64(n), ok
}

// SetLegacyField writes a field to a request's AdditionalProperties. A nil value
// is sent as null, which clears the field; a field that is never set is omitted.
//
// Example:
//
//	utils.SetLegacyField(&prefixRequest.AdditionalProperties, "site", *siteID)
func SetLegacyField(properties *map[string]interface{}, field string, value interface{}) {
	if *properties == nil {
		*properties = map[string]interface{}{}
	}
	(*properties)[field] = value
}
