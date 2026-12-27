package resources

import (
	"context"
	"fmt"
	"net/http"
	"regexp"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &PrimaryMACAddressResource{}
	_ resource.ResourceWithConfigure   = &PrimaryMACAddressResource{}
	_ resource.ResourceWithImportState = &PrimaryMACAddressResource{}
)

// PrimaryMACAddressResource makes a MAC address the primary one of an interface
// or VM interface. It exists because the MAC address refers to its interface,
// so the interface can't refer to the MAC address without a dependency cycle
// (as with netbox_device_primary_ip).
type PrimaryMACAddressResource struct {
	client *netbox.APIClient
	target primaryMACAddressTarget
}

// primaryMACAddressTarget holds what differs between interfaces and VM interfaces.
type primaryMACAddressTarget struct {
	interfaceResource string // the resource type of the interface, without the provider's prefix
	description       string // what the interface is called in messages
	objectType        string // NetBox's object type of the interface

	// read returns the ID of the interface's primary MAC address, or 0 if it has none.
	read func(ctx context.Context, client *netbox.APIClient, interfaceID int64) (int64, *http.Response, error)
	// write sets the interface's primary MAC address, or clears it if macID is nil.
	write func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) (*http.Response, error)
}

// PrimaryMACAddressResourceModel describes the resource data model.
type PrimaryMACAddressResourceModel struct {
	ID                types.String `tfsdk:"id"`
	Interface         types.String `tfsdk:"interface"`
	PrimaryMACAddress types.String `tfsdk:"primary_mac_address"`
}

// NewInterfacePrimaryMACAddressResource returns the netbox_interface_primary_mac_address resource.
func NewInterfacePrimaryMACAddressResource() resource.Resource {
	return &PrimaryMACAddressResource{target: primaryMACAddressTarget{
		interfaceResource: "interface",
		description:       "interface",
		objectType:        macAddressObjectTypeInterface,
		read: func(ctx context.Context, client *netbox.APIClient, interfaceID int64) (int64, *http.Response, error) {
			iface, httpResp, err := client.DcimAPI.DcimInterfacesRetrieve(ctx, interfaceID).Execute()
			if err != nil {
				return 0, httpResp, err
			}
			return primaryMACAddressID(iface.PrimaryMacAddress), httpResp, nil
		},
		write: func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) (*http.Response, error) {
			patch := netbox.PatchedWritableInterfaceRequest{PrimaryMacAddress: *netbox.NewNullableInt64(macID)}
			_, httpResp, err := client.DcimAPI.DcimInterfacesPartialUpdate(ctx, interfaceID).PatchedWritableInterfaceRequest(patch).Execute()
			return httpResp, err
		},
	}}
}

// NewVMInterfacePrimaryMACAddressResource returns the netbox_vm_interface_primary_mac_address resource.
func NewVMInterfacePrimaryMACAddressResource() resource.Resource {
	return &PrimaryMACAddressResource{target: primaryMACAddressTarget{
		interfaceResource: "vm_interface",
		description:       "VM interface",
		objectType:        macAddressObjectTypeVMInterface,
		read: func(ctx context.Context, client *netbox.APIClient, interfaceID int64) (int64, *http.Response, error) {
			iface, httpResp, err := client.VirtualizationAPI.VirtualizationInterfacesRetrieve(ctx, interfaceID).Execute()
			if err != nil {
				return 0, httpResp, err
			}
			return primaryMACAddressID(iface.PrimaryMacAddress), httpResp, nil
		},
		write: func(ctx context.Context, client *netbox.APIClient, interfaceID int64, macID *int64) (*http.Response, error) {
			patch := netbox.PatchedWritableVMInterfaceRequest{PrimaryMacAddress: *netbox.NewNullableInt64(macID)}
			_, httpResp, err := client.VirtualizationAPI.VirtualizationInterfacesPartialUpdate(ctx, interfaceID).PatchedWritableVMInterfaceRequest(patch).Execute()
			return httpResp, err
		},
	}}
}

func primaryMACAddressID(mac netbox.NullableBriefMACAddress) int64 {
	if mac.Get() == nil {
		return 0
	}
	return mac.Get().GetId()
}

// Metadata returns the resource type name.
func (r *PrimaryMACAddressResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = fmt.Sprintf("%s_%s_primary_mac_address", req.ProviderTypeName, r.target.interfaceResource)
}

// Schema defines the schema for the resource.
func (r *PrimaryMACAddressResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	numericID := []validator.String{
		stringvalidator.RegexMatches(regexp.MustCompile(`^[0-9]+$`), "must be a numeric ID"),
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: fmt.Sprintf("Makes a MAC address the primary MAC address of %[1]s in NetBox. It is a resource of its own because a MAC address has to be assigned to the %[2]s first: `netbox_mac_address` refers to `netbox_%[3]s`, so the reverse reference would be a dependency cycle. Requires NetBox 4.2 or later.",
			withArticle(r.target.description), r.target.description, r.target.interfaceResource),
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("The unique numeric ID of the %s.", r.target.description),
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"interface": schema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("ID of the %s (a `netbox_%s`). Changing it replaces this resource.", r.target.description, r.target.interfaceResource),
				Required:            true,
				Validators:          numericID,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"primary_mac_address": schema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("ID of the MAC address (a `netbox_mac_address`), which must be assigned to the %s.", r.target.description),
				Required:            true,
				Validators:          numericID,
			},
		},
	}
}

