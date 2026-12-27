// Package resources provides Terraform resource implementations for NetBox objects.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	lookup "github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &PowerFeedResource{}
	_ resource.ResourceWithConfigure   = &PowerFeedResource{}
	_ resource.ResourceWithImportState = &PowerFeedResource{}
	_ resource.ResourceWithIdentity    = &PowerFeedResource{}
)

// NewPowerFeedResource returns a new resource implementing the power feed resource.
func NewPowerFeedResource() resource.Resource {
	return &PowerFeedResource{}
}

// PowerFeedResource defines the resource implementation.
type PowerFeedResource struct {
	ownedResource
}

// PowerFeedResourceModel describes the resource data model.
type PowerFeedResourceModel struct {
	ID             types.String `tfsdk:"id"`
	PowerPanel     types.String `tfsdk:"power_panel"`
	Rack           types.String `tfsdk:"rack"`
	Name           types.String `tfsdk:"name"`
	Status         types.String `tfsdk:"status"`
	Type           types.String `tfsdk:"type"`
	Supply         types.String `tfsdk:"supply"`
	Phase          types.String `tfsdk:"phase"`
	Voltage        types.Int64  `tfsdk:"voltage"`
	Amperage       types.Int64  `tfsdk:"amperage"`
	MaxUtilization types.Int64  `tfsdk:"max_utilization"`
	MarkConnected  types.Bool   `tfsdk:"mark_connected"`
	Description    types.String `tfsdk:"description"`
	Tenant         types.String `tfsdk:"tenant"`
	Comments       types.String `tfsdk:"comments"`
	Tags           types.Set    `tfsdk:"tags"`
	CustomFields   types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *PowerFeedResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_power_feed"
}

