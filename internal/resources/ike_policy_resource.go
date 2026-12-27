// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &IKEPolicyResource{}
	_ resource.ResourceWithConfigure   = &IKEPolicyResource{}
	_ resource.ResourceWithImportState = &IKEPolicyResource{}
	_ resource.ResourceWithIdentity    = &IKEPolicyResource{}
)

// NewIKEPolicyResource returns a new IKEPolicy resource.
func NewIKEPolicyResource() resource.Resource {
	return &IKEPolicyResource{}
}

// IKEPolicyResource defines the resource implementation.
type IKEPolicyResource struct {
	ownedResource
}

// IKEPolicyResourceModel describes the resource data model.
type IKEPolicyResourceModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Description  types.String `tfsdk:"description"`
	Version      types.Int64  `tfsdk:"version"`
	Mode         types.String `tfsdk:"mode"`
	Proposals    types.Set    `tfsdk:"proposals"`
	PresharedKey types.String `tfsdk:"preshared_key"`
	Comments     types.String `tfsdk:"comments"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *IKEPolicyResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ike_policy"
}

// Schema defines the schema for the resource.
func (r *IKEPolicyResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an IKE (Internet Key Exchange) Policy in Netbox. IKE policies group together IKE proposals and define the IKE version and mode for IPSec VPN connections.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the IKE policy.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the IKE policy. Required.",
				Required:            true,
			},
			"description": nbschema.DescriptionAttribute("IKE policy"),
			"version": schema.Int64Attribute{
				MarkdownDescription: "The IKE version (IKEv1 or IKEv2). Valid values: " + choices.List(netbox.AllowedIKEPolicyVersionValueEnumValues) + ". NetBox requires it for a new policy. Removing the attribute keeps the current value.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.Int64{
					choices.Int64OneOf(netbox.AllowedIKEPolicyVersionValueEnumValues),
				},
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "The IKE negotiation mode. Valid values: " + choices.List(netbox.AllowedIKEPolicyModeValueEnumValues) + ". Only applicable for IKEv1. Removing the attribute keeps the current value, because NetBox can't clear it.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedIKEPolicyModeValueEnumValues),
				},
			},
			"proposals": schema.SetAttribute{
				MarkdownDescription: "A set of IKE proposal IDs to associate with this policy.",
				Optional:            true,
				ElementType:         types.Int64Type,
			},
			"preshared_key": schema.StringAttribute{
				MarkdownDescription: "The pre-shared key for IKE authentication. Optional.",
				Optional:            true,
				Sensitive:           true,
			},
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("IKE policy"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *IKEPolicyResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *IKEPolicyResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	r.client = client
}

// Create creates the resource and sets the initial Terraform state.
func (r *IKEPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data IKEPolicyResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the IKEPolicy request
	ikeRequest := netbox.NewWritableIKEPolicyRequest(data.Name.ValueString())

	// Set optional fields (no state during Create)
	r.setOptionalFields(ctx, ikeRequest, &data, nil, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &ikeRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating IKEPolicy", map[string]interface{}{
		"name": data.Name.ValueString(),
	})

	// Create the IKEPolicy
	ike, httpResp, err := r.client.VpnAPI.VpnIkePoliciesCreate(ctx).WritableIKEPolicyRequest(*ikeRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating IKEPolicy",
			utils.FormatAPIError("create IKE policy", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create IKE policy", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapIKEPolicyToState(ctx, ike, &data, &resp.Diagnostics)
	tflog.Debug(ctx, "Created IKEPolicy", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ownerApplied(ctx, ike.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *IKEPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data IKEPolicyResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing ID",
			fmt.Sprintf("Could not parse IKE policy ID %s: %s", data.ID.ValueString(), err),
		)
		return
	}
	tflog.Debug(ctx, "Reading IKEPolicy", map[string]interface{}{
		"id": id,
	})

	// Read the IKEPolicy
	ike, httpResp, err := r.client.VpnAPI.VpnIkePoliciesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "IKEPolicy not found, removing from state", map[string]interface{}{
				"id": id,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading IKEPolicy",
			utils.FormatAPIError("read IKE policy", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read IKE policy", httpResp, http.StatusOK) {
		return
	}

	// Preserve original custom_fields value from state
	originalCustomFields := data.CustomFields

	// Map response to model
	r.mapIKEPolicyToState(ctx, ike, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// If custom_fields was null or empty before, restore that state
	// This prevents drift when config doesn't declare custom_fields
	if originalCustomFields.IsNull() || (utils.IsSet(originalCustomFields) && len(originalCustomFields.Elements()) == 0) {
		data.CustomFields = originalCustomFields
	}

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ownerRead(ctx, ike.Owner, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *IKEPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan IKEPolicyResourceModel

	// Read both state and plan for merge-aware custom fields handling
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing ID",
			fmt.Sprintf("Could not parse IKE policy ID %s: %s", plan.ID.ValueString(), err),
		)
		return
	}

	// Create the IKEPolicy request
	ikeRequest := netbox.NewWritableIKEPolicyRequest(plan.Name.ValueString())

	// Set optional fields with state for merge-aware custom fields
	r.setOptionalFields(ctx, ikeRequest, &plan, &state, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &ikeRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating IKEPolicy", map[string]interface{}{
		"id":   id,
		"name": plan.Name.ValueString(),
	})

	// Update the IKEPolicy
	ike, httpResp, err := r.client.VpnAPI.VpnIkePoliciesUpdate(ctx, id).WritableIKEPolicyRequest(*ikeRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating IKEPolicy",
			utils.FormatAPIError("update IKE policy", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update IKE policy", httpResp, http.StatusOK) {
		return
	}

	// Save the plan's custom fields before mapping (for filter-to-owned pattern)
	planCustomFields := plan.CustomFields

	// Map response to model
	r.mapIKEPolicyToState(ctx, ike, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for custom fields
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, ike.GetCustomFields(), &resp.Diagnostics)

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updated IKEPolicy", map[string]interface{}{
		"id":   plan.ID.ValueString(),
		"name": plan.Name.ValueString(),
	})

	plan.ownerApplied(ctx, ike.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *IKEPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data IKEPolicyResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Error parsing ID",
			fmt.Sprintf("Could not parse IKE policy ID %s: %s", data.ID.ValueString(), err),
		)
		return
	}
	tflog.Debug(ctx, "Deleting IKEPolicy", map[string]interface{}{
		"id":   id,
		"name": data.Name.ValueString(),
	})

	// Delete the IKEPolicy
	httpResp, err := r.client.VpnAPI.VpnIkePoliciesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting IKEPolicy",
			utils.FormatAPIError("delete IKE policy", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete IKE policy", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted IKEPolicy", map[string]interface{}{
		"id": id,
	})
}

// ImportState imports the resource state from an existing resource.
func (r *IKEPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		id, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("IKE policy ID must be a number, got: %s", parsed.ID))
			return
		}

		ike, httpResp, err := r.client.VpnAPI.VpnIkePoliciesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing IKEPolicy", utils.FormatAPIError("read IKE policy", err, httpResp))
			return
		}

		var data IKEPolicyResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, ike.HasTags(), ike.GetTags(), data.Tags)
		if parsed.HasCustomFields {
			if len(parsed.CustomFields) == 0 {
				data.CustomFields = types.SetValueMust(utils.GetCustomFieldsAttributeType().ElemType, []attr.Value{})
			} else {
				ownedSet, setDiags := types.SetValueFrom(ctx, utils.GetCustomFieldsAttributeType().ElemType, parsed.CustomFields)
				resp.Diagnostics.Append(setDiags...)
				if resp.Diagnostics.HasError() {
					return
				}
				data.CustomFields = ownedSet
			}
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}

		r.mapIKEPolicyToState(ctx, ike, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, ike.GetCustomFields(), &resp.Diagnostics)
		} else {
			data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
		}
		if resp.Diagnostics.HasError() {
			return
		}

		if resp.Identity != nil {
			listValue, listDiags := types.ListValueFrom(ctx, types.StringType, parsed.CustomFieldItems)
			resp.Diagnostics.Append(listDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			resp.Diagnostics.Append(resp.Identity.Set(ctx, &utils.ImportIdentityCustomFieldsModel{
				ID:           types.StringValue(parsed.ID),
				CustomFields: listValue,
			})...)
		}

		resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
		return
	}

	importObject(ctx, "ike policy", func(ctx context.Context, id int64) (*netbox.IKEPolicy, *http.Response, error) {
		return r.client.VpnAPI.VpnIkePoliciesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the WritableIKEPolicyRequest.
func (r *IKEPolicyResource) setOptionalFields(ctx context.Context, ikeRequest *netbox.WritableIKEPolicyRequest, plan *IKEPolicyResourceModel, state *IKEPolicyResourceModel, diags *diag.Diagnostics) {
	// Set description
	utils.ApplyDescription(ikeRequest, plan.Description)

	// Version
	if utils.IsSet(plan.Version) {
		versionVal, err := utils.SafeInt32FromValue(plan.Version)
		if err != nil {
			diags.AddError("Invalid value", fmt.Sprintf("Version value overflow: %s", err))
			return
		}
		version := netbox.IKEPolicyVersionValue(versionVal)
		ikeRequest.Version = &version
	}

	// Mode
	// NetBox exposes "mode" as a non-nullable enum field. Practically this means:
	// - For IKEv2 (version=2), mode must not be set.
	// - If a policy already has mode set (IKEv1) and you try to switch to version=2,
	//   NetBox requires mode to be cleared first, but it cannot be cleared via API.
	//   The only viable path is to recreate the resource without mode.
	modeIsKnown := !plan.Mode.IsNull() && !plan.Mode.IsUnknown()
	if utils.IsSet(plan.Version) && plan.Version.ValueInt64() == 2 {
		if modeIsKnown {
			if state == nil {
				diags.AddError(
					"Invalid configuration",
					"Attribute 'mode' is only applicable for IKEv1 (version=1) and must not be set when version=2.",
				)
				return
			}
			diags.AddError(
				"Invalid update",
				"Cannot change IKE policy to version=2 because it has an existing IKEv1-only 'mode' set in NetBox. NetBox does not allow clearing 'mode' via update; recreate the resource without 'mode' to use version=2.",
			)
			return
		}
		if state != nil && utils.IsSet(state.Mode) {
			diags.AddError(
				"Invalid update",
				"Cannot change IKE policy to version=2 because it has an existing IKEv1-only 'mode' set in NetBox. NetBox does not allow clearing 'mode' via update; recreate the resource without 'mode' to use version=2.",
			)
			return
		}
	} else if modeIsKnown {
		mode := netbox.IKEPolicyModeValue(plan.Mode.ValueString())
		ikeRequest.Mode = *netbox.NewNullableIKEPolicyModeValue(&mode)
	}

	// Proposals
	if utils.IsSet(plan.Proposals) {
		var proposalIDs []int64
		diags.Append(plan.Proposals.ElementsAs(ctx, &proposalIDs, false)...)
		if diags.HasError() {
			return
		}
		ikeRequest.Proposals = proposalIDs
	} else if state != nil && utils.IsSet(state.Proposals) {
		// If proposals were previously set but are now removed from config, explicitly clear them.
		ikeRequest.Proposals = []int64{}
	}

	// Preshared Key
	if utils.IsSet(plan.PresharedKey) {
		key := plan.PresharedKey.ValueString()
		ikeRequest.PresharedKey = &key
	} else if plan.PresharedKey.IsNull() && state != nil && !state.PresharedKey.IsNull() {
		// The state only has a key that was configured. One that was set outside
		// Terraform isn't shown, so an update must not clear it.
		ikeRequest.SetPresharedKey("")
	}

	// Set comments, tags, and custom fields with merge-aware helpers
	utils.ApplyComments(ikeRequest, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, ikeRequest, plan.Tags, diags)
	// Apply custom fields with merge logic to preserve unmanaged fields
	if state != nil {
		utils.ApplyCustomFieldsWithMerge(ctx, ikeRequest, plan.CustomFields, state.CustomFields, diags)
	} else {
		// During Create, no state exists yet
		utils.ApplyCustomFields(ctx, ikeRequest, plan.CustomFields, diags)
	}
	if diags.HasError() {
		return
	}
}

// mapIKEPolicyToState maps an IKEPolicy API response to the Terraform state model.
func (r *IKEPolicyResource) mapIKEPolicyToState(ctx context.Context, ike *netbox.IKEPolicy, data *IKEPolicyResourceModel, diags *diag.Diagnostics) {
	// ID
	data.ID = types.StringValue(fmt.Sprintf("%d", ike.Id))

	// Name
	data.Name = types.StringValue(ike.Name)

	// Description
	if ike.Description != nil && *ike.Description != "" {
		data.Description = types.StringValue(*ike.Description)
	} else {
		data.Description = types.StringNull()
	}

	// Version
	if ike.Version.Value != nil {
		data.Version = types.Int64Value(int64(*ike.Version.Value))
	} else {
		data.Version = types.Int64Null()
	}

	// Mode
	if ike.Mode != nil && ike.Mode.Value != nil && *ike.Mode.Value != "" {
		data.Mode = types.StringValue(string(*ike.Mode.Value))
	} else {
		data.Mode = types.StringNull()
	}

	// Proposals
	if len(ike.Proposals) > 0 {
		proposalIDs := make([]int64, len(ike.Proposals))
		for i, proposal := range ike.Proposals {
			proposalIDs[i] = proposal.Id
		}
		proposalsValue, _ := types.SetValueFrom(ctx, types.Int64Type, proposalIDs)
		data.Proposals = proposalsValue
	} else {
		data.Proposals = types.SetNull(types.Int64Type)
	}

	// Preshared Key - don't read from API (sensitive, not returned)
	// Keep the value from state if it exists
	if data.PresharedKey.IsNull() {
		data.PresharedKey = types.StringNull()
	}

	// Comments
	if ike.Comments != nil && *ike.Comments != "" {
		data.Comments = types.StringValue(*ike.Comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Handle tags with filter-to-owned pattern
	planTags := data.Tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, ike.HasTags(), ike.GetTags(), planTags)

	// Handle custom fields using filter-to-owned pattern
	// Only populate fields that are declared in the config
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, ike.GetCustomFields(), diags)
}
