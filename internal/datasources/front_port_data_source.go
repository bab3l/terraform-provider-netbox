// Package datasources provides Terraform data source implementations for NetBox objects.

package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var _ datasource.DataSource = &FrontPortDataSource{}

// NewFrontPortDataSource returns a new data source implementing the front port data source.
func NewFrontPortDataSource() datasource.DataSource {
	return &FrontPortDataSource{}
}

// FrontPortDataSource defines the data source implementation.
type FrontPortDataSource struct {
	client *netbox.APIClient
}

// FrontPortDataSourceModel describes the data source data model.
type FrontPortDataSourceModel struct {
	ID               types.Int64  `tfsdk:"id"`
	DeviceID         types.Int64  `tfsdk:"device_id"`
	Device           types.String `tfsdk:"device"`
	Name             types.String `tfsdk:"name"`
	Label            types.String `tfsdk:"label"`
	Type             types.String `tfsdk:"type"`
	Color            types.String `tfsdk:"color"`
	RearPortID       types.Int64  `tfsdk:"rear_port_id"`
	RearPortName     types.String `tfsdk:"rear_port_name"`
	RearPortPosition types.Int32  `tfsdk:"rear_port_position"`
	Positions        types.Int32  `tfsdk:"positions"`
	RearPorts        types.Set    `tfsdk:"rear_ports"`
	Description      types.String `tfsdk:"description"`
	DisplayName      types.String `tfsdk:"display_name"`
	MarkConnected    types.Bool   `tfsdk:"mark_connected"`
	CustomFields     types.Set    `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *FrontPortDataSource) Metadata(ctx context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_front_port"
}

// Schema defines the schema for the data source.
func (d *FrontPortDataSource) Schema(ctx context.Context, req datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Retrieves information about a front port in NetBox.",
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "The unique numeric ID of the front port.",
				Optional:            true,
				Computed:            true,
			},
			"device_id": schema.Int64Attribute{
				MarkdownDescription: "The numeric ID of the device. Used with name for lookup when ID is not provided.",
				Optional:            true,
				Computed:            true,
			},
			"device": schema.StringAttribute{
				MarkdownDescription: "The name of the device.",
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the front port. Used with device_id for lookup when ID is not provided.",
				Optional:            true,
				Computed:            true,
			},
			"label": schema.StringAttribute{
				MarkdownDescription: "Physical label of the front port.",
				Computed:            true,
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of front port.",
				Computed:            true,
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "Color of the front port in hex format.",
				Computed:            true,
			},
			"rear_port_id": schema.Int64Attribute{
				MarkdownDescription: "The ID of the rear port this front port maps to. Null unless there is exactly one mapping.",
				DeprecationMessage:  "Use rear_ports instead. rear_port_id will be removed in version 0.3 of the provider.",
				Computed:            true,
			},
			"rear_port_name": schema.StringAttribute{
				MarkdownDescription: "The name of the rear port this front port maps to. Null unless there is exactly one mapping.",
				DeprecationMessage:  "Use rear_ports instead. rear_port_name will be removed in version 0.3 of the provider.",
				Computed:            true,
			},
			"rear_port_position": schema.Int32Attribute{
				MarkdownDescription: "Position on the rear port that this front port maps to. Null unless there is exactly one mapping.",
				DeprecationMessage:  "Use rear_ports instead. rear_port_position will be removed in version 0.3 of the provider.",
				Computed:            true,
			},
			"positions": schema.Int32Attribute{
				MarkdownDescription: "Number of positions on the front port. Always 1 before NetBox 4.5.",
				Computed:            true,
			},
			"rear_ports": schema.SetNestedAttribute{
				MarkdownDescription: "The rear port positions that the positions of this front port map to. At most one before NetBox 4.5.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"position": schema.Int32Attribute{
							MarkdownDescription: "Position on the front port.",
							Computed:            true,
						},
						"rear_port": schema.StringAttribute{
							MarkdownDescription: "The ID of the rear port.",
							Computed:            true,
						},
						"rear_port_position": schema.Int32Attribute{
							MarkdownDescription: "Position on the rear port.",
							Computed:            true,
						},
					},
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "A description of the front port.",
				Computed:            true,
			},
			"display_name": schema.StringAttribute{
				MarkdownDescription: "The display name of the front port.",
				Computed:            true,
			},
			"mark_connected": schema.BoolAttribute{
				MarkdownDescription: "Whether the port is marked as connected.",
				Computed:            true,
			},

			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *FrontPortDataSource) Configure(ctx context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// Read retrieves the data source data.
func (d *FrontPortDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data FrontPortDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var port *netbox.FrontPort

	switch {
	case !data.ID.IsNull() && !data.ID.IsUnknown():
		// Lookup by ID
		portID := data.ID.ValueInt64()
		tflog.Debug(ctx, "Reading front port by ID", map[string]interface{}{
			"id": portID,
		})
		response, httpResp, err := d.client.DcimAPI.DcimFrontPortsRetrieve(ctx, portID).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading front port",
				utils.FormatAPIError(fmt.Sprintf("read front port ID %d", portID), err, httpResp),
			)
			return
		}
		port = response

	case !data.DeviceID.IsNull() && !data.DeviceID.IsUnknown() && !data.Name.IsNull() && !data.Name.IsUnknown():
		// Lookup by device_id and name
		deviceID := data.DeviceID.ValueInt64()
		name := data.Name.ValueString()
		tflog.Debug(ctx, "Reading front port by device and name", map[string]interface{}{
			"device_id": deviceID,
			"name":      name,
		})
		response, httpResp, err := d.client.DcimAPI.DcimFrontPortsList(ctx).DeviceId([]int64{deviceID}).Name([]string{name}).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error reading front port",
				utils.FormatAPIError(fmt.Sprintf("read front port by device ID %d and name %s", deviceID, name), err, httpResp),
			)
			return
		}
		count := int(response.GetCount())
		if count == 0 {
			resp.Diagnostics.AddError(
				"Front Port Not Found",
				fmt.Sprintf("No front port found for device ID %d with name: %s", deviceID, name),
			)
			return
		}
		if count > 1 {
			resp.Diagnostics.AddError(
				"Multiple Front Ports Found",
				fmt.Sprintf("Found %d front ports for device ID %d with name %s. Please use ID to select a specific one.", count, deviceID, name),
			)
			return
		}
		port = &response.GetResults()[0]

	default:
		resp.Diagnostics.AddError(
			"Missing Required Attribute",
			"Either 'id' or both 'device_id' and 'name' must be specified to lookup a front port.",
		)
		return
	}

	// Map response to model
	d.mapResponseToModel(ctx, port, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	data.OwnerModel = ownerFromAPI(port.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// mapResponseToModel maps the API response to the Terraform model.
func (d *FrontPortDataSource) mapResponseToModel(ctx context.Context, port *netbox.FrontPort, data *FrontPortDataSourceModel, diags *diag.Diagnostics) {
	data.ID = types.Int64Value(port.GetId())
	data.Name = types.StringValue(port.GetName())

	// Map device
	if device := port.GetDevice(); device.Id != 0 {
		data.DeviceID = types.Int64Value(device.Id)
		data.Device = types.StringValue(device.GetName())
	}

	// Map type
	data.Type = types.StringValue(string(port.Type.GetValue()))

	// Map label
	if label, ok := port.GetLabelOk(); ok && label != nil && *label != "" {
		data.Label = types.StringValue(*label)
	} else {
		data.Label = types.StringNull()
	}

	// Map color
	if color, ok := port.GetColorOk(); ok && color != nil && *color != "" {
		data.Color = types.StringValue(*color)
	} else {
		data.Color = types.StringNull()
	}

	// Map the rear port mappings
	mappings := utils.FrontPortMappingsFromAPI(port.RearPorts, port.AdditionalProperties)
	data.Positions = utils.FrontPortPositionsFromAPI(port.Positions)
	data.RearPorts = utils.FrontPortMappingsSet(mappings, nil)
	data.RearPortID = types.Int64Null()
	data.RearPortName = types.StringNull()
	data.RearPortPosition = types.Int32Null()
	if len(mappings) == 1 {
		data.RearPortID = types.Int64Value(mappings[0].RearPort)
		data.RearPortPosition = types.Int32Value(mappings[0].RearPortPosition)
		if rearPort := utils.GetLegacyObject(port.AdditionalProperties, "rear_port"); rearPort != nil {
			data.RearPortName = types.StringValue(rearPort.GetName())
		} else {
			// From NetBox 4.5 on, a mapping holds only the rear port's ID.
			rearPort, httpResp, err := d.client.DcimAPI.DcimRearPortsRetrieve(ctx, mappings[0].RearPort).Execute()
			defer utils.CloseResponseBody(httpResp)
			if err != nil {
				diags.AddError(
					"Error reading rear port",
					utils.FormatAPIError(fmt.Sprintf("read rear port ID %d", mappings[0].RearPort), err, httpResp),
				)
				return
			}
			data.RearPortName = types.StringValue(rearPort.GetName())
		}
	}

	// Map description
	if desc, ok := port.GetDescriptionOk(); ok && desc != nil && *desc != "" {
		data.Description = types.StringValue(*desc)
	} else {
		data.Description = types.StringNull()
	}

	// Map display_name
	if port.GetDisplay() != "" {
		data.DisplayName = types.StringValue(port.GetDisplay())
	} else {
		data.DisplayName = types.StringNull()
	}

	// Map mark_connected
	if mc, ok := port.GetMarkConnectedOk(); ok && mc != nil {
		data.MarkConnected = types.BoolValue(*mc)
	} else {
		data.MarkConnected = types.BoolValue(false)
	}

	// Handle custom fields - datasources return ALL fields
	data.CustomFields = utils.CustomFieldsSetFromAPI(context.Background(), port.HasCustomFields(), port.GetCustomFields(), nil)
}
