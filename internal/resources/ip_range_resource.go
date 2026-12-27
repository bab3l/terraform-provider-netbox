// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &IPRangeResource{}
	_ resource.ResourceWithConfigure   = &IPRangeResource{}
	_ resource.ResourceWithImportState = &IPRangeResource{}
	_ resource.ResourceWithIdentity    = &IPRangeResource{}
)

// NewIPRangeResource returns a new IP Range resource.
func NewIPRangeResource() resource.Resource {
	return &IPRangeResource{}
}

// IPRangeResource defines the resource implementation.
type IPRangeResource struct {
	ownedResource
}

// IPRangeResourceModel describes the resource data model.
type IPRangeResourceModel struct {
	ID           types.String `tfsdk:"id"`
	StartAddress types.String `tfsdk:"start_address"`
	EndAddress   types.String `tfsdk:"end_address"`
	Size         types.Int64  `tfsdk:"size"`
	VRF          types.String `tfsdk:"vrf"`
	Tenant       types.String `tfsdk:"tenant"`
	Status       types.String `tfsdk:"status"`
	Role         types.String `tfsdk:"role"`
	Description  types.String `tfsdk:"description"`
	Comments     types.String `tfsdk:"comments"`
	MarkUtilized types.Bool   `tfsdk:"mark_utilized"`
	Tags         types.Set    `tfsdk:"tags"`
	CustomFields types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *IPRangeResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ip_range"
}

