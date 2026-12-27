// Package datasources contains Terraform data source implementations for NetBox objects.

package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ datasource.DataSource                     = &ServiceDataSource{}
	_ datasource.DataSourceWithConfigure        = &ServiceDataSource{}
	_ datasource.DataSourceWithConfigValidators = &ServiceDataSource{}
)

// NewServiceDataSource returns a new data source implementing the Service data source.
func NewServiceDataSource() datasource.DataSource {
	return &ServiceDataSource{}
}

// ServiceDataSource defines the data source implementation.
type ServiceDataSource struct {
	client *netbox.APIClient
}

// ServiceDataSourceModel describes the data source data model.
type ServiceDataSourceModel struct {
	ID               types.String `tfsdk:"id"`
	ParentObjectType types.String `tfsdk:"parent_object_type"`
	ParentObjectID   types.Int64  `tfsdk:"parent_object_id"`
	Device           types.String `tfsdk:"device"`
	VirtualMachine   types.String `tfsdk:"virtual_machine"`
	Name             types.String `tfsdk:"name"`
	Protocol         types.String `tfsdk:"protocol"`
	Ports            types.List   `tfsdk:"ports"`
	PortMappings     types.Set    `tfsdk:"port_mappings"`
	IPAddresses      types.List   `tfsdk:"ipaddresses"`
	Description      types.String `tfsdk:"description"`
	Comments         types.String `tfsdk:"comments"`
	Tags             types.Set    `tfsdk:"tags"`
	CustomFields     types.Set    `tfsdk:"custom_fields"`
	DisplayName      types.String `tfsdk:"display_name"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *ServiceDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service"
}

// Schema defines the schema for the data source.
func (d *ServiceDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Retrieves information about a network service in NetBox.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the service. Use this to look up by ID.",
				Optional:            true,
				Computed:            true,
			},
			"parent_object_type": schema.StringAttribute{
				MarkdownDescription: "The type of object this service belongs to: `dcim.device`, `virtualization.virtualmachine` or `ipam.fhrpgroup` (requires NetBox 4.3 or later). Use with `parent_object_id` and `name` for lookup.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.OneOf(utils.ServiceParentDevice, utils.ServiceParentVirtualMachine, utils.ServiceParentFHRPGroup),
				},
			},
			"parent_object_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the object this service belongs to. Use with `parent_object_type` and `name` for lookup.",
				Optional:            true,
				Computed:            true,
			},
			"device": schema.StringAttribute{
				MarkdownDescription: "The device this service runs on (ID). Null if the parent isn't a device. Use with name for lookup.",
				DeprecationMessage:  "Use parent_object_type = \"dcim.device\" and parent_object_id instead. This attribute will be removed in version 0.3.",
				Optional:            true,
				Computed:            true,
			},
			"virtual_machine": schema.StringAttribute{
				MarkdownDescription: "The virtual machine this service runs on (ID). Null if the parent isn't a virtual machine. Use with name for lookup.",
				DeprecationMessage:  "Use parent_object_type = \"virtualization.virtualmachine\" and parent_object_id instead. This attribute will be removed in version 0.3.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the service. Use with `parent_object_type` and `parent_object_id` for lookup.",
				Optional:            true,
				Computed:            true,
			},
			"protocol": schema.StringAttribute{
				MarkdownDescription: "The protocol used by the service. Null if `port_mappings` has several protocols.",
				DeprecationMessage:  "Use port_mappings instead. protocol will be removed in version 0.3 of the provider.",
				Computed:            true,
			},
			"ports": schema.ListAttribute{
				MarkdownDescription: "List of port numbers the service listens on. Null if `port_mappings` has several protocols.",
				DeprecationMessage:  "Use port_mappings instead. ports will be removed in version 0.3 of the provider.",
				Computed:            true,
				ElementType:         types.Int64Type,
			},
			"port_mappings": schema.SetAttribute{
				MarkdownDescription: "The ports the service listens on, each with its protocol, for example `tcp/80`. Before NetBox 4.7 all have the same protocol.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"ipaddresses": schema.ListAttribute{
				MarkdownDescription: "List of IP address IDs associated with this service.",
				Computed:            true,
				ElementType:         types.Int64Type,
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "A description of the service.",
				Computed:            true,
			},
			"comments": schema.StringAttribute{
				MarkdownDescription: "Additional comments.",
				Computed:            true,
			},
			"display_name":  nbschema.DSComputedStringAttribute("The display name of the service."),
			"tags":          nbschema.DSTagsAttribute(),
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// ConfigValidators allows one parent, in one form.
func (d *ServiceDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.Conflicting(path.MatchRoot("parent_object_type"), path.MatchRoot("device")),
		datasourcevalidator.Conflicting(path.MatchRoot("parent_object_type"), path.MatchRoot("virtual_machine")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("parent_object_type"), path.MatchRoot("parent_object_id")),
	}
}

// Configure adds the provider configured client to the data source.
func (d *ServiceDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// Read refreshes the data source data.
func (d *ServiceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ServiceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var svc *netbox.Service

	// Look up by ID or name
	switch {
	case !data.ID.IsNull() && !data.ID.IsUnknown():
		svcID, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid Service ID",
				fmt.Sprintf("Service ID must be a number, got: %s", data.ID.ValueString()),
			)
			return
		}
		tflog.Debug(ctx, "Reading service by ID", map[string]interface{}{
			"id": svcID,
		})
		result, httpResp, err := d.client.IpamAPI.IpamServicesRetrieve(ctx, svcID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading service",
				utils.FormatAPIError(fmt.Sprintf("read service ID %d", svcID), err, httpResp),
			)
			return
		}
		svc = result

	case !data.Name.IsNull() && !data.Name.IsUnknown():
		// Look up by name
		tflog.Debug(ctx, "Reading service by name", map[string]interface{}{
			"name": data.Name.ValueString(),
		})
		listReq := d.client.IpamAPI.IpamServicesList(ctx).Name([]string{data.Name.ValueString()})

		// Filter by device if provided
		if !data.Device.IsNull() && !data.Device.IsUnknown() {
			deviceID, err := utils.ParseID(data.Device.ValueString())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Device ID",
					fmt.Sprintf("Device ID must be a number, got: %s", data.Device.ValueString()),
				)
				return
			}
			listReq = listReq.DeviceId([]int64{deviceID})
		}

		// Filter by virtual_machine if provided
		if !data.VirtualMachine.IsNull() && !data.VirtualMachine.IsUnknown() {
			vmID, err := utils.ParseID(data.VirtualMachine.ValueString())
			if err != nil {
				resp.Diagnostics.AddError(
					"Invalid Virtual Machine ID",
					fmt.Sprintf("Virtual machine ID must be a number, got: %s", data.VirtualMachine.ValueString()),
				)
				return
			}
			listReq = listReq.VirtualMachineId([]int64{vmID})
		}

		// Filter by parent object if provided
		if utils.IsSet(data.ParentObjectType) && utils.IsSet(data.ParentObjectID) {
			parentID := []int64{data.ParentObjectID.ValueInt64()}
			switch data.ParentObjectType.ValueString() {
			case utils.ServiceParentDevice:
				listReq = listReq.DeviceId(parentID)
			case utils.ServiceParentVirtualMachine:
				listReq = listReq.VirtualMachineId(parentID)
			default:
				if !netboxversion.Require(d.client, netboxversion.ServiceParentObject, path.Root("parent_object_type"), &resp.Diagnostics) {
					return
				}
				listReq = listReq.FhrpgroupId(parentID)
			}
		}
		listResp, httpResp, err := listReq.Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading service",
				utils.FormatAPIError(fmt.Sprintf("read service by name %s", data.Name.ValueString()), err, httpResp),
			)
			return
		}
		result, ok := utils.ExpectSingleResult(
			listResp.GetResults(),
			"Service not found",
			fmt.Sprintf("No service found with name: %s", data.Name.ValueString()),
			"Multiple services found",
			fmt.Sprintf("Found %d services with name: %s. Please specify parent_object_type and parent_object_id to narrow results.", listResp.GetCount(), data.Name.ValueString()),
			&resp.Diagnostics,
		)
		if !ok {
			return
		}
		svc = result

	default:
		resp.Diagnostics.AddError(
			"Missing Required Attribute",
			"Either 'id' or 'name' must be specified to look up a service.",
		)
		return
	}

	// Map response to model
	d.mapResponseToModel(ctx, svc, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.OwnerModel = ownerFromAPI(svc.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// mapResponseToModel maps the API response to the Terraform model.
func (d *ServiceDataSource) mapResponseToModel(ctx context.Context, svc *netbox.Service, data *ServiceDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", svc.GetId()))
	data.Name = types.StringValue(svc.GetName())

	// Map parent. The deprecated device and virtual_machine follow from it.
	data.ParentObjectType, data.ParentObjectID = types.StringNull(), types.Int64Null()
	data.Device, data.VirtualMachine = types.StringNull(), types.StringNull()
	if parent := utils.ServiceParentFromAPI(svc); parent != nil {
		data.ParentObjectType = types.StringValue(parent.ObjectType)
		data.ParentObjectID = types.Int64Value(parent.ID)
		switch parent.ObjectType {
		case utils.ServiceParentDevice:
			data.Device = types.StringValue(fmt.Sprintf("%d", parent.ID))
		case utils.ServiceParentVirtualMachine:
			data.VirtualMachine = types.StringValue(fmt.Sprintf("%d", parent.ID))
		}
	}

	ports := utils.ServicePortsFromAPI(svc.PortMappings, string(svc.Protocol.Get().GetValue()), svc.Ports)
	data.Protocol = ports.ProtocolValue()
	data.Ports = ports.PortsValue(types.ListNull(types.Int64Type))
	data.PortMappings = ports.MappingsValue()

	// Map IP addresses
	if svc.HasIpaddresses() && len(svc.GetIpaddresses()) > 0 {
		ipAddrs := svc.GetIpaddresses()
		ipIDs := make([]int64, len(ipAddrs))
		for i, ip := range ipAddrs {
			ipIDs[i] = ip.GetId()
		}
		ipValue, ipDiags := types.ListValueFrom(ctx, types.Int64Type, ipIDs)
		diags.Append(ipDiags...)
		if diags.HasError() {
			return
		}
		data.IPAddresses = ipValue
	} else {
		data.IPAddresses = types.ListNull(types.Int64Type)
	}

	// Map description
	if desc, ok := svc.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Map comments
	if comments, ok := svc.GetCommentsOk(); ok && comments != nil && *comments != "" {
		data.Comments = types.StringValue(*comments)
	} else {
		data.Comments = types.StringNull()
	}

	// Map display_name
	if svc.GetDisplay() != "" {
		data.DisplayName = types.StringValue(svc.GetDisplay())
	} else {
		data.DisplayName = types.StringNull()
	}

	// Handle tags
	if svc.HasTags() && len(svc.GetTags()) > 0 {
		tags := utils.NestedTagsToTagModels(svc.GetTags())
		tagsValue, tagDiags := types.SetValueFrom(ctx, utils.GetTagsAttributeType().ElemType, tags)
		diags.Append(tagDiags...)
		if diags.HasError() {
			return
		}
		data.Tags = tagsValue
	} else {
		data.Tags = types.SetNull(utils.GetTagsAttributeType().ElemType)
	}

	// Handle custom fields - datasources return ALL fields
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, svc.HasCustomFields(), svc.GetCustomFields(), diags)
}
