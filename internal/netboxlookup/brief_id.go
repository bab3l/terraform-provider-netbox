package netboxlookup

import "reflect"

// PinBriefToID adds the object's primary key to a go-netbox Brief*Request.
//
// NetBox resolves a nested object written as a JSON object with
// queryset.get(**attributes). The generated Brief*Request types only carry
// identifying attributes such as name or slug, and names are often not unique
// (racks per site, VLANs per site or group, devices per site and tenant, IP
// addresses per VRF), so without the primary key NetBox either rejects the
// write ("Multiple objects match the provided attributes") or resolves it to
// another object. Every Brief*Request has an AdditionalProperties map whose
// entries are serialized alongside its fields, which is where the "id" goes.
//
// brief must be a pointer to a Brief*Request; obj is the full object it was
// built from (anything with GetId() int32). Other values are left unchanged.
func PinBriefToID(brief any, obj any) {
	withID, ok := obj.(interface{ GetId() int32 })
	if !ok {
		return
	}
	SetBriefID(brief, withID.GetId())
}

// SetBriefID is PinBriefToID for callers that already have the primary key.
func SetBriefID(brief any, id int32) {
	if id == 0 {
		return
	}
	v := reflect.ValueOf(brief)
	if v.Kind() != reflect.Pointer || v.IsNil() {
		return
	}
	field := v.Elem().FieldByName("AdditionalProperties")
	if !field.IsValid() || !field.CanSet() || field.Type() != reflect.TypeOf(map[string]interface{}{}) {
		return
	}
	props, _ := field.Interface().(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	props["id"] = id
	field.Set(reflect.ValueOf(props))
}