// Schema defines the schema for the resource.
func (r *PowerFeedResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a power feed in NetBox. Power feeds represent connections from power panels to racks.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the power feed.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"power_panel": nbschema.RequiredReferenceAttributeWithDiffSuppress("power_panel", "The power panel this feed originates from (ID or name)."),
			"rack":        nbschema.ReferenceAttributeWithDiffSuppress("rack", "The rack this feed connects to (ID or name)."),
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the power feed.",
				Required:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Status of the power feed. Valid values: " + choices.ExtensibleList(netbox.AllowedPowerFeedStatusValueEnumValues) + ". Default: `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of the power feed. Valid values: " + choices.List(netbox.AllowedPowerFeedTypeValueEnumValues) + ". Default: `primary`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("primary"),
			},
			"supply": schema.StringAttribute{
				MarkdownDescription: "Supply type. Valid values: " + choices.List(netbox.AllowedPowerFeedSupplyValueEnumValues) + ". Default: `ac`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("ac"),
			},
			"phase": schema.StringAttribute{
				MarkdownDescription: "Phase type. Valid values: " + choices.List(netbox.AllowedPowerFeedPhaseValueEnumValues) + ". Default: `single-phase`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("single-phase"),
			},
			"voltage": schema.Int64Attribute{
				MarkdownDescription: "Voltage in volts. Default: 120.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(120),
			},
			"amperage": schema.Int64Attribute{
				MarkdownDescription: "Amperage in amps. Default: 20.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(20),
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"max_utilization": schema.Int64Attribute{
				MarkdownDescription: "Maximum utilization percentage (1-100). Default: 80.",
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(80),
				Validators:          []validator.Int64{int64validator.AtLeast(0)},
			},
			"mark_connected": schema.BoolAttribute{
				MarkdownDescription: "Treat as if a cable is connected. Default: false. Removing the attribute keeps the current value.",
				Optional:            true,
				Computed:            true,
			},
			"tenant": nbschema.ReferenceAttributeWithDiffSuppress("tenant", "The tenant this power feed belongs to (ID or slug)."),
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("power feed"))

	// Add tags and custom fields
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *PowerFeedResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *PowerFeedResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates the resource.
func (r *PowerFeedResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PowerFeedResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Lookup power panel
	powerPanel, diags := lookup.LookupPowerPanel(ctx, r.client, data.PowerPanel.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request
	apiReq := netbox.NewWritablePowerFeedRequest(*powerPanel, data.Name.ValueString())

	// Set optional fields
	if !data.Rack.IsNull() && !data.Rack.IsUnknown() {
		rack, diags := lookup.LookupRack(ctx, r.client, data.Rack.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetRack(*rack)
	}

	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		status := netbox.PowerFeedStatusValue(data.Status.ValueString())
		apiReq.SetStatus(status)
	}

	if !data.Type.IsNull() && !data.Type.IsUnknown() {
		feedType := netbox.PowerFeedTypeValue(data.Type.ValueString())
		apiReq.SetType(feedType)
	}

	if !data.Supply.IsNull() && !data.Supply.IsUnknown() {
		supply := netbox.PowerFeedSupplyValue(data.Supply.ValueString())
		apiReq.SetSupply(supply)
	}

	if !data.Phase.IsNull() && !data.Phase.IsUnknown() {
		phase := netbox.PowerFeedPhaseValue(data.Phase.ValueString())
		apiReq.SetPhase(phase)
	}

	if !data.Voltage.IsNull() && !data.Voltage.IsUnknown() {
		voltage, err := utils.SafeInt32FromValue(data.Voltage)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Voltage value overflow: %s", err))
			return
		}
		apiReq.SetVoltage(voltage)
	}

	if !data.Amperage.IsNull() && !data.Amperage.IsUnknown() {
		amperage, err := utils.SafeInt32FromValue(data.Amperage)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Amperage value overflow: %s", err))
			return
		}
		apiReq.SetAmperage(amperage)
	}

	if !data.MaxUtilization.IsNull() && !data.MaxUtilization.IsUnknown() {
		maxUtilization, err := utils.SafeInt32FromValue(data.MaxUtilization)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("MaxUtilization value overflow: %s", err))
			return
		}
		apiReq.SetMaxUtilization(maxUtilization)
	}

	if !data.MarkConnected.IsNull() && !data.MarkConnected.IsUnknown() {
		apiReq.SetMarkConnected(data.MarkConnected.ValueBool())
	}

	// Apply description
	utils.ApplyDescription(apiReq, data.Description)

	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenant, diags := lookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetTenant(*tenant)
	}

	// Apply common fields (comments, tags, custom_fields)
	utils.ApplyComments(apiReq, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, apiReq, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, apiReq, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &apiReq.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating power feed", map[string]interface{}{
		"name": data.Name.ValueString(),
	})
	response, httpResp, err := r.client.DcimAPI.DcimPowerFeedsCreate(ctx).WritablePowerFeedRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating power feed",
			utils.FormatAPIError(fmt.Sprintf("create power feed %s", data.Name.ValueString()), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create power feed", httpResp, http.StatusCreated) {
		return
	}

	// Save plan state for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	// Map response to model
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags and custom_fields
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, response.HasTags(), response.GetTags(), planTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, response.GetCustomFields(), &resp.Diagnostics)

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created power feed", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})
	data.ownerApplied(ctx, response.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the resource state.
func (r *PowerFeedResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PowerFeedResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pfID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Power Feed ID",
			fmt.Sprintf("Power feed ID must be a number, got: %s", data.ID.ValueString()),
		)
		return
	}
	tflog.Debug(ctx, "Reading power feed", map[string]interface{}{
		"id": pfID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimPowerFeedsRetrieve(ctx, pfID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading power feed",
			utils.FormatAPIError(fmt.Sprintf("read power feed ID %d", pfID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read power feed", httpResp, http.StatusOK) {
		return
	}

	// Save state for filter-to-owned pattern
	stateTags := data.Tags
	stateCustomFields := data.CustomFields

	// Map response to model
	r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve null/empty state values for tags and custom_fields
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, response.HasTags(), response.GetTags(), stateTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, stateCustomFields, response.GetCustomFields(), &resp.Diagnostics)

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, response.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource.
func (r *PowerFeedResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Read both state and plan for merge-aware custom fields
	var state, plan PowerFeedResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pfID, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Power Feed ID",
			fmt.Sprintf("Power feed ID must be a number, got: %s", plan.ID.ValueString()),
		)
		return
	}

	// Lookup power panel
	powerPanel, diags := lookup.LookupPowerPanel(ctx, r.client, plan.PowerPanel.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build request
	apiReq := netbox.NewWritablePowerFeedRequest(*powerPanel, plan.Name.ValueString())

	// Set optional fields
	if !plan.Rack.IsNull() && !plan.Rack.IsUnknown() {
		rack, diags := lookup.LookupRack(ctx, r.client, plan.Rack.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetRack(*rack)
	} else if plan.Rack.IsNull() {
		apiReq.SetRackNil()
	}

	if !plan.Status.IsNull() && !plan.Status.IsUnknown() {
		status := netbox.PowerFeedStatusValue(plan.Status.ValueString())
		apiReq.SetStatus(status)
	} else if plan.Status.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["status"] = nil
	}

	if !plan.Type.IsNull() && !plan.Type.IsUnknown() {
		feedType := netbox.PowerFeedTypeValue(plan.Type.ValueString())
		apiReq.SetType(feedType)
	} else if plan.Type.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["type"] = nil
	}

	if !plan.Supply.IsNull() && !plan.Supply.IsUnknown() {
		supply := netbox.PowerFeedSupplyValue(plan.Supply.ValueString())
		apiReq.SetSupply(supply)
	} else if plan.Supply.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["supply"] = nil
	}

	if !plan.Phase.IsNull() && !plan.Phase.IsUnknown() {
		phase := netbox.PowerFeedPhaseValue(plan.Phase.ValueString())
		apiReq.SetPhase(phase)
	} else if plan.Phase.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["phase"] = nil
	}

	if !plan.Voltage.IsNull() && !plan.Voltage.IsUnknown() {
		voltage, err := utils.SafeInt32FromValue(plan.Voltage)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Voltage value overflow: %s", err))
			return
		}
		apiReq.SetVoltage(voltage)
	} else if plan.Voltage.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["voltage"] = nil
	}

	if !plan.Amperage.IsNull() && !plan.Amperage.IsUnknown() {
		amperage, err := utils.SafeInt32FromValue(plan.Amperage)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("Amperage value overflow: %s", err))
			return
		}
		apiReq.SetAmperage(amperage)
	} else if plan.Amperage.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["amperage"] = nil
	}

	if !plan.MaxUtilization.IsNull() && !plan.MaxUtilization.IsUnknown() {
		maxUtilization, err := utils.SafeInt32FromValue(plan.MaxUtilization)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("MaxUtilization value overflow: %s", err))
			return
		}
		apiReq.SetMaxUtilization(maxUtilization)
	} else if plan.MaxUtilization.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["max_utilization"] = nil
	}

	if !plan.MarkConnected.IsNull() && !plan.MarkConnected.IsUnknown() {
		apiReq.SetMarkConnected(plan.MarkConnected.ValueBool())
	} else if plan.MarkConnected.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if apiReq.AdditionalProperties == nil {
			apiReq.AdditionalProperties = make(map[string]interface{})
		}
		apiReq.AdditionalProperties["mark_connected"] = nil
	}

	utils.ApplyDescription(apiReq, plan.Description)
	if !plan.Tenant.IsNull() && !plan.Tenant.IsUnknown() {
		tenant, diags := lookup.LookupTenant(ctx, r.client, plan.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		apiReq.SetTenant(*tenant)
	} else if plan.Tenant.IsNull() {
		apiReq.SetTenantNil()
	}

	// Apply common fields (comments, tags, custom_fields) - merge-aware
	utils.ApplyComments(apiReq, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, apiReq, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFieldsWithMerge(ctx, apiReq, plan.CustomFields, state.CustomFields, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &apiReq.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating power feed", map[string]interface{}{
		"id": pfID,
	})
	response, httpResp, err := r.client.DcimAPI.DcimPowerFeedsUpdate(ctx, pfID).WritablePowerFeedRequest(*apiReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating power feed",
			utils.FormatAPIError(fmt.Sprintf("update power feed ID %d", pfID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update power feed", httpResp, http.StatusOK) {
		return
	}

	// Save plan state for filter-to-owned pattern
	planTags := plan.Tags
	planCustomFields := plan.CustomFields

	// Map response to model
	r.mapResponseToModel(ctx, response, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags and custom_fields
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, response.HasTags(), response.GetTags(), planTags)
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, response.GetCustomFields(), &resp.Diagnostics)

	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	plan.ownerApplied(ctx, response.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource.
func (r *PowerFeedResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PowerFeedResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pfID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Power Feed ID",
			fmt.Sprintf("Power feed ID must be a number, got: %s", data.ID.ValueString()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting power feed", map[string]interface{}{
		"id": pfID,
	})
	httpResp, err := r.client.DcimAPI.DcimPowerFeedsDestroy(ctx, pfID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting power feed",
			utils.FormatAPIError(fmt.Sprintf("delete power feed ID %d", pfID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete power feed", httpResp, http.StatusNoContent) {
		return
	}
}

// ImportState imports an existing resource.
func (r *PowerFeedResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		pfID, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("Power feed ID must be a number, got: %s", parsed.ID))
			return
		}
		response, httpResp, err := r.client.DcimAPI.DcimPowerFeedsRetrieve(ctx, pfID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing power feed", utils.FormatAPIError(fmt.Sprintf("import power feed ID %d", pfID), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import power feed", httpResp, http.StatusOK) {
			return
		}

		var data PowerFeedResourceModel
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, response.HasTags(), response.GetTags(), data.Tags)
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

		r.mapResponseToModel(ctx, response, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, response.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "power feed", func(ctx context.Context, id int64) (*netbox.PowerFeed, *http.Response, error) {
		return r.client.DcimAPI.DcimPowerFeedsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapResponseToModel maps the API response to the Terraform model.
func (r *PowerFeedResource) mapResponseToModel(ctx context.Context, pf *netbox.PowerFeed, data *PowerFeedResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", pf.GetId()))
	data.Name = types.StringValue(pf.GetName())

	// Map power panel - preserve user's input format
	if panel := pf.GetPowerPanel(); panel.Id != 0 {
		data.PowerPanel = utils.UpdateReferenceAttribute(data.PowerPanel, panel.GetName(), "", panel.GetId())
	}

	// Map rack - preserve user's input format
	if pf.Rack.IsSet() && pf.Rack.Get() != nil {
		rack := pf.Rack.Get()
		data.Rack = utils.UpdateReferenceAttribute(data.Rack, rack.GetName(), "", rack.GetId())
	} else {
		data.Rack = types.StringNull()
	}

	// Map status
	if status, ok := pf.GetStatusOk(); ok && status != nil {
		data.Status = types.StringValue(string(status.GetValue()))
	} else {
		data.Status = types.StringNull()
	}

	// Map type
	if feedType, ok := pf.GetTypeOk(); ok && feedType != nil {
		data.Type = types.StringValue(string(feedType.GetValue()))
	} else {
		data.Type = types.StringNull()
	}

	// Map supply
	if supply, ok := pf.GetSupplyOk(); ok && supply != nil {
		data.Supply = types.StringValue(string(supply.GetValue()))
	} else {
		data.Supply = types.StringNull()
	}

	// Map phase
	if phase, ok := pf.GetPhaseOk(); ok && phase != nil {
		data.Phase = types.StringValue(string(phase.GetValue()))
	} else {
		data.Phase = types.StringNull()
	}

	// Map voltage - always set since it's computed (defaults to 120)
	if voltage, ok := pf.GetVoltageOk(); ok && voltage != nil {
		data.Voltage = types.Int64Value(int64(*voltage))
	} else {
		data.Voltage = types.Int64Value(120)
	}

	// Map amperage - always set since it's computed (defaults to 20)
	if amperage, ok := pf.GetAmperageOk(); ok && amperage != nil {
		data.Amperage = types.Int64Value(int64(*amperage))
	} else {
		data.Amperage = types.Int64Value(20)
	}

	// Map max_utilization
	if maxUtil, ok := pf.GetMaxUtilizationOk(); ok && maxUtil != nil {
		data.MaxUtilization = types.Int64Value(int64(*maxUtil))
	} else {
		data.MaxUtilization = types.Int64Value(80)
	}

	// Map mark_connected
	if mc, ok := pf.GetMarkConnectedOk(); ok && mc != nil {
		data.MarkConnected = types.BoolValue(*mc)
	} else {
		data.MarkConnected = types.BoolNull()
	}

	// Map description
	if desc, ok := pf.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Map tenant - preserve user's input format
	if pf.Tenant.IsSet() && pf.Tenant.Get() != nil {
		tenant := pf.Tenant.Get()
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}

	// Map comments
	if comments, ok := pf.GetCommentsOk(); ok && comments != nil && *comments != "" {
		data.Comments = types.StringValue(*comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Preserve null/empty state for tags and custom_fields (critical for drift prevention)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, pf.HasTags(), pf.GetTags(), data.Tags)
	if !data.CustomFields.IsNull() {
		data.CustomFields = utils.PopulateCustomFieldsFromAPI(ctx, pf.HasCustomFields(), pf.GetCustomFields(), data.CustomFields, diags)
	}
}