func withArticle(noun string) string {
	if noun[0] == 'i' {
		return "an " + noun
	}
	return "a " + noun
}

// Configure adds the provider configured client to the resource.
func (r *PrimaryMACAddressResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// Create sets the primary MAC address of an interface.
func (r *PrimaryMACAddressResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data PrimaryMACAddressResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.assign(ctx, &data, &resp.Diagnostics) {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update sets another primary MAC address.
func (r *PrimaryMACAddressResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var data PrimaryMACAddressResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !r.assign(ctx, &data, &resp.Diagnostics) {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// assign makes the planned MAC address primary and completes data.
func (r *PrimaryMACAddressResource) assign(ctx context.Context, data *PrimaryMACAddressResourceModel, diags *diag.Diagnostics) bool {
	if !netboxversion.Require(r.client, netboxversion.MACAddressObjects, path.Root("primary_mac_address"), diags) {
		return false
	}
	interfaceID, err := utils.ParseID(data.Interface.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("interface"), "Invalid ID", err.Error())
		return false
	}
	macID, err := utils.ParseID(data.PrimaryMACAddress.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root("primary_mac_address"), "Invalid ID", err.Error())
		return false
	}

	// Some NetBox releases (seen on 4.4 and 4.5) accept a VM interface's primary
	// MAC address even if it isn't assigned to that interface, so check it here.
	mac, httpResp, err := r.client.DcimAPI.DcimMacAddressesRetrieve(ctx, macID).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddAttributeError(path.Root("primary_mac_address"), "Error reading MAC address",
			utils.FormatAPIError(fmt.Sprintf("read MAC address ID %d", macID), err, httpResp))
		return false
	}
	if mac.GetAssignedObjectType() != r.target.objectType || mac.GetAssignedObjectId() != interfaceID {
		diags.AddAttributeError(path.Root("primary_mac_address"), "MAC address not assigned to the interface",
			fmt.Sprintf("MAC address %s (ID %d) can't be the primary MAC address of %s %d because it isn't assigned to it. Set assigned_object_type = %q and assigned_object_id = %d on the netbox_mac_address first.",
				mac.GetMacAddress(), macID, r.target.description, interfaceID, r.target.objectType, interfaceID))
		return false
	}

	writeResp, err := r.target.write(ctx, r.client, interfaceID, &macID)
	defer utils.CloseResponseBody(writeResp)
	if err != nil {
		diags.AddError("Error setting primary MAC address",
			utils.FormatAPIError(fmt.Sprintf("update %s ID %d", r.target.description, interfaceID), err, writeResp))
		return false
	}
	data.ID = types.StringValue(fmt.Sprintf("%d", interfaceID))
	return true
}

// Read refreshes the Terraform state with the latest data.
func (r *PrimaryMACAddressResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data PrimaryMACAddressResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	interfaceID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	primaryID, httpResp, err := r.target.read(ctx, r.client, interfaceID)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading "+r.target.description,
			utils.FormatAPIError(fmt.Sprintf("read %s ID %d", r.target.description, interfaceID), err, httpResp))
		return
	}
	if primaryID == 0 {
		// The interface has no primary MAC address (anymore): the assignment is gone.
		utils.RemoveMissingResource(ctx, req, resp)
		return
	}
	data.Interface = types.StringValue(fmt.Sprintf("%d", interfaceID))
	data.PrimaryMACAddress = types.StringValue(fmt.Sprintf("%d", primaryID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Delete clears the interface's primary MAC address. The MAC address stays
// assigned to the interface.
func (r *PrimaryMACAddressResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data PrimaryMACAddressResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	interfaceID, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}

	// Leave the interface alone if another MAC address became its primary one.
	primaryID, httpResp, err := r.target.read(ctx, r.client, interfaceID)
	defer utils.CloseResponseBody(httpResp)
	if err == nil && fmt.Sprintf("%d", primaryID) != data.PrimaryMACAddress.ValueString() {
		return
	}
	if err == nil {
		var writeResp *http.Response
		writeResp, err = r.target.write(ctx, r.client, interfaceID, nil)
		defer utils.CloseResponseBody(writeResp)
		httpResp = writeResp
	}
	if err != nil && !utils.HandleNotFound(httpResp, nil) {
		resp.Diagnostics.AddError("Error clearing primary MAC address",
			utils.FormatAPIError(fmt.Sprintf("update %s ID %d", r.target.description, interfaceID), err, httpResp))
	}
}

// ImportState imports the primary MAC address of an interface by the interface's ID.
func (r *PrimaryMACAddressResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}
