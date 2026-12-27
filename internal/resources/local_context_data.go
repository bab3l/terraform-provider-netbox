package resources

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var localContextDataManaged = managedAttribute{
	name: "local_context_data",
	warning: "NetBox has local context data for this object. After an import or an upgrade from provider version 0.2.0 or older, " +
		"the provider can't tell whether it was removed from the configuration or set outside Terraform, so it doesn't change it.\n\n" +
		"To clear it, apply local_context_data = jsonencode({}) once and then remove the attribute. " +
		"If it was set outside Terraform, there is nothing to do: the warning disappears the next time Terraform updates this object.",
}

// localContextDataAttribute returns the local_context_data attribute of a device
// or virtual machine.
func localContextDataAttribute(object string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Local config context data for this " + object + ", serialized as JSON. " +
			"Removing the attribute clears the data in NetBox if Terraform set it, and keeps data that was set outside Terraform. " +
			"Data that was imported, or last applied with provider version 0.2.0 or older, is also kept until Terraform has updated the " + object + " with the attribute configured. " +
			"To clear the data in any case, apply `jsonencode({})` before removing the attribute.",
		Optional:   true,
		Computed:   true,
		Validators: []validator.String{jsonObject{}},
		PlanModifiers: []planmodifier.String{
			localContextDataManaged.planModifier(),
			planmodifiers.IgnoreJSONFormatting(),
		},
	}
}

// clearLocalContextData adds the null that clears the data to the fields of an
// update. The generated request type leaves a null out.
func clearLocalContextData(fields map[string]interface{}, plan, state types.String) {
	if plan.IsNull() && !state.IsNull() {
		fields["local_context_data"] = nil
	}
}

// jsonObject accepts a serialized JSON object. NetBox has no other local context
// data, and takes null as none.
type jsonObject struct{}

func (jsonObject) Description(context.Context) string { return "must be a JSON object" }

func (v jsonObject) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (jsonObject) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &object); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object", fmt.Sprintf("%s must be a JSON object: %s", req.Path, err))
	} else if object == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object",
			fmt.Sprintf("%s must be a JSON object, and jsonencode(null) isn't one. For no data, leave the attribute out or set it to null without jsonencode.", req.Path))
	}
}
