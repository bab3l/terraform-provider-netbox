package resources_unit_tests

import (
	"context"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Every custom field type NetBox has is accepted, both to define a field and to
// set its value.
func TestCustomFieldTypesMatchNetBox(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	definition := &fwresource.SchemaResponse{}
	resources.NewCustomFieldResource().Schema(ctx, fwresource.SchemaRequest{}, definition)
	for name, attribute := range map[string]schema.Attribute{
		"netbox_custom_field.type": definition.Schema.Attributes["type"],
		"custom_fields.type":       nbschema.CustomFieldsAttribute().NestedObject.Attributes["type"],
	} {
		for _, cfType := range netbox.AllowedCustomFieldTypeValueEnumValues {
			for _, v := range attribute.(schema.StringAttribute).Validators {
				resp := &validator.StringResponse{}
				v.ValidateString(ctx, validator.StringRequest{ConfigValue: types.StringValue(string(cfType))}, resp)
				if resp.Diagnostics.HasError() {
					t.Errorf("%s rejects %q: %v", name, cfType, resp.Diagnostics)
				}
			}
		}
	}
}
