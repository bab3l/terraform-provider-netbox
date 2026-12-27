package resources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	moduleTypeProfile = profileReference{
		managedAttribute{name: "profile", newlyRead: true}, netboxversion.ModuleTypeProfiles, netboxlookup.LookupModuleTypeProfile,
	}
	moduleTypeAttributes = managedAttribute{name: "attributes", newlyRead: true}
)

func moduleTypeAttributesAttribute() schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "The attributes that the profile defines, as a JSON object of names and values: `jsonencode({ cores = 8 })`. " +
			"NetBox checks them against the JSON schema of the profile. Requires `profile`. " +
			"Removing the attribute clears the values if Terraform set them, and keeps values that were set outside Terraform or were imported. " +
			"Requires NetBox " + moduleTypeProfile.capability.Since().String() + " or later.",
		Optional: true,
		Computed: true,
		Validators: []validator.String{
			jsonObject{},
			stringvalidator.AlsoRequires(path.MatchRoot("profile")),
		},
		PlanModifiers: []planmodifier.String{
			moduleTypeAttributes.planModifier(),
			planmodifiers.IgnoreJSONFormatting(),
		},
	}
}

// planModuleTypeProfile is for ModifyPlan.
func planModuleTypeProfile(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	moduleTypeProfile.requireRelease(ctx, client, req, resp)
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() || resp.Diagnostics.HasError() {
		return
	}
	var planned, current types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("profile"), &planned)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("profile"), &current)...)
	if planned.IsNull() && !current.IsNull() {
		// NetBox clears the attributes together with the profile.
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("attributes"), types.StringNull())...)
	}
}

// writeModuleTypeProfile sets the profile and attributes in a request. The state
// is empty for Create.
func writeModuleTypeProfile(ctx context.Context, client *netbox.APIClient, request *netbox.WritableModuleTypeRequest, plan, state *ModuleTypeResourceModel, diags *diag.Diagnostics) {
	moduleTypeProfile.write(ctx, client, &request.Profile, plan.Profile, state.Profile, diags)
	if diags.HasError() {
		return
	}
	switch {
	case utils.IsSet(plan.Attributes):
		request.Attributes = decodeJSONObject("attributes", plan.Attributes, diags)
	case request.Profile.Get() != nil && (!state.Attributes.IsNull() || !plan.Profile.Equal(state.Profile)):
		// Without attributes, NetBox checks null against the schema. A schema
		// for an object rejects that, but may accept an object without values.
		profile, httpResp, err := client.DcimAPI.DcimModuleTypeProfilesRetrieve(ctx, *request.Profile.Get()).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading module type profile", utils.FormatAPIError("read module type profile", err, httpResp))
			return
		}
		if definition, ok := profile.Schema.(map[string]interface{}); ok && definition["type"] == "object" {
			request.Attributes = map[string]interface{}{}
			return
		}
		request.AdditionalProperties = map[string]interface{}{"attributes": nil}
	case !state.Attributes.IsNull():
		request.AdditionalProperties = map[string]interface{}{"attributes": nil}
	}
}

// resetModuleTypeAttributes prepares an update that removes some of the
// attributes. NetBox adds the attributes in a request to those it has, so they
// have to be cleared first. The schema of the current profile may not allow
// that, so the profile goes too; the update sets it again. If the update then
// fails, undo restores both.
func resetModuleTypeAttributes(ctx context.Context, client *netbox.APIClient, id int64, plan, state *ModuleTypeResourceModel, diags *diag.Diagnostics) (undo func()) {
	undo = func() {}
	if !utils.IsSet(plan.Attributes) || !utils.IsSet(state.Attributes) {
		return undo
	}
	wanted, current := decodeJSONObject("attributes", plan.Attributes, diags), decodeJSONObject("attributes", state.Attributes, diags)
	removed := false
	for name := range current {
		if _, ok := wanted[name]; !ok {
			removed = true
		}
	}
	// NetBox takes an empty object as is.
	if !removed || len(wanted) == 0 || diags.HasError() {
		return undo
	}

	before := map[string]interface{}{"profile": nil, "attributes": current}
	if utils.IsSet(state.Profile) {
		profileID, lookupDiags := netboxlookup.LookupModuleTypeProfile(ctx, client, state.Profile.ValueString())
		diags.Append(lookupDiags...)
		if diags.HasError() {
			return undo
		}
		before["profile"] = *profileID
	}
	patch := func(fields map[string]interface{}) error {
		_, httpResp, err := client.DcimAPI.DcimModuleTypesPartialUpdate(ctx, id).
			PatchedWritableModuleTypeRequest(netbox.PatchedWritableModuleTypeRequest{AdditionalProperties: fields}).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			return fmt.Errorf("%s", utils.FormatAPIError(fmt.Sprintf("update module type ID %d", id), err, httpResp))
		}
		return nil
	}
	if err := patch(map[string]interface{}{"profile": nil, "attributes": nil}); err != nil {
		diags.AddError("Error removing module type attributes", err.Error())
		return undo
	}
	return func() {
		if err := patch(before); err != nil {
			diags.AddError("Error restoring module type attributes",
				"The update failed after the profile and attributes were cleared, and they could not be restored. The next apply sets them again.\n\n"+err.Error())
		}
	}
}

// readModuleTypeProfile maps the profile and attributes to the model.
func readModuleTypeProfile(moduleType *netbox.ModuleType, data *ModuleTypeResourceModel, diags *diag.Diagnostics) {
	if profile := moduleType.Profile.Get(); profile != nil {
		data.Profile = utils.UpdateReferenceAttribute(data.Profile, profile.GetName(), "", profile.GetId())
	} else {
		data.Profile = types.StringNull()
	}

	value := moduleType.Attributes
	if object, ok := value.(map[string]interface{}); ok && len(object) == 0 && !utils.IsSet(data.Attributes) {
		value = nil // The same as no attributes; see writeModuleTypeProfile.
	}
	attributes, err := utils.JSONFromAPI(value, data.Attributes)
	if err != nil {
		diags.AddAttributeError(path.Root("attributes"), "Invalid JSON from NetBox", err.Error())
	}
	data.Attributes = attributes
}
