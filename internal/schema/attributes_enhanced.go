package schema

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// ReferenceAttributeWithDiffSuppress returns an optional reference attribute.
//
// The attribute accepts an ID, name or slug. There are no plan-time lookups:
// the configured format is kept by the resources' state mapping
// (utils.UpdateReferenceAttribute), which keeps the configured value while it
// still names the object NetBox reports and reports a change otherwise.
func ReferenceAttributeWithDiffSuppress(targetResource string, description string) schema.StringAttribute {
	if description == "" {
		description = "ID or slug of the " + targetResource + "."
	}

	return schema.StringAttribute{
		MarkdownDescription: description,
		Optional:            true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	}
}

// RequiredReferenceAttributeWithDiffSuppress returns a required reference attribute with diff suppression.
func RequiredReferenceAttributeWithDiffSuppress(targetResource string, description string) schema.StringAttribute {
	if description == "" {
		description = "ID or slug of the " + targetResource + ". Required."
	}

	return schema.StringAttribute{
		MarkdownDescription: description,
		Required:            true,
		PlanModifiers: []planmodifier.String{
			stringplanmodifier.UseStateForUnknown(),
		},
	}
}