// Schema defines the schema for the resource.
func (r *IPRangeResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an IP address range in Netbox. IP ranges are used to define a contiguous range of IP addresses within a prefix.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the IP range.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"start_address": nbschema.IPAddressAttribute("The first IP address of the range, such as `10.0.0.10`. With a prefix length (`10.0.0.10/24`), addresses that NetBox allocates from the range get it too. Without one, NetBox stores `/32`, or `/128` for IPv6. Both addresses need the same prefix length."),
			"end_address":   nbschema.IPAddressAttribute("The last IP address of the range, such as `10.0.0.20`. With a prefix length (`10.0.0.20/24`), addresses that NetBox allocates from the range get it too. Without one, NetBox stores `/32`, or `/128` for IPv6. Both addresses need the same prefix length."),
			"size": schema.Int64Attribute{
				MarkdownDescription: "The number of IP addresses in the range (computed).",
				Computed:            true,
			},
			"vrf": schema.StringAttribute{
				MarkdownDescription: "The name or ID of the VRF this IP range is assigned to.",
				Optional:            true,
			},
			"tenant": schema.StringAttribute{
				MarkdownDescription: "The name or ID of the tenant this IP range is assigned to.",
				Optional:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the IP range. Valid values are: " + choices.ExtensibleList(netbox.AllowedIPRangeStatusValueEnumValues) + ". Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "The name or ID of the IPAM role for this IP range.",
				Optional:            true,
			},
			"mark_utilized": schema.BoolAttribute{
				MarkdownDescription: "Treat this range as fully utilized regardless of actual usage. Defaults to `false`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
		},
	}

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("IP range"))

	// Add tags and custom_fields
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *IPRangeResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *IPRangeResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *IPRangeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data IPRangeResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the IP range request
	ipRangeRequest := netbox.NewWritableIPRangeRequest(data.StartAddress.ValueString(), data.EndAddress.ValueString())

	// Set optional fields (pass nil state since this is a new resource)
	r.setOptionalFields(ctx, ipRangeRequest, &data, nil, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &ipRangeRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating IP range", map[string]interface{}{
		"start_address": data.StartAddress.ValueString(),
		"end_address":   data.EndAddress.ValueString(),
	})

	// Create the IP range
	ipRange, httpResp, err := r.client.IpamAPI.IpamIpRangesCreate(ctx).WritableIPRangeRequest(*ipRangeRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating IP range",
			utils.FormatAPIError("create IP range", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create IP range", httpResp, http.StatusCreated) {
		return
	}

	// Preserve start_address and end_address since they might be normalized by API (e.g., 192.0.3.212 -> 192.0.3.212/32)
	startAddressBeforeMapping := data.StartAddress
	endAddressBeforeMapping := data.EndAddress

	// Map response to model
	r.mapIPRangeToState(ctx, ipRange, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.StartAddress = startAddressBeforeMapping
	data.EndAddress = endAddressBeforeMapping
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Created IP range", map[string]interface{}{
		"id":            data.ID.ValueString(),
		"start_address": data.StartAddress.ValueString(),
		"end_address":   data.EndAddress.ValueString(),
	})

	data.ownerApplied(ctx, ipRange.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *IPRangeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data IPRangeResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Reading IP range", map[string]interface{}{
		"id": id,
	})

	// Get the IP range from Netbox
	ipRange, httpResp, err := r.client.IpamAPI.IpamIpRangesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { resp.State.RemoveResource(ctx) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading IP range",
			utils.FormatAPIError(fmt.Sprintf("read IP range ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read IP range", httpResp, http.StatusOK) {
		return
	}

	// Preserve start_address and end_address since they might be normalized by API (e.g., 192.0.3.212 -> 192.0.3.212/32)
	startAddressBeforeMapping := data.StartAddress
	endAddressBeforeMapping := data.EndAddress

	// Preserve the custom_fields plan/state if it's null or empty
	var planSet types.Set
	if data.CustomFields.IsNull() || len(data.CustomFields.Elements()) == 0 {
		planSet = data.CustomFields
	}

	// Map response to model
	r.mapIPRangeToState(ctx, ipRange, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Restore null/empty custom_fields if it was null/empty before
	if !planSet.IsNull() || (planSet.IsNull() && data.CustomFields.IsNull()) {
		data.CustomFields = planSet
	}

	// Only preserve the original addresses if they were set in the state (i.e., not during import).
	// With a prefix length, they can be compared with the API's.
	if !startAddressBeforeMapping.IsNull() && !hasPrefixLength(startAddressBeforeMapping) {
		data.StartAddress = startAddressBeforeMapping
	}
	if !endAddressBeforeMapping.IsNull() && !hasPrefixLength(endAddressBeforeMapping) {
		data.EndAddress = endAddressBeforeMapping
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Read IP range", map[string]interface{}{
		"id":            data.ID.ValueString(),
		"start_address": data.StartAddress.ValueString(),
		"end_address":   data.EndAddress.ValueString(),
	})

	data.ownerRead(ctx, ipRange.Owner, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *IPRangeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data IPRangeResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read current state for merge-aware custom fields
	var state IPRangeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}

	// Create the IP range request
	ipRangeRequest := netbox.NewWritableIPRangeRequest(data.StartAddress.ValueString(), data.EndAddress.ValueString())

	// Set optional fields with state for merge-aware custom fields
	r.setOptionalFields(ctx, ipRangeRequest, &data, &state, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &ipRangeRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating IP range", map[string]interface{}{
		"id":            id,
		"start_address": data.StartAddress.ValueString(),
		"end_address":   data.EndAddress.ValueString(),
	})

	// Update the IP range
	ipRange, httpResp, err := r.client.IpamAPI.IpamIpRangesUpdate(ctx, id).WritableIPRangeRequest(*ipRangeRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating IP range",
			utils.FormatAPIError(fmt.Sprintf("update IP range ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update IP range", httpResp, http.StatusOK) {
		return
	}

	// Preserve start_address and end_address since they might be normalized by API (e.g., 192.0.3.212 -> 192.0.3.212/32)
	startAddressBeforeUpdate := data.StartAddress
	endAddressBeforeUpdate := data.EndAddress

	// Map response to model
	r.mapIPRangeToState(ctx, ipRange, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.StartAddress = startAddressBeforeUpdate
	data.EndAddress = endAddressBeforeUpdate
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Updated IP range", map[string]interface{}{
		"id":            data.ID.ValueString(),
		"start_address": data.StartAddress.ValueString(),
		"end_address":   data.EndAddress.ValueString(),
	})

	data.ownerApplied(ctx, ipRange.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *IPRangeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data IPRangeResourceModel

	// Read Terraform prior state data into the model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", data.ID.ValueString(), err.Error()),
		)
		return
	}
	tflog.Debug(ctx, "Deleting IP range", map[string]interface{}{
		"id": id,
	})

	// Delete the IP range
	httpResp, err := r.client.IpamAPI.IpamIpRangesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			// Resource already deleted
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting IP range",
			utils.FormatAPIError(fmt.Sprintf("delete IP range ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete IP range", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted IP range", map[string]interface{}{
		"id": id,
	})
}

