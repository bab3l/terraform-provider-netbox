// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &IPAddressResource{}
	_ resource.ResourceWithConfigure   = &IPAddressResource{}
	_ resource.ResourceWithImportState = &IPAddressResource{}
	_ resource.ResourceWithIdentity    = &IPAddressResource{}
)

// NewIPAddressResource returns a new IP Address resource.
func NewIPAddressResource() resource.Resource {
	return &IPAddressResource{}
}

// IPAddressResource defines the resource implementation.
type IPAddressResource struct {
	ownedResource
	// create sends the request that creates the IP address. If nil, that is a POST to
	// the collection of IP addresses; the resource that allocates IP addresses sets another.
	create func(context.Context, netbox.WritableIPAddressRequest) (*netbox.IPAddress, *http.Response, error)
}

// IPAddressResourceModel describes the resource data model.
type IPAddressResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	Address            types.String `tfsdk:"address"`
	VRF                types.String `tfsdk:"vrf"`
	Tenant             types.String `tfsdk:"tenant"`
	Status             types.String `tfsdk:"status"`
	Role               types.String `tfsdk:"role"`
	AssignedObjectType types.String `tfsdk:"assigned_object_type"`
	AssignedObjectID   types.Int64  `tfsdk:"assigned_object_id"`
	NatInside          types.String `tfsdk:"nat_inside"`
	DNSName            types.String `tfsdk:"dns_name"`
	Description        types.String `tfsdk:"description"`
	Comments           types.String `tfsdk:"comments"`
	Tags               types.Set    `tfsdk:"tags"`
	CustomFields       types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *IPAddressResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ip_address"
}

