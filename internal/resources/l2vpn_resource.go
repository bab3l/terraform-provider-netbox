// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &L2VPNResource{}
	_ resource.ResourceWithImportState = &L2VPNResource{}
	_ resource.ResourceWithIdentity    = &L2VPNResource{}
)

func NewL2VPNResource() resource.Resource {
	return &L2VPNResource{}
}

// L2VPNResource defines the resource implementation.
type L2VPNResource struct {
	ownedResource
}

// L2VPNResourceModel describes the resource data model.
type L2VPNResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Slug          types.String `tfsdk:"slug"`
	Type          types.String `tfsdk:"type"`
	Identifier    types.Int64  `tfsdk:"identifier"`
	ImportTargets types.Set    `tfsdk:"import_targets"`
	ExportTargets types.Set    `tfsdk:"export_targets"`
	Tenant        types.String `tfsdk:"tenant"`
	Description   types.String `tfsdk:"description"`
	Comments      types.String `tfsdk:"comments"`
	Tags          types.Set    `tfsdk:"tags"`
	CustomFields  types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *L2VPNResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_l2vpn"
}

func (r *L2VPNResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a Layer 2 VPN in Netbox. L2VPNs represent layer 2 virtual private network services such as VPLS, VXLAN, EVPN, etc.",
		Attributes: map[string]schema.Attribute{
			"id":   nbschema.IDAttribute("L2VPN"),
			"name": nbschema.NameAttribute("L2VPN", 100),
			"slug": nbschema.SlugAttribute("L2VPN"),
			"type": schema.StringAttribute{
				MarkdownDescription: "L2VPN type. Valid values: " + choices.List(netbox.AllowedL2VPNTypeValueEnumValues) + ".",
				Required:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedL2VPNTypeValueEnumValues),
				},
			},
			"identifier": schema.Int64Attribute{
				MarkdownDescription: "Numeric identifier unique to the parent L2VPN.",
				Optional:            true,
			},
			"import_targets": schema.SetAttribute{
				MarkdownDescription: "Set of route target IDs to import.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"export_targets": schema.SetAttribute{
				MarkdownDescription: "Set of route target IDs to export.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"tenant": schema.StringAttribute{
				MarkdownDescription: "ID of the tenant this L2VPN belongs to.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						validators.IntegerRegex(),
						"must be a valid integer ID",
					),
				},
			},
		},
	}

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("L2VPN"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *L2VPNResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *L2VPNResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *L2VPNResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data L2VPNResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the API request
	l2vpnRequest := netbox.NewWritableL2VPNRequest(
		data.Name.ValueString(),
		data.Slug.ValueString(),
		netbox.L2VPNTypeValue(data.Type.ValueString()),
	)

	// Set optional fields
	if !data.Identifier.IsNull() && !data.Identifier.IsUnknown() {
		l2vpnRequest.SetIdentifier(data.Identifier.ValueInt64())
	}

	// Set common fields (description, comments)
	utils.ApplyDescriptiveFields(l2vpnRequest, data.Description, data.Comments)

	// Set tags and custom fields
	utils.ApplyTagsFromSlugs(ctx, r.client, l2vpnRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, l2vpnRequest, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &l2vpnRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Handle tenant reference
	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenantRef, diags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		l2vpnRequest.Tenant = *netbox.NewNullableInt64(tenantRef)
	}

	// Handle import targets
	if !data.ImportTargets.IsNull() && !data.ImportTargets.IsUnknown() {
		var targetIDs []string
		diags := data.ImportTargets.ElementsAs(ctx, &targetIDs, false)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		var importTargets []int64
		for _, idStr := range targetIDs {
			id, err := utils.ParseID(idStr)
			if err != nil {
				resp.Diagnostics.AddError("Invalid route target ID", fmt.Sprintf("Route targets must be given by ID: %s", err))
				return
			}
			importTargets = append(importTargets, id)
		}
		l2vpnRequest.ImportTargets = importTargets
	}

	// Handle export targets
	if !data.ExportTargets.IsNull() && !data.ExportTargets.IsUnknown() {
		var targetIDs []string
		diags := data.ExportTargets.ElementsAs(ctx, &targetIDs, false)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		var exportTargets []int64
		for _, idStr := range targetIDs {
			id, err := utils.ParseID(idStr)
			if err != nil {
				resp.Diagnostics.AddError("Invalid route target ID", fmt.Sprintf("Route targets must be given by ID: %s", err))
				return
			}
			exportTargets = append(exportTargets, id)
		}
		l2vpnRequest.ExportTargets = exportTargets
	}
	tflog.Debug(ctx, "Creating L2VPN", map[string]interface{}{
		"name": data.Name.ValueString(),
		"slug": data.Slug.ValueString(),
		"type": data.Type.ValueString(),
	})

	// Call the API
	l2vpn, httpResp, err := r.client.VpnAPI.VpnL2vpnsCreate(ctx).WritableL2VPNRequest(*l2vpnRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating L2VPN",
			utils.FormatAPIError("create L2VPN", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create L2VPN", httpResp, http.StatusCreated) {
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, l2vpn, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Trace(ctx, "Created L2VPN resource", map[string]interface{}{
		"id":   data.ID.ValueString(),
		"name": data.Name.ValueString(),
	})
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, l2vpn.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *L2VPNResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data L2VPNResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse L2VPN ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Read from API
	l2vpn, httpResp, err := r.client.VpnAPI.VpnL2vpnsRetrieve(ctx, idInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading L2VPN",
			utils.FormatAPIError("read L2VPN", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read L2VPN", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, l2vpn, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerRead(ctx, l2vpn.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *L2VPNResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data L2VPNResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse L2VPN ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Build the API request
	l2vpnRequest := netbox.NewWritableL2VPNRequest(
		data.Name.ValueString(),
		data.Slug.ValueString(),
		netbox.L2VPNTypeValue(data.Type.ValueString()),
	)

	// Set optional fields
	if !data.Identifier.IsNull() && !data.Identifier.IsUnknown() {
		l2vpnRequest.SetIdentifier(data.Identifier.ValueInt64())
	} else {
		l2vpnRequest.SetIdentifierNil()
	}

	// Set common fields with merge-aware custom fields
	if !data.Tags.IsNull() && !data.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, l2vpnRequest, data.Tags, &resp.Diagnostics)
	} else if !state.Tags.IsNull() && !state.Tags.IsUnknown() {
		utils.ApplyTagsFromSlugs(ctx, r.client, l2vpnRequest, state.Tags, &resp.Diagnostics)
	}
	utils.ApplyDescriptiveFields(l2vpnRequest, data.Description, data.Comments)
	utils.ApplyCustomFieldsWithMerge(ctx, l2vpnRequest, data.CustomFields, state.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &l2vpnRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Handle tenant reference
	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenantRef, diags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		l2vpnRequest.Tenant = *netbox.NewNullableInt64(tenantRef)
	} else if data.Tenant.IsNull() {
		l2vpnRequest.SetTenantNil()
	}

	// Handle import targets
	if !data.ImportTargets.IsNull() && !data.ImportTargets.IsUnknown() {
		var targetIDs []string
		diags := data.ImportTargets.ElementsAs(ctx, &targetIDs, false)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		var importTargets []int64
		for _, idStr := range targetIDs {
			id, err := utils.ParseID(idStr)
			if err != nil {
				resp.Diagnostics.AddError("Invalid route target ID", fmt.Sprintf("Route targets must be given by ID: %s", err))
				return
			}
			importTargets = append(importTargets, id)
		}
		l2vpnRequest.ImportTargets = importTargets
	} else {
		l2vpnRequest.ImportTargets = []int64{}
	}

	// Handle export targets
	if !data.ExportTargets.IsNull() && !data.ExportTargets.IsUnknown() {
		var targetIDs []string
		diags := data.ExportTargets.ElementsAs(ctx, &targetIDs, false)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		var exportTargets []int64
		for _, idStr := range targetIDs {
			id, err := utils.ParseID(idStr)
			if err != nil {
				resp.Diagnostics.AddError("Invalid route target ID", fmt.Sprintf("Route targets must be given by ID: %s", err))
				return
			}
			exportTargets = append(exportTargets, id)
		}
		l2vpnRequest.ExportTargets = exportTargets
	} else {
		l2vpnRequest.ExportTargets = []int64{}
	}
	tflog.Debug(ctx, "Updating L2VPN", map[string]interface{}{
		"id":   idInt,
		"name": data.Name.ValueString(),
	})

	// Call the API
	l2vpn, httpResp, err := r.client.VpnAPI.VpnL2vpnsUpdate(ctx, idInt).WritableL2VPNRequest(*l2vpnRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating L2VPN",
			utils.FormatAPIError("update L2VPN", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update L2VPN", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapResponseToState(ctx, l2vpn, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.ownerApplied(ctx, l2vpn.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *L2VPNResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data L2VPNResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse ID
	idInt, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID format",
			fmt.Sprintf("Could not parse L2VPN ID '%s': %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting L2VPN", map[string]interface{}{
		"id":   idInt,
		"name": data.Name.ValueString(),
	})

	// Call the API
	httpResp, err := r.client.VpnAPI.VpnL2vpnsDestroy(ctx, idInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting L2VPN",
			utils.FormatAPIError("delete L2VPN", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete L2VPN", httpResp, http.StatusNoContent) {
		return
	}
}

func (r *L2VPNResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		idInt, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid ID format", fmt.Sprintf("Could not parse L2VPN ID '%s': %s", parsed.ID, err.Error()))
			return
		}
		l2vpn, httpResp, err := r.client.VpnAPI.VpnL2vpnsRetrieve(ctx, idInt).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing L2VPN", utils.FormatAPIError("read L2VPN", err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import L2VPN", httpResp, http.StatusOK) {
			return
		}

		var data L2VPNResourceModel
		if l2vpn.HasTenant() && l2vpn.GetTenant().Id != 0 {
			tenant := l2vpn.GetTenant()
			data.Tenant = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
		}
		if l2vpn.HasImportTargets() && len(l2vpn.GetImportTargets()) > 0 {
			var targetIDs []string
			for _, target := range l2vpn.GetImportTargets() {
				targetIDs = append(targetIDs, fmt.Sprintf("%d", target.GetId()))
			}
			importSet, setDiags := types.SetValueFrom(ctx, types.StringType, targetIDs)
			resp.Diagnostics.Append(setDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			data.ImportTargets = importSet
		}
		if l2vpn.HasExportTargets() && len(l2vpn.GetExportTargets()) > 0 {
			var targetIDs []string
			for _, target := range l2vpn.GetExportTargets() {
				targetIDs = append(targetIDs, fmt.Sprintf("%d", target.GetId()))
			}
			exportSet, setDiags := types.SetValueFrom(ctx, types.StringType, targetIDs)
			resp.Diagnostics.Append(setDiags...)
			if resp.Diagnostics.HasError() {
				return
			}
			data.ExportTargets = exportSet
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, l2vpn.HasTags(), l2vpn.GetTags(), data.Tags)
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

		r.mapResponseToState(ctx, l2vpn, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, l2vpn.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "l2vpn", func(ctx context.Context, id int64) (*netbox.L2VPN, *http.Response, error) {
		return r.client.VpnAPI.VpnL2vpnsRetrieve(ctx, id).Execute()
	}, req, resp)
}

// mapResponseToState maps an L2VPN API response to the Terraform state model.
func (r *L2VPNResource) mapResponseToState(ctx context.Context, l2vpn *netbox.L2VPN, data *L2VPNResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", l2vpn.GetId()))
	data.Name = types.StringValue(l2vpn.GetName())
	data.Slug = types.StringValue(l2vpn.GetSlug())

	// Type
	if l2vpnType := l2vpn.Type.GetValue(); l2vpnType != "" {
		data.Type = types.StringValue(string(l2vpnType))
	}

	// Identifier
	if l2vpn.HasIdentifier() && l2vpn.GetIdentifier() != 0 {
		data.Identifier = types.Int64Value(l2vpn.GetIdentifier())
	} else {
		data.Identifier = types.Int64Null()
	}

	// Description
	if l2vpn.HasDescription() && l2vpn.GetDescription() != "" {
		data.Description = types.StringValue(l2vpn.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if l2vpn.HasComments() && l2vpn.GetComments() != "" {
		data.Comments = types.StringValue(l2vpn.GetComments())
	} else {
		data.Comments = types.StringNull()
	}

	// Tenant - preserve user's input format
	if l2vpn.HasTenant() && l2vpn.GetTenant().Id != 0 {
		tenant := l2vpn.GetTenant()

		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenant.GetName(), tenant.GetSlug(), tenant.GetId())
	} else {
		data.Tenant = types.StringNull()
	}

	// Import targets
	if l2vpn.HasImportTargets() && len(l2vpn.GetImportTargets()) > 0 {
		var targetIDs []string
		for _, target := range l2vpn.GetImportTargets() {
			targetIDs = append(targetIDs, fmt.Sprintf("%d", target.GetId()))
		}
		targetSet, d := types.SetValueFrom(ctx, types.StringType, targetIDs)
		diags.Append(d...)
		data.ImportTargets = targetSet
	} else {
		data.ImportTargets = types.SetNull(types.StringType)
	}

	// Export targets
	if l2vpn.HasExportTargets() && len(l2vpn.GetExportTargets()) > 0 {
		var targetIDs []string
		for _, target := range l2vpn.GetExportTargets() {
			targetIDs = append(targetIDs, fmt.Sprintf("%d", target.GetId()))
		}
		targetSet, d := types.SetValueFrom(ctx, types.StringType, targetIDs)
		diags.Append(d...)
		data.ExportTargets = targetSet
	} else {
		data.ExportTargets = types.SetNull(types.StringType)
	}

	// Handle tags using filter-to-owned approach
	planTags := data.Tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, l2vpn.HasTags(), l2vpn.GetTags(), planTags)

	// Handle custom fields using consolidated helper with filtered-to-owned
	if l2vpn.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, l2vpn.GetCustomFields(), diags)
	}
}