func (r *IPRangeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
			resp.Diagnostics.AddError(
				"Invalid ID",
				fmt.Sprintf("Unable to parse ID %q: %s", parsed.ID, err.Error()),
			)
			return
		}

		ipRange, httpResp, err := r.client.IpamAPI.IpamIpRangesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing IP range",
				utils.FormatAPIError(fmt.Sprintf("read IP range ID %d", id), err, httpResp),
			)
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import IP range", httpResp, http.StatusOK) {
			return
		}

		var data IPRangeResourceModel
		if ipRange.Vrf.IsSet() && ipRange.Vrf.Get() != nil {
			vrf := ipRange.Vrf.Get()
			data.VRF = types.StringValue(fmt.Sprintf("%d", vrf.GetId()))
		}
		if ipRange.Tenant.IsSet() && ipRange.Tenant.Get() != nil {
			tenant := ipRange.Tenant.Get()
			if tenant.GetSlug() != "" {
				data.Tenant = types.StringValue(tenant.GetSlug())
			} else {
				data.Tenant = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
			}
		}
		if ipRange.Role.IsSet() && ipRange.Role.Get() != nil {
			role := ipRange.Role.Get()
			if role.GetSlug() != "" {
				data.Role = types.StringValue(role.GetSlug())
			} else {
				data.Role = types.StringValue(fmt.Sprintf("%d", role.GetId()))
			}
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(ipRange.Tags) > 0, ipRange.Tags, data.Tags)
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

		r.mapIPRangeToState(ctx, ipRange, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		startAddress := data.StartAddress.ValueString()
		if strings.HasSuffix(startAddress, "/32") || strings.HasSuffix(startAddress, "/128") {
			data.StartAddress = types.StringValue(strings.Split(startAddress, "/")[0])
		}
		endAddress := data.EndAddress.ValueString()
		if strings.HasSuffix(endAddress, "/32") || strings.HasSuffix(endAddress, "/128") {
			data.EndAddress = types.StringValue(strings.Split(endAddress, "/")[0])
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, ipRange.CustomFields, &resp.Diagnostics)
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

	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}

// setOptionalFields sets optional fields on the IP range request from the resource model.
// state is optional and only provided during updates for merge-aware custom fields.
func (r *IPRangeResource) setOptionalFields(ctx context.Context, ipRangeRequest *netbox.WritableIPRangeRequest, data *IPRangeResourceModel, state *IPRangeResourceModel, diags *diag.Diagnostics) {
	// VRF
	if utils.IsSet(data.VRF) {
		vrf, vrfDiags := netboxlookup.LookupVRF(ctx, r.client, data.VRF.ValueString())
		diags.Append(vrfDiags...)
		if diags.HasError() {
			return
		}
		ipRangeRequest.Vrf = *netbox.NewNullableInt64(vrf)
	} else if data.VRF.IsNull() {
		ipRangeRequest.SetVrfNil()
	}

	// Tenant
	if utils.IsSet(data.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return
		}
		ipRangeRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if data.Tenant.IsNull() {
		ipRangeRequest.SetTenantNil()
	}

	// Status
	if utils.IsSet(data.Status) {
		status := netbox.IPRangeStatusValue(data.Status.ValueString())
		ipRangeRequest.Status = &status
	}

	// Role (IPAM Role)
	if utils.IsSet(data.Role) {
		role, roleDiags := netboxlookup.LookupRole(ctx, r.client, data.Role.ValueString())
		diags.Append(roleDiags...)
		if diags.HasError() {
			return
		}
		ipRangeRequest.Role = *netbox.NewNullableInt64(role)
	} else if data.Role.IsNull() {
		ipRangeRequest.SetRoleNil()
	}

	// Mark Utilized
	if utils.IsSet(data.MarkUtilized) {
		markUtilized := data.MarkUtilized.ValueBool()
		ipRangeRequest.MarkUtilized = &markUtilized
	}

	// Apply description and comments
	if !data.Description.IsNull() && !data.Description.IsUnknown() {
		desc := data.Description.ValueString()
		ipRangeRequest.SetDescription(desc)
	} else if data.Description.IsNull() {
		ipRangeRequest.SetDescription("")
	}
	if !data.Comments.IsNull() && !data.Comments.IsUnknown() {
		comments := data.Comments.ValueString()
		ipRangeRequest.SetComments(comments)
	} else if data.Comments.IsNull() {
		ipRangeRequest.SetComments("")
	}

	// Apply tags
	utils.ApplyTagsFromSlugs(ctx, r.client, ipRangeRequest, data.Tags, diags)
	if diags.HasError() {
		return
	}

	// Apply custom fields with merge awareness
	if state != nil {
		// Update: use merge-aware helper
		utils.ApplyCustomFieldsWithMerge(ctx, ipRangeRequest, data.CustomFields, state.CustomFields, diags)
	} else {
		// Create: apply custom fields directly
		utils.ApplyCustomFields(ctx, ipRangeRequest, data.CustomFields, diags)
	}
	if diags.HasError() {
		return
	}
}

