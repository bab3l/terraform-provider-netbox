package datasources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ datasource.DataSource              = &MACAddressDataSource{}
	_ datasource.DataSourceWithConfigure = &MACAddressDataSource{}
)

const (
	macAddressObjectTypeInterface   = "dcim.interface"
	macAddressObjectTypeVMInterface = "virtualization.vminterface"
)

// NewMACAddressDataSource returns a new MAC address data source.
func NewMACAddressDataSource() datasource.DataSource {
	return &MACAddressDataSource{}
}

// MACAddressDataSource defines the data source implementation.
type MACAddressDataSource struct {
	client *netbox.APIClient
}

// MACAddressDataSourceModel describes the data source data model.
type MACAddressDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	MACAddress         types.String `tfsdk:"mac_address"`
	AssignedObjectType types.String `tfsdk:"assigned_object_type"`
	AssignedObjectID   types.Int64  `tfsdk:"assigned_object_id"`
	DisplayName        types.String `tfsdk:"display_name"`
	Description        types.String `tfsdk:"description"`
	Comments           types.String `tfsdk:"comments"`
	Tags               types.List   `tfsdk:"tags"`
	CustomFields       types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *MACAddressDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mac_address"
}

// Schema defines the schema for the data source.
func (d *MACAddressDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a MAC address in NetBox, by ID or by address. NetBox allows several MAC address objects with the same address; add the assigned object to pick one. Requires NetBox 4.2 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the MAC address. Either `id` or `mac_address` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("mac_address")),
				},
			},
			"mac_address": schema.StringAttribute{
				MarkdownDescription: "The MAC address, in the format `AA:BB:CC:DD:EE:FF` (not case-sensitive).",
				Optional:            true,
				Computed:            true,
				Validators:          []validator.String{validators.ValidMACAddress()},
			},
			"assigned_object_type": schema.StringAttribute{
				MarkdownDescription: "The type of the object the MAC address is assigned to (`dcim.interface` or `virtualization.vminterface`). Set it with `assigned_object_id` to narrow a search by `mac_address`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(macAddressObjectTypeInterface, macAddressObjectTypeVMInterface),
					stringvalidator.AlsoRequires(path.MatchRoot("assigned_object_id"), path.MatchRoot("mac_address")),
				},
			},
			"assigned_object_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the interface or VM interface the MAC address is assigned to. Set it with `assigned_object_type` to narrow a search by `mac_address`.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.Int64{
					int64validator.AlsoRequires(path.MatchRoot("assigned_object_type")),
				},
			},
			"display_name": nbschema.DSComputedStringAttribute("The display name of the MAC address."),
			"description":  nbschema.DSComputedStringAttribute("The description of the MAC address."),
			"comments":     nbschema.DSComputedStringAttribute("Comments for the MAC address."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The tags assigned to this MAC address.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *MACAddressDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.client = client
}

// Read refreshes the Terraform state with the latest data.
func (d *MACAddressDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data MACAddressDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	lookup := path.Root("mac_address")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	}
	if !netboxversion.Require(d.client, netboxversion.MACAddressObjects, lookup, &resp.Diagnostics) {
		return
	}

	mac := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", mac.GetId()))
	data.MACAddress = types.StringValue(mac.GetMacAddress())
	data.AssignedObjectType = types.StringPointerValue(mac.AssignedObjectType.Get())
	data.AssignedObjectID = types.Int64PointerValue(mac.AssignedObjectId.Get())
	data.DisplayName = types.StringValue(mac.GetDisplay())
	data.Description = utils.StringFromAPI(mac.HasDescription(), mac.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(mac.HasComments(), mac.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, mac.HasTags(), mac.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, mac.HasCustomFields(), mac.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(mac.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the MAC address by ID, or searches the one that matches.
func (d *MACAddressDataSource) find(ctx context.Context, data *MACAddressDataSourceModel, diags *diag.Diagnostics) *netbox.MACAddress {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		mac, httpResp, err := d.client.DcimAPI.DcimMacAddressesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading MAC address", utils.FormatAPIError(fmt.Sprintf("read MAC address ID %d", id), err, httpResp))
			return nil
		}
		return mac
	}

	address := data.MACAddress.ValueString()
	listReq := d.client.DcimAPI.DcimMacAddressesList(ctx).MacAddress([]string{address})
	if utils.IsSet(data.AssignedObjectID) {
		ids := []int64{data.AssignedObjectID.ValueInt64()}
		if data.AssignedObjectType.ValueString() == macAddressObjectTypeInterface {
			listReq = listReq.InterfaceId(ids)
		} else {
			listReq = listReq.VminterfaceId(ids)
		}
	}
	list, httpResp, err := listReq.Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing MAC addresses", utils.FormatAPIError(fmt.Sprintf("list MAC addresses %q", address), err, httpResp))
		return nil
	}
	if !utils.ValidateStatusCode(diags, "list MAC addresses", httpResp, http.StatusOK) {
		return nil
	}
	results := list.GetResults()
	switch len(results) {
	case 0:
		diags.AddError("MAC address not found", fmt.Sprintf("No MAC address found that matches %q and the assigned object, if set.", address))
		return nil
	case 1:
		return &results[0]
	default:
		diags.AddError("Multiple MAC addresses found",
			fmt.Sprintf("Found %d MAC addresses %q. Specify assigned_object_type and assigned_object_id, or the ID.", list.GetCount(), address))
		return nil
	}
}