// Schema defines the schema for the resource.
func (r *IPAddressResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an IP address in Netbox.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the IP address.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"address": nbschema.IPAddressWithPrefixAttribute("The IP address with prefix length (e.g., 192.168.1.1/24)."),
			"vrf":     nbschema.ReferenceAttributeWithDiffSuppress("VRF", "ID or name of the VRF this IP address is assigned to."),
			"tenant":  nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant this IP address is assigned to."),
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the IP address. Valid values are: " + choices.ExtensibleList(netbox.AllowedIPAddressStatusValueEnumValues) + ". Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"role": schema.StringAttribute{
				MarkdownDescription: "The role of the IP address. Valid values are: " + choices.List(netbox.AllowedIPAddressRoleValueEnumValues) + ".",
				Optional:            true,
			},
			"assigned_object_type": schema.StringAttribute{
				MarkdownDescription: "The content type of the assigned object (e.g., `dcim.interface`, `virtualization.vminterface`).",
				Optional:            true,
			},
			"assigned_object_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the assigned object (interface or VM interface).",
				Optional:            true,
			},
			"nat_inside": schema.StringAttribute{
				MarkdownDescription: "ID or address of the inside IP address for NAT (the IP for which this address is the outside IP).",
				Optional:            true,
			},
			"dns_name": schema.StringAttribute{
				MarkdownDescription: "Hostname or FQDN (not case-sensitive).",
				Optional:            true,
			},
		},
	}

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("IP address"))

	// Add tags and custom_fields attributes
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *IPAddressResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *IPAddressResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (r *IPAddressResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data IPAddressResourceModel

	// Read Terraform plan data into the model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the IP address request
	ipRequest := netbox.NewWritableIPAddressRequest(data.Address.ValueString())

	// Store plan values for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	// Set optional fields (pass nil for state since this is Create)
	r.setOptionalFields(ctx, ipRequest, &data, nil, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &ipRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Debug: log the full request
	reqJSON, _ := json.Marshal(ipRequest)
	tflog.Debug(ctx, "Creating IP address - request body", map[string]interface{}{
		"address": data.Address.ValueString(),
		"request": string(reqJSON),
	})

	// Create the IP address
	create := r.create
	if create == nil {
		create = func(ctx context.Context, request netbox.WritableIPAddressRequest) (*netbox.IPAddress, *http.Response, error) {
			return r.client.IpamAPI.IpamIpAddressesCreate(ctx).WritableIPAddressRequest(request).Execute()
		}
	}
	ipAddress, httpResp, err := create(ctx, *ipRequest)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating IP address",
			utils.FormatAPIError("create IP address", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create IP address", httpResp, http.StatusCreated) {
		return
	}

	// Map response to model
	r.mapIPAddressToState(ipAddress, &data)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, ipAddress.HasTags(), ipAddress.GetTags(), planTags)

	// Apply filter-to-owned pattern for custom fields
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, ipAddress.CustomFields, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Created IP address", map[string]interface{}{
		"id":      data.ID.ValueString(),
		"address": data.Address.ValueString(),
	})

	data.ownerApplied(ctx, ipAddress.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *IPAddressResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data IPAddressResourceModel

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
	tflog.Debug(ctx, "Reading IP address", map[string]interface{}{
		"id": id,
	})

	// Get the IP address from Netbox
	ipAddress, httpResp, err := r.client.IpamAPI.IpamIpAddressesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading IP address",
			utils.FormatAPIError(fmt.Sprintf("read IP address ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read IP address", httpResp, http.StatusOK) {
		return
	}

	// Save original tags/custom_fields state before mapping
	originalTags := data.Tags
	originalCustomFields := data.CustomFields

	// Map response to model
	r.mapIPAddressToState(ipAddress, &data)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, ipAddress.HasTags(), ipAddress.GetTags(), originalTags)

	// Apply filter-to-owned pattern for custom fields
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, originalCustomFields, ipAddress.CustomFields, &resp.Diagnostics)

	// Preserve original custom_fields state if it was null or empty
	// This prevents unmanaged/cleared fields from reappearing in state
	if originalCustomFields.IsNull() || (utils.IsSet(originalCustomFields) && len(originalCustomFields.Elements()) == 0) {
		data.CustomFields = originalCustomFields
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	tflog.Debug(ctx, "Read IP address", map[string]interface{}{
		"id":      data.ID.ValueString(),
		"address": data.Address.ValueString(),
	})

	data.ownerRead(ctx, ipAddress.Owner, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *IPAddressResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan IPAddressResourceModel

	// Read Terraform state and plan data into the models
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid ID",
			fmt.Sprintf("Unable to parse ID %q: %s", plan.ID.ValueString(), err.Error()),
		)
		return
	}

	// Create the IP address request
	ipRequest := netbox.NewWritableIPAddressRequest(plan.Address.ValueString())

	// Set optional fields (including merge-aware custom fields)
	r.setOptionalFields(ctx, ipRequest, &plan, &state, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &ipRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating IP address", map[string]interface{}{
		"id":      id,
		"address": plan.Address.ValueString(),
	})

	// Update the IP address
	ipAddress, httpResp, err := r.client.IpamAPI.IpamIpAddressesUpdate(ctx, id).WritableIPAddressRequest(*ipRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating IP address",
			utils.FormatAPIError(fmt.Sprintf("update IP address ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update IP address", httpResp, http.StatusOK) {
		return
	}

	// Map response to model
	r.mapIPAddressToState(ipAddress, &plan)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, ipAddress.HasTags(), ipAddress.GetTags(), plan.Tags)

	// Apply filter-to-owned pattern for custom fields
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, plan.CustomFields, ipAddress.CustomFields, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	tflog.Debug(ctx, "Updated IP address", map[string]interface{}{
		"id":      plan.ID.ValueString(),
		"address": plan.Address.ValueString(),
	})

	plan.ownerApplied(ctx, ipAddress.Owner, req.Config, resp.Private, &resp.Diagnostics)
	// Save updated data into Terraform state
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *IPAddressResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data IPAddressResourceModel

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
	tflog.Debug(ctx, "Deleting IP address", map[string]interface{}{
		"id": id,
	})

	// Delete the IP address
	httpResp, err := r.client.IpamAPI.IpamIpAddressesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		// Ignore 404 errors (resource already deleted)
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "IP address already deleted", map[string]interface{}{
				"id": id,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting IP address",
			utils.FormatAPIError(fmt.Sprintf("delete IP address ID %d", id), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete IP address", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted IP address", map[string]interface{}{
		"id": id,
	})
}

func (r *IPAddressResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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

		ipAddress, httpResp, err := r.client.IpamAPI.IpamIpAddressesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing IP address",
				utils.FormatAPIError(fmt.Sprintf("read IP address ID %d", id), err, httpResp),
			)
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import IP address", httpResp, http.StatusOK) {
			return
		}

		var data IPAddressResourceModel
		if ipAddress.Vrf.IsSet() && ipAddress.Vrf.Get() != nil {
			vrf := ipAddress.Vrf.Get()
			data.VRF = types.StringValue(fmt.Sprintf("%d", vrf.GetId()))
		}
		if ipAddress.Tenant.IsSet() && ipAddress.Tenant.Get() != nil {
			tenant := ipAddress.Tenant.Get()
			data.Tenant = types.StringValue(fmt.Sprintf("%d", tenant.GetId()))
		}
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(ipAddress.Tags) > 0, ipAddress.Tags, data.Tags)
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

		r.mapIPAddressToState(ipAddress, &data)
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, ipAddress.CustomFields, &resp.Diagnostics)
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

	importObject(ctx, "ip address", func(ctx context.Context, id int64) (*netbox.IPAddress, *http.Response, error) {
		return r.client.IpamAPI.IpamIpAddressesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the IP address request from the resource model.
func (r *IPAddressResource) setOptionalFields(ctx context.Context, ipRequest *netbox.WritableIPAddressRequest, plan *IPAddressResourceModel, state *IPAddressResourceModel, diags *diag.Diagnostics) {
	// VRF - only set if explicitly provided, don't set nil for omitted values on Create
	if utils.IsSet(plan.VRF) {
		vrf, vrfDiags := netboxlookup.LookupVRF(ctx, r.client, plan.VRF.ValueString())
		diags.Append(vrfDiags...)
		if diags.HasError() {
			return
		}
		ipRequest.Vrf = *netbox.NewNullableInt64(vrf)
	} else if plan.VRF.IsNull() && state != nil && utils.IsSet(state.VRF) {
		// Only set nil during Update to clear an existing value
		ipRequest.SetVrfNil()
	}

	// Tenant - only set if explicitly provided, don't set nil for omitted values on Create
	if utils.IsSet(plan.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, plan.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return
		}
		ipRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if plan.Tenant.IsNull() && state != nil && utils.IsSet(state.Tenant) {
		// Only set nil during Update to clear an existing value
		ipRequest.SetTenantNil()
	}

	// Status
	if utils.IsSet(plan.Status) {
		status := netbox.IPAddressStatusValue(plan.Status.ValueString())
		ipRequest.Status = &status
	}

	// Role
	if utils.IsSet(plan.Role) {
		role := netbox.IPAddressRoleValue(plan.Role.ValueString())
		ipRequest.Role = *netbox.NewNullableIPAddressRoleValue(&role)
	} else if plan.Role.IsNull() && state != nil && utils.IsSet(state.Role) {
		// Clear by setting to empty string
		emptyRole := netbox.IPAddressRoleValue("")
		ipRequest.Role = *netbox.NewNullableIPAddressRoleValue(&emptyRole)
	}

	// Assigned Object Type
	if utils.IsSet(plan.AssignedObjectType) {
		objType := plan.AssignedObjectType.ValueString()
		ipRequest.AssignedObjectType = *netbox.NewNullableString(&objType)
	} else if plan.AssignedObjectType.IsNull() && state != nil && utils.IsSet(state.AssignedObjectType) {
		// Clear by setting to nil
		ipRequest.SetAssignedObjectTypeNil()
	}

	// Assigned Object ID
	if utils.IsSet(plan.AssignedObjectID) {
		objID := plan.AssignedObjectID.ValueInt64()
		ipRequest.AssignedObjectId = *netbox.NewNullableInt64(&objID)
	} else if plan.AssignedObjectID.IsNull() && state != nil && utils.IsSet(state.AssignedObjectID) {
		// Clear by setting to nil
		ipRequest.SetAssignedObjectIdNil()
	}

	// NAT Inside
	if utils.IsSet(plan.NatInside) {
		natID, natDiags := netboxlookup.GenericLookupID(ctx, plan.NatInside.ValueString(), netboxlookup.IPAddressLookupConfig(r.client), func(ip *netbox.IPAddress) int64 {
			return ip.GetId()
		})
		diags.Append(natDiags...)
		if diags.HasError() {
			return
		}
		ipRequest.SetNatInside(natID)
	} else if plan.NatInside.IsNull() && state != nil && utils.IsSet(state.NatInside) {
		ipRequest.SetNatInsideNil()
	}

	// DNS Name
	if utils.IsSet(plan.DNSName) {
		dnsName := plan.DNSName.ValueString()
		ipRequest.DnsName = &dnsName
	} else if plan.DNSName.IsNull() && state != nil && utils.IsSet(state.DNSName) {
		// Clear by setting to empty string
		emptyDNS := ""
		ipRequest.DnsName = &emptyDNS
	}

	// Description
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		desc := plan.Description.ValueString()
		ipRequest.Description = &desc
	} else if plan.Description.IsNull() && state != nil && utils.IsSet(state.Description) {
		emptyDesc := ""
		ipRequest.Description = &emptyDesc
	}

	// Comments
	if !plan.Comments.IsNull() && !plan.Comments.IsUnknown() {
		comments := plan.Comments.ValueString()
		ipRequest.Comments = &comments
	} else if plan.Comments.IsNull() && state != nil && utils.IsSet(state.Comments) {
		emptyComments := ""
		ipRequest.Comments = &emptyComments
	}

	// Handle tags
	utils.ApplyTagsFromSlugs(ctx, r.client, ipRequest, plan.Tags, diags)
	if diags.HasError() {
		return
	}
	// Handle custom fields - use merge-aware helper if state exists (Update), otherwise regular (Create)
	if state != nil {
		utils.ApplyCustomFieldsWithMerge(ctx, ipRequest, plan.CustomFields, state.CustomFields, diags)
	} else {
		utils.ApplyCustomFields(ctx, ipRequest, plan.CustomFields, diags)
	}
}

// mapIPAddressToState maps a Netbox IPAddress to the Terraform state model.
func (r *IPAddressResource) mapIPAddressToState(ipAddress *netbox.IPAddress, data *IPAddressResourceModel) {
	data.ID = types.StringValue(fmt.Sprintf("%d", ipAddress.Id))

	// Address: preserve user formatting (especially for IPv6) when semantically equivalent.
	// NetBox canonicalizes IPv6 strings (e.g., removes leading zeros), but Terraform requires
	// required attributes to remain equal to the configured value after apply.
	apiAddress := ipAddress.Address
	if !data.Address.IsNull() && !data.Address.IsUnknown() {
		current := data.Address.ValueString()
		if utils.NormalizeIPAddress(current) == utils.NormalizeIPAddress(apiAddress) {
			// Keep user's original formatting
			data.Address = types.StringValue(current)
		} else {
			data.Address = types.StringValue(apiAddress)
		}
	} else {
		data.Address = types.StringValue(apiAddress)
	}

	// VRF
	if ipAddress.Vrf.IsSet() && ipAddress.Vrf.Get() != nil {
		vrfObj := ipAddress.Vrf.Get()
		data.VRF = utils.UpdateReferenceAttribute(data.VRF, vrfObj.Name, "", vrfObj.Id)
	} else {
		data.VRF = types.StringNull()
	}

	// Tenant
	if ipAddress.Tenant.IsSet() && ipAddress.Tenant.Get() != nil {
		tenantObj := ipAddress.Tenant.Get()
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenantObj.Name, tenantObj.Slug, tenantObj.Id)
	} else {
		data.Tenant = types.StringNull()
	}

	// Status
	if ipAddress.Status != nil {
		data.Status = types.StringValue(string(ipAddress.Status.GetValue()))
	} else {
		data.Status = types.StringNull()
	}

	// Role
	if ipAddress.Role != nil {
		data.Role = types.StringValue(string(ipAddress.Role.GetValue()))
	} else {
		data.Role = types.StringNull()
	}

	// Assigned Object Type
	if ipAddress.AssignedObjectType.IsSet() && ipAddress.AssignedObjectType.Get() != nil {
		data.AssignedObjectType = types.StringValue(*ipAddress.AssignedObjectType.Get())
	} else {
		data.AssignedObjectType = types.StringNull()
	}

	// Assigned Object ID
	if ipAddress.AssignedObjectId.IsSet() && ipAddress.AssignedObjectId.Get() != nil {
		data.AssignedObjectID = types.Int64Value(*ipAddress.AssignedObjectId.Get())
	} else {
		data.AssignedObjectID = types.Int64Null()
	}

	// NAT Inside
	if ipAddress.NatInside.IsSet() && ipAddress.NatInside.Get() != nil {
		nat := ipAddress.NatInside.Get()
		data.NatInside = types.StringValue(fmt.Sprintf("%d", nat.GetId()))
	} else {
		data.NatInside = types.StringNull()
	}

	// DNS Name
	if ipAddress.DnsName != nil && *ipAddress.DnsName != "" {
		data.DNSName = types.StringValue(*ipAddress.DnsName)
	} else {
		data.DNSName = types.StringNull()
	}

	// Description
	if ipAddress.Description != nil && *ipAddress.Description != "" {
		data.Description = types.StringValue(*ipAddress.Description)
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if ipAddress.Comments != nil && *ipAddress.Comments != "" {
		data.Comments = types.StringValue(*ipAddress.Comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Tags and custom fields are handled in Create/Read/Update methods using filter-to-owned pattern.
}
