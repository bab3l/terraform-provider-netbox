// Package resources contains Terraform resource implementations for the Netbox provider.

package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"sort"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &InterfaceResource{}
	_ resource.ResourceWithImportState = &InterfaceResource{}
	_ resource.ResourceWithIdentity    = &InterfaceResource{}

	_ resource.ResourceWithValidateConfig = &InterfaceResource{}
)

func NewInterfaceResource() resource.Resource {
	return &InterfaceResource{}
}

// InterfaceResource defines the resource implementation.
type InterfaceResource struct {
	ownedResource
}

// InterfaceResourceModel describes the resource data model.
type InterfaceResourceModel struct {
	ID            types.String `tfsdk:"id"`
	Device        types.String `tfsdk:"device"`
	Name          types.String `tfsdk:"name"`
	Label         types.String `tfsdk:"label"`
	Type          types.String `tfsdk:"type"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	Parent        types.String `tfsdk:"parent"`
	Bridge        types.String `tfsdk:"bridge"`
	Lag           types.String `tfsdk:"lag"`
	Mtu           types.Int64  `tfsdk:"mtu"`
	MacAddress    types.String `tfsdk:"mac_address"`
	Speed         types.Int64  `tfsdk:"speed"`
	Duplex        types.String `tfsdk:"duplex"`
	Wwn           types.String `tfsdk:"wwn"`
	MgmtOnly      types.Bool   `tfsdk:"mgmt_only"`
	Description   types.String `tfsdk:"description"`
	Mode          types.String `tfsdk:"mode"`
	UntaggedVLAN  types.String `tfsdk:"untagged_vlan"`
	TaggedVLANs   types.Set    `tfsdk:"tagged_vlans"`
	MarkConnected types.Bool   `tfsdk:"mark_connected"`
	Tags          types.Set    `tfsdk:"tags"`
	CustomFields  types.Set    `tfsdk:"custom_fields"`

	PrimaryMacAddress types.String `tfsdk:"primary_mac_address"`

	VLANTranslationPolicy types.String `tfsdk:"vlan_translation_policy"`
	OwnerModel
}

func (r *InterfaceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_interface"
}

func (r *InterfaceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an interface on a device in Netbox. Interfaces represent physical or virtual network interfaces on devices, including Ethernet ports, LAG interfaces, virtual interfaces, and more.",
		Attributes: map[string]schema.Attribute{
			"id":     nbschema.IDAttribute("interface"),
			"device": nbschema.RequiredReferenceAttributeWithDiffSuppress("device", "ID or name of the device this interface belongs to. Required."),
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the interface (e.g., 'eth0', 'GigabitEthernet0/0'). Required.",
				Required:            true,
				Validators: []validator.String{
					stringvalidator.LengthBetween(1, 64),
				},
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label on the interface.",
				Optional:            true,
				Validators: []validator.String{
					stringvalidator.LengthAtMost(64),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Type of interface. Common values: `virtual`, `bridge`, `lag`, `1000base-t`, `10gbase-t`, `10gbase-x-sfpp`, `25gbase-x-sfp28`, `40gbase-x-qsfpp`, `100gbase-x-qsfp28`. Required.",
				Required:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the interface is enabled. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
			},
			"parent": nbschema.ReferenceAttributeWithDiffSuppress("parent interface", "ID of the parent interface (for sub-interfaces)."),
			"bridge": nbschema.ReferenceAttributeWithDiffSuppress("bridge interface", "ID of the bridge interface this interface belongs to."),
			"lag":    nbschema.ReferenceAttributeWithDiffSuppress("LAG interface", "ID of the LAG (Link Aggregation Group) this interface is a member of."),
			"mtu": schema.Int64Attribute{
				MarkdownDescription: "Maximum transmission unit (MTU) size. Common values: 1500 (Ethernet), 9000 (Jumbo frames).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(1, 65536),
				},
			},
			"speed": schema.Int64Attribute{
				MarkdownDescription: "Interface speed in Kbps (e.g., 1000000 for 1Gbps, 10000000 for 10Gbps).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.AtLeast(0),
				},
			},
			"duplex": schema.StringAttribute{
				MarkdownDescription: "Duplex mode. Valid values: " + choices.List(netbox.AllowedInterfaceDuplexValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedInterfaceDuplexValueEnumValues, ""),
				},
			},
			"wwn": schema.StringAttribute{
				MarkdownDescription: "World Wide Name (WWN) for Fibre Channel interfaces.",
				Optional:            true,
			},
			"mgmt_only": schema.BoolAttribute{
				MarkdownDescription: "This interface is used only for out-of-band management.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
			"mode": schema.StringAttribute{
				MarkdownDescription: "802.1Q mode. Valid values: " + choices.List(netbox.AllowedInterfaceModeValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedInterfaceModeValueEnumValues, ""),
				},
			},
			"untagged_vlan": nbschema.ReferenceAttributeWithDiffSuppress(
				"vlan",
				"The name or ID of the untagged VLAN (for access or tagged mode).",
			),
			"tagged_vlans": schema.SetAttribute{
				MarkdownDescription: "Set of VLAN names or IDs to tag on this interface. Can only be set when mode is `tagged` or `tagged-all`.",
				Optional:            true,
				ElementType:         types.StringType,
			},
			"mark_connected": schema.BoolAttribute{
				MarkdownDescription: "Treat as if a cable is connected, even if no cable is attached.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
			},
		},
	}

	addInterfaceMACAddressAttributes(resp.Schema.Attributes, "netbox_interface")
	resp.Schema.Attributes["vlan_translation_policy"] = vlanTranslationPolicyAttribute()

	// Add description attribute
	maps.Copy(resp.Schema.Attributes, nbschema.DescriptionOnlyAttributes("interface"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *InterfaceResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// ValidateConfig rejects configurations that still set mac_address.
func (r *InterfaceResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	validateMACAddressNotConfigured(ctx, req.Config, "netbox_interface", macAddressObjectTypeInterface, &resp.Diagnostics)
}

// Configure adds the provider configured client to the resource.
func (r *InterfaceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create creates a new interface in Netbox.
func (r *InterfaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data InterfaceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	validateInterfaceModeAndTaggedVLANs(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Lookup the device
	deviceRef, diags := netboxlookup.LookupDevice(ctx, r.client, data.Device.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the interface request
	interfaceType := netbox.InterfaceTypeValue(data.Type.ValueString())
	interfaceReq := netbox.NewWritableInterfaceRequest(*deviceRef, data.Name.ValueString(), interfaceType)

	// Set optional fields
	r.setOptionalFields(ctx, interfaceReq, &data, &resp.Diagnostics)
	setVLANTranslationPolicy(ctx, r.client, interfaceReq, data.VLANTranslationPolicy, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply tags and custom fields separately (filter-to-owned pattern)
	utils.ApplyTagsFromSlugs(ctx, r.client, interfaceReq, data.Tags, &resp.Diagnostics)
	utils.ApplyCustomFields(ctx, interfaceReq, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &interfaceReq.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating interface", map[string]interface{}{
		"device": data.Device.ValueString(),
		"name":   data.Name.ValueString(),
		"type":   data.Type.ValueString(),
	})
	iface, httpResp, err := r.client.DcimAPI.DcimInterfacesCreate(ctx).WritableInterfaceRequest(*interfaceReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating interface",
			utils.FormatAPIError("create interface", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create interface", httpResp, http.StatusCreated) {
		return
	}

	// Map response to state
	r.mapInterfaceToState(ctx, iface, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	vlanTranslationPolicyManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	tflog.Debug(ctx, "Created interface", map[string]interface{}{
		"id":   iface.GetId(),
		"name": iface.GetName(),
	})
	data.ownerApplied(ctx, iface.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *InterfaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data InterfaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	interfaceID := utils.ParseIDFromString(data.ID.ValueString())
	if interfaceID == 0 {
		resp.Diagnostics.AddError("Invalid Interface ID", "Interface ID must be a number.")
		return
	}
	tflog.Debug(ctx, "Reading interface", map[string]interface{}{
		"id": interfaceID,
	})
	iface, httpResp, err := r.client.DcimAPI.DcimInterfacesRetrieve(ctx, interfaceID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Interface not found, removing from state", map[string]interface{}{
				"id": interfaceID,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading interface",
			utils.FormatAPIError("read interface", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read interface", httpResp, http.StatusOK) {
		return
	}

	// Preserve original custom_fields state (null vs empty set distinction)
	originalCustomFields := data.CustomFields
	originalVLANTranslationPolicy := data.VLANTranslationPolicy

	// Map response to state
	r.mapInterfaceToState(ctx, iface, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Restore original custom_fields if it was null/empty and API returned none
	if !utils.IsSet(originalCustomFields) && !utils.IsSet(data.CustomFields) {
		data.CustomFields = originalCustomFields
	}
	vlanTranslationPolicyManaged.recordRead(ctx, originalVLANTranslationPolicy, data.VLANTranslationPolicy, resp.Private, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	data.ownerRead(ctx, iface.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates an existing interface in Netbox.
func (r *InterfaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, data InterfaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	validateInterfaceModeAndTaggedVLANs(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	interfaceID := utils.ParseIDFromString(data.ID.ValueString())
	if interfaceID == 0 {
		resp.Diagnostics.AddError("Invalid Interface ID", "Interface ID must be a number.")
		return
	}

	// Lookup the device
	deviceRef, diags := netboxlookup.LookupDevice(ctx, r.client, data.Device.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Create the interface request
	interfaceType := netbox.InterfaceTypeValue(data.Type.ValueString())
	interfaceReq := netbox.NewWritableInterfaceRequest(*deviceRef, data.Name.ValueString(), interfaceType)

	// Set optional fields
	r.setOptionalFields(ctx, interfaceReq, &data, &resp.Diagnostics)
	setVLANTranslationPolicy(ctx, r.client, interfaceReq, data.VLANTranslationPolicy, state.VLANTranslationPolicy, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply tags and custom fields using merge-aware logic
	if utils.IsSet(data.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, interfaceReq, data.Tags, &resp.Diagnostics)
	} else if utils.IsSet(state.Tags) {
		utils.ApplyTagsFromSlugs(ctx, r.client, interfaceReq, state.Tags, &resp.Diagnostics)
	}
	utils.ApplyCustomFieldsWithMerge(ctx, interfaceReq, data.CustomFields, state.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &interfaceReq.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating interface", map[string]interface{}{
		"id":   interfaceID,
		"name": data.Name.ValueString(),
	})
	iface, httpResp, err := r.client.DcimAPI.DcimInterfacesUpdate(ctx, interfaceID).WritableInterfaceRequest(*interfaceReq).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating interface",
			utils.FormatAPIError("update interface", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update interface", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	r.mapInterfaceToState(ctx, iface, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	vlanTranslationPolicyManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	tflog.Debug(ctx, "Updated interface", map[string]interface{}{
		"id":   iface.GetId(),
		"name": iface.GetName(),
	})
	data.ownerApplied(ctx, iface.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete removes an interface from Netbox.
func (r *InterfaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data InterfaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	interfaceID := utils.ParseIDFromString(data.ID.ValueString())
	if interfaceID == 0 {
		resp.Diagnostics.AddError("Invalid Interface ID", "Interface ID must be a number.")
		return
	}
	tflog.Debug(ctx, "Deleting interface", map[string]interface{}{
		"id": interfaceID,
	})
	httpResp, err := r.client.DcimAPI.DcimInterfacesDestroy(ctx, interfaceID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Interface already deleted", map[string]interface{}{
				"id": interfaceID,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting interface",
			utils.FormatAPIError("delete interface", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete interface", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted interface", map[string]interface{}{
		"id": interfaceID,
	})
}

// ImportState imports an existing interface into Terraform state.
func (r *InterfaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		interfaceID := utils.ParseIDFromString(parsed.ID)
		if interfaceID == 0 {
			resp.Diagnostics.AddError("Invalid Interface ID", "Interface ID must be a number.")
			return
		}
		iface, httpResp, err := r.client.DcimAPI.DcimInterfacesRetrieve(ctx, interfaceID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing interface",
				utils.FormatAPIError("read interface", err, httpResp),
			)
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import interface", httpResp, http.StatusOK) {
			return
		}

		var data InterfaceResourceModel
		device := iface.GetDevice()
		data.Device = types.StringValue(fmt.Sprintf("%d", (&device).GetId()))
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, iface.HasTags(), iface.GetTags(), data.Tags)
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

		r.mapInterfaceToState(ctx, iface, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		data.VLANTranslationPolicy = types.StringNull() // Read adds it, and records that Terraform didn't set it.
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, iface.GetCustomFields(), &resp.Diagnostics)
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

	importObject(ctx, "interface", func(ctx context.Context, id int64) (*netbox.Interface, *http.Response, error) {
		return r.client.DcimAPI.DcimInterfacesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// setOptionalFields sets optional fields on the interface request.
func (r *InterfaceResource) setOptionalFields(ctx context.Context, interfaceReq *netbox.WritableInterfaceRequest, data *InterfaceResourceModel, diags *diag.Diagnostics) {
	// Label
	if !data.Label.IsNull() && !data.Label.IsUnknown() {
		label := data.Label.ValueString()
		interfaceReq.Label = &label
	} else if data.Label.IsNull() {
		interfaceReq.SetLabel("")
	}

	// Enabled
	if !data.Enabled.IsNull() && !data.Enabled.IsUnknown() {
		enabled := data.Enabled.ValueBool()
		interfaceReq.Enabled = &enabled
	}

	// Parent interface (WritableInterfaceRequest takes the ID)
	if !data.Parent.IsNull() && !data.Parent.IsUnknown() {
		parentID := utils.ParseIDFromString(data.Parent.ValueString())
		if parentID != 0 {
			interfaceReq.Parent = *netbox.NewNullableInt64(&parentID)
		} else {
			diags.AddError("Invalid Parent ID", fmt.Sprintf("Parent must be an interface ID, got: %q", data.Parent.ValueString()))
		}
	} else if data.Parent.IsNull() {
		interfaceReq.SetParentNil()
	}

	// Bridge interface (WritableInterfaceRequest takes the ID)
	if !data.Bridge.IsNull() && !data.Bridge.IsUnknown() {
		bridgeID := utils.ParseIDFromString(data.Bridge.ValueString())
		if bridgeID != 0 {
			interfaceReq.Bridge = *netbox.NewNullableInt64(&bridgeID)
		} else {
			diags.AddError("Invalid Bridge ID", fmt.Sprintf("Bridge must be an interface ID, got: %q", data.Bridge.ValueString()))
		}
	} else if data.Bridge.IsNull() {
		interfaceReq.SetBridgeNil()
	}

	// LAG interface (WritableInterfaceRequest takes the ID)
	if !data.Lag.IsNull() && !data.Lag.IsUnknown() {
		lagID := utils.ParseIDFromString(data.Lag.ValueString())
		if lagID != 0 {
			interfaceReq.Lag = *netbox.NewNullableInt64(&lagID)
		} else {
			diags.AddError("Invalid LAG ID", fmt.Sprintf("LAG must be an interface ID, got: %q", data.Lag.ValueString()))
		}
	} else if data.Lag.IsNull() {
		interfaceReq.SetLagNil()
	}

	// MTU
	if !data.Mtu.IsNull() && !data.Mtu.IsUnknown() {
		mtu, err := utils.SafeInt32FromValue(data.Mtu)
		if err != nil {
			diags.AddError("Invalid value", fmt.Sprintf("Mtu value overflow: %s", err))
			return
		}
		interfaceReq.Mtu = *netbox.NewNullableInt32(&mtu)
	} else if data.Mtu.IsNull() {
		interfaceReq.Mtu.Set(nil)
	}

	// Speed
	if !data.Speed.IsNull() && !data.Speed.IsUnknown() {
		interfaceReq.SetSpeed(data.Speed.ValueInt64())
	} else if data.Speed.IsNull() {
		interfaceReq.Speed.Set(nil)
	}

	// Duplex
	if !data.Duplex.IsNull() && !data.Duplex.IsUnknown() && data.Duplex.ValueString() != "" {
		duplex := netbox.InterfaceDuplexValue(data.Duplex.ValueString())
		interfaceReq.Duplex = *netbox.NewNullableInterfaceDuplexValue(&duplex)
	} else if data.Duplex.IsNull() {
		interfaceReq.Duplex.Set(nil)
	}

	// WWN
	if !data.Wwn.IsNull() && !data.Wwn.IsUnknown() {
		wwn := data.Wwn.ValueString()
		interfaceReq.Wwn = *netbox.NewNullableString(&wwn)
	} else if data.Wwn.IsNull() {
		interfaceReq.SetWwnNil()
	}

	// MgmtOnly
	if !data.MgmtOnly.IsNull() && !data.MgmtOnly.IsUnknown() {
		mgmtOnly := data.MgmtOnly.ValueBool()
		interfaceReq.MgmtOnly = &mgmtOnly
	}

	// Description
	if !data.Description.IsNull() && !data.Description.IsUnknown() {
		desc := data.Description.ValueString()
		interfaceReq.Description = &desc
	} else if data.Description.IsNull() {
		interfaceReq.SetDescription("")
	}

	// Mode (WritableInterfaceRequest uses PatchedWritableInterfaceRequestMode)
	if !data.Mode.IsNull() && !data.Mode.IsUnknown() && data.Mode.ValueString() != "" {
		mode := netbox.InterfaceModeValue(data.Mode.ValueString())
		interfaceReq.Mode = *netbox.NewNullableInterfaceModeValue(&mode)
	} else if data.Mode.IsNull() {
		// Use AdditionalProperties to send null because of omitempty in the generated client
		if interfaceReq.AdditionalProperties == nil {
			interfaceReq.AdditionalProperties = make(map[string]interface{})
		}
		interfaceReq.AdditionalProperties["mode"] = nil
	}

	// Untagged VLAN
	if !data.UntaggedVLAN.IsNull() && !data.UntaggedVLAN.IsUnknown() {
		vlan, vlanDiags := netboxlookup.LookupVLAN(ctx, r.client, data.UntaggedVLAN.ValueString())
		diags.Append(vlanDiags...)
		if diags.HasError() {
			return
		}
		interfaceReq.SetUntaggedVlan(*vlan)
	} else if data.UntaggedVLAN.IsNull() {
		interfaceReq.SetUntaggedVlanNil()
	}

	// Tagged VLANs
	if !data.TaggedVLANs.IsNull() && !data.TaggedVLANs.IsUnknown() {
		vlanIDs, vlanDiags := r.resolveInterfaceTaggedVLANIDs(ctx, data.TaggedVLANs)
		diags.Append(vlanDiags...)
		if diags.HasError() {
			return
		}
		interfaceReq.TaggedVlans = vlanIDs
	} else if data.TaggedVLANs.IsNull() {
		interfaceReq.TaggedVlans = []int64{}
	}

	// MarkConnected
	if !data.MarkConnected.IsNull() && !data.MarkConnected.IsUnknown() {
		markConnected := data.MarkConnected.ValueBool()
		interfaceReq.MarkConnected = &markConnected
	}
}

// mapInterfaceToState maps a Netbox Interface to the Terraform state model.
func (r *InterfaceResource) mapInterfaceToState(ctx context.Context, iface *netbox.Interface, data *InterfaceResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", iface.GetId()))
	data.Name = types.StringValue(iface.GetName())

	// Device
	device := iface.GetDevice()
	data.Device = utils.UpdateReferenceAttribute(data.Device, device.GetName(), "", device.GetId())

	// Type
	ifaceType := iface.GetType()
	if value, ok := ifaceType.GetValueOk(); ok && value != nil {
		data.Type = types.StringValue(string(*value))
	}

	// Label
	if label, ok := iface.GetLabelOk(); ok && label != nil && *label != "" {
		data.Label = types.StringValue(*label)
	} else {
		data.Label = types.StringNull()
	}

	// Enabled - always set value since it's computed (defaults to true)
	if enabled, ok := iface.GetEnabledOk(); ok && enabled != nil {
		data.Enabled = types.BoolValue(*enabled)
	} else {
		// Set default value for computed field
		data.Enabled = types.BoolValue(true)
	}

	// Parent
	if iface.HasParent() {
		parent := iface.GetParent()
		if parent.GetId() != 0 {
			data.Parent = utils.UpdateReferenceAttribute(data.Parent, parent.GetName(), "", parent.GetId())
		} else {
			data.Parent = types.StringNull()
		}
	} else {
		data.Parent = types.StringNull()
	}

	// Bridge
	if iface.HasBridge() {
		bridge := iface.GetBridge()
		if bridge.GetId() != 0 {
			data.Bridge = utils.UpdateReferenceAttribute(data.Bridge, bridge.GetName(), "", bridge.GetId())
		} else {
			data.Bridge = types.StringNull()
		}
	} else {
		data.Bridge = types.StringNull()
	}

	// LAG
	if iface.HasLag() {
		lag := iface.GetLag()
		if lag.GetId() != 0 {
			data.Lag = utils.UpdateReferenceAttribute(data.Lag, lag.GetName(), "", lag.GetId())
		} else {
			data.Lag = types.StringNull()
		}
	} else {
		data.Lag = types.StringNull()
	}

	// MTU
	if mtu, ok := iface.GetMtuOk(); ok && mtu != nil {
		data.Mtu = types.Int64Value(int64(*mtu))
	} else {
		data.Mtu = types.Int64Null()
	}

	// MAC addresses
	data.MacAddress, data.PrimaryMacAddress = interfaceMACAddressState(iface.MacAddress.Get(), iface.PrimaryMacAddress.Get())

	// Speed
	if speed, ok := iface.GetSpeedOk(); ok && speed != nil {
		data.Speed = types.Int64Value(*speed)
	} else {
		data.Speed = types.Int64Null()
	}

	// Duplex
	if iface.HasDuplex() {
		duplex := iface.GetDuplex()
		if value, ok := duplex.GetValueOk(); ok && value != nil {
			data.Duplex = types.StringValue(string(*value))
		} else {
			data.Duplex = types.StringNull()
		}
	} else {
		data.Duplex = types.StringNull()
	}

	// WWN
	if wwn, ok := iface.GetWwnOk(); ok && wwn != nil && *wwn != "" {
		data.Wwn = types.StringValue(*wwn)
	} else {
		data.Wwn = types.StringNull()
	}

	// MgmtOnly
	if mgmtOnly, ok := iface.GetMgmtOnlyOk(); ok && mgmtOnly != nil {
		data.MgmtOnly = types.BoolValue(*mgmtOnly)
	} else {
		data.MgmtOnly = types.BoolValue(false)
	}

	// Description
	if desc, ok := iface.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Mode
	if iface.HasMode() {
		mode := iface.GetMode()
		if value, ok := mode.GetValueOk(); ok && value != nil {
			data.Mode = types.StringValue(string(*value))
		} else {
			data.Mode = types.StringNull()
		}
	} else {
		data.Mode = types.StringNull()
	}

	// Untagged VLAN
	if iface.UntaggedVlan.IsSet() && iface.UntaggedVlan.Get() != nil {
		vlan := iface.UntaggedVlan.Get()
		data.UntaggedVLAN = utils.UpdateReferenceAttribute(data.UntaggedVLAN, vlan.GetName(), "", vlan.GetId())
	} else {
		data.UntaggedVLAN = types.StringNull()
	}

	data.VLANTranslationPolicy = vlanTranslationPolicyFromAPI(iface.VlanTranslationPolicy.Get(), data.VLANTranslationPolicy)

	// Tagged VLANs
	data.TaggedVLANs = updateInterfaceTaggedVLANs(ctx, data.TaggedVLANs, iface.GetTaggedVlans(), diags)

	// MarkConnected
	if markConnected, ok := iface.GetMarkConnectedOk(); ok && markConnected != nil {
		data.MarkConnected = types.BoolValue(*markConnected)
	} else {
		data.MarkConnected = types.BoolValue(false)
	}

	// Tags with filter-to-owned pattern
	planTags := data.Tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, iface.HasTags(), iface.GetTags(), planTags)

	// Custom Fields
	if iface.HasCustomFields() {
		data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, iface.GetCustomFields(), diags)
	} else {
		data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
	}
}

func validateInterfaceModeAndTaggedVLANs(ctx context.Context, data *InterfaceResourceModel, diags *diag.Diagnostics) {
	if data.TaggedVLANs.IsNull() || data.TaggedVLANs.IsUnknown() {
		return
	}

	var vlanRefs []string
	if setDiags := data.TaggedVLANs.ElementsAs(ctx, &vlanRefs, false); setDiags.HasError() {
		diags.Append(setDiags...)
		return
	}
	if len(vlanRefs) == 0 {
		return
	}

	mode := ""
	if !data.Mode.IsNull() && !data.Mode.IsUnknown() {
		mode = data.Mode.ValueString()
	}

	if mode != "tagged" && mode != "tagged-all" {
		diags.AddError(
			"Invalid tagged_vlans configuration",
			"tagged_vlans can only be set when mode is \"tagged\" or \"tagged-all\".",
		)
	}
}

func (r *InterfaceResource) resolveInterfaceTaggedVLANIDs(ctx context.Context, taggedVlans types.Set) ([]int64, diag.Diagnostics) {
	var vlanRefs []string
	var diags diag.Diagnostics
	if setDiags := taggedVlans.ElementsAs(ctx, &vlanRefs, false); setDiags.HasError() {
		diags.Append(setDiags...)
		return nil, diags
	}

	ids := make([]int64, 0, len(vlanRefs))
	for _, vlanRef := range vlanRefs {
		id, vlanDiags := netboxlookup.GenericLookupID(ctx, vlanRef, netboxlookup.VLANLookupConfig(r.client), func(v *netbox.VLAN) int64 {
			return v.GetId()
		})
		diags.Append(vlanDiags...)
		if diags.HasError() {
			return nil, diags
		}
		ids = append(ids, id)
	}

	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids, diags
}

func updateInterfaceTaggedVLANs(ctx context.Context, current types.Set, vlans []netbox.BriefVLAN, diags *diag.Diagnostics) types.Set {
	existing := map[string]struct{}{}
	if !current.IsNull() && !current.IsUnknown() {
		var currentValues []string
		diags.Append(current.ElementsAs(ctx, &currentValues, false)...)
		for _, value := range currentValues {
			existing[value] = struct{}{}
		}
	}

	if len(vlans) == 0 {
		if !current.IsNull() && !current.IsUnknown() && len(current.Elements()) == 0 {
			return types.SetValueMust(types.StringType, []attr.Value{})
		}
		return types.SetNull(types.StringType)
	}

	values := make([]string, 0, len(vlans))
	for _, vlan := range vlans {
		idValue := fmt.Sprintf("%d", vlan.GetId())
		nameValue := vlan.GetName()
		value := idValue
		if _, ok := existing[nameValue]; ok {
			value = nameValue
		}
		values = append(values, value)
	}

	sort.Strings(values)
	setValue, setDiags := types.SetValueFrom(ctx, types.StringType, values)
	diags.Append(setDiags...)
	return setValue
}