// mapIPRangeToState maps a Netbox IPRange to the Terraform state model.

func (r *IPRangeResource) mapIPRangeToState(ctx context.Context, ipRange *netbox.IPRange, data *IPRangeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", ipRange.Id))

	apiStart := ipRange.StartAddress
	if !data.StartAddress.IsNull() && !data.StartAddress.IsUnknown() {
		current := data.StartAddress.ValueString()
		if utils.NormalizeIPAddress(current) == utils.NormalizeIPAddress(apiStart) {
			data.StartAddress = types.StringValue(current)
		} else {
			data.StartAddress = types.StringValue(apiStart)
		}
	} else {
		data.StartAddress = types.StringValue(apiStart)
	}

	apiEnd := ipRange.EndAddress
	if !data.EndAddress.IsNull() && !data.EndAddress.IsUnknown() {
		current := data.EndAddress.ValueString()
		if utils.NormalizeIPAddress(current) == utils.NormalizeIPAddress(apiEnd) {
			data.EndAddress = types.StringValue(current)
		} else {
			data.EndAddress = types.StringValue(apiEnd)
		}
	} else {
		data.EndAddress = types.StringValue(apiEnd)
	}
	data.Size = types.Int64Value(int64(ipRange.Size))

	// VRF - preserve user input if it matches
	if ipRange.Vrf.IsSet() && ipRange.Vrf.Get() != nil {
		vrfObj := ipRange.Vrf.Get()
		data.VRF = utils.PreserveOptionalReferenceFormat(data.VRF, true, vrfObj.Id, vrfObj.Name, "")
	} else {
		data.VRF = types.StringNull()
	}

	// Tenant - preserve user input if it matches
	if ipRange.Tenant.IsSet() && ipRange.Tenant.Get() != nil {
		tenantObj := ipRange.Tenant.Get()
		data.Tenant = utils.PreserveOptionalReferenceFormat(data.Tenant, true, tenantObj.Id, tenantObj.Name, tenantObj.Slug)
	} else {
		data.Tenant = types.StringNull()
	}

	// Status
	if ipRange.Status != nil {
		data.Status = types.StringValue(string(ipRange.Status.GetValue()))
	} else {
		data.Status = types.StringNull()
	}

	// Role - preserve user input if it matches
	if ipRange.Role.IsSet() && ipRange.Role.Get() != nil {
		roleObj := ipRange.Role.Get()
		data.Role = utils.PreserveOptionalReferenceFormat(data.Role, true, roleObj.Id, roleObj.Name, roleObj.Slug)
	} else {
		data.Role = types.StringNull()
	}

	// Description
	if ipRange.Description != nil && *ipRange.Description != "" {
		data.Description = types.StringValue(*ipRange.Description)
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if ipRange.Comments != nil && *ipRange.Comments != "" {
		data.Comments = types.StringValue(*ipRange.Comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Mark Utilized
	if ipRange.MarkUtilized != nil {
		data.MarkUtilized = types.BoolValue(*ipRange.MarkUtilized)
	} else {
		data.MarkUtilized = types.BoolValue(false)
	}

	// Handle tags with filter-to-owned pattern
	planTags := data.Tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, len(ipRange.Tags) > 0, ipRange.Tags, planTags)
	if diags.HasError() {
		return
	}

	// Custom Fields - filter to owned fields only
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, ipRange.CustomFields, diags)
}
