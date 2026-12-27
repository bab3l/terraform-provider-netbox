package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// What module type profiles and config context profiles, and the objects that
// use them, have in common.

// profileSchemaAttribute returns the JSON schema attribute of a profile.
func profileSchemaAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description + ", serialized as JSON. NetBox 4.5 and older require it to define `properties`. " +
			"NetBox doesn't check objects that already use the profile when the schema changes. Without a schema, NetBox checks nothing.",
		Optional:      true,
		Validators:    []validator.String{jsonObject{}},
		PlanModifiers: []planmodifier.String{planmodifiers.IgnoreJSONFormatting()},
	}
}

// profileSchemaForAPI decodes the schema of a profile, or returns nil for none.
func profileSchemaForAPI(value types.String, diags *diag.Diagnostics) interface{} {
	if !utils.IsSet(value) {
		return nil
	}
	return decodeJSONObject("schema", value, diags)
}

func profileSchemaFromAPI(value interface{}, current types.String, diags *diag.Diagnostics) types.String {
	result, err := utils.JSONFromAPI(value, current)
	if err != nil {
		diags.AddAttributeError(path.Root("schema"), "Invalid JSON from NetBox", err.Error())
	}
	return result
}

// profileUpdate returns the fields for updating a profile with PATCH. The
// generated request types leave out the null that removes a schema.
func profileUpdate(request any, plannedSchema types.String, diags *diag.Diagnostics) map[string]interface{} {
	fields := partialUpdate(request, diags)
	if fields != nil && plannedSchema.IsNull() {
		fields["schema"] = nil
	}
	return fields
}

// decodeJSONObject decodes an attribute that jsonObject has validated. Numbers
// keep their precision.
func decodeJSONObject(attribute string, value types.String, diags *diag.Diagnostics) map[string]interface{} {
	decoder := json.NewDecoder(strings.NewReader(value.ValueString()))
	decoder.UseNumber()
	var object map[string]interface{}
	if err := decoder.Decode(&object); err != nil {
		diags.AddAttributeError(path.Root(attribute), "Invalid JSON object", fmt.Sprintf("%s must be a JSON object: %s", attribute, err))
	}
	return object
}

// profileReference is the profile attribute of an object. Older NetBox releases
// have no profiles, and existing configurations don't have the attribute, so it
// is only sent when it is configured or removed, and a profile that was assigned
// outside Terraform is kept.
type profileReference struct {
	managedAttribute
	capability netboxversion.Capability
	lookup     func(ctx context.Context, client *netbox.APIClient, value string) (*int64, diag.Diagnostics)
}

func (p profileReference) attribute(description string) schema.StringAttribute {
	attribute := nbschema.ReferenceAttributeWithDiffSuppress(p.name, description+
		" Removing the attribute removes the profile if Terraform assigned it, and keeps one that was assigned outside Terraform or was imported."+
		" Requires NetBox "+p.capability.Since().String()+" or later.")
	attribute.Computed = true
	attribute.PlanModifiers = append(attribute.PlanModifiers, p.planModifier())
	return attribute
}

// requireRelease is for ModifyPlan. It refuses a configured profile if the
// NetBox release has none.
func (p profileReference) requireRelease(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	var configured types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(p.name), &configured)...)
	if !resp.Diagnostics.HasError() && !configured.IsNull() {
		netboxversion.Require(client, p.capability, path.Root(p.name), &resp.Diagnostics)
	}
}

// write sets the profile in a request. The state is null for Create.
func (p profileReference) write(ctx context.Context, client *netbox.APIClient, field *netbox.NullableInt64, plan, state types.String, diags *diag.Diagnostics) {
	switch {
	case utils.IsSet(plan):
		id, lookupDiags := p.lookup(ctx, client, plan.ValueString())
		diags.Append(lookupDiags...)
		field.Set(id)
	case plan.IsNull() && !state.IsNull():
		field.Set(nil)
	}
}
