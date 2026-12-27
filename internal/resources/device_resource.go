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
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &DeviceResource{}
	_ resource.ResourceWithImportState = &DeviceResource{}
	_ resource.ResourceWithIdentity    = &DeviceResource{}
)

func NewDeviceResource() resource.Resource {
	return &DeviceResource{}
}

// DeviceResource defines the resource implementation.
type DeviceResource struct {
	ownedResource
}

// DeviceResourceModel describes the resource data model.
type DeviceResourceModel struct {
	ID               types.String  `tfsdk:"id"`
	Name             types.String  `tfsdk:"name"`
	DeviceType       types.String  `tfsdk:"device_type"`
	Role             types.String  `tfsdk:"role"`
	Tenant           types.String  `tfsdk:"tenant"`
	Platform         types.String  `tfsdk:"platform"`
	Cluster          types.String  `tfsdk:"cluster"`
	Serial           types.String  `tfsdk:"serial"`
	AssetTag         types.String  `tfsdk:"asset_tag"`
	Site             types.String  `tfsdk:"site"`
	Location         types.String  `tfsdk:"location"`
	Rack             types.String  `tfsdk:"rack"`
	Position         types.Float64 `tfsdk:"position"`
	Face             types.String  `tfsdk:"face"`
	Latitude         types.Float64 `tfsdk:"latitude"`
	Longitude        types.Float64 `tfsdk:"longitude"`
	Status           types.String  `tfsdk:"status"`
	Airflow          types.String  `tfsdk:"airflow"`
	CoolingMethod    types.String  `tfsdk:"cooling_method"`
	VcPosition       types.Int64   `tfsdk:"vc_position"`
	VcPriority       types.Int64   `tfsdk:"vc_priority"`
	Description      types.String  `tfsdk:"description"`
	Comments         types.String  `tfsdk:"comments"`
	ConfigTemplate   types.String  `tfsdk:"config_template"`
	LocalContextData types.String  `tfsdk:"local_context_data"`
	Tags             types.Set     `tfsdk:"tags"`
	CustomFields     types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

func (r *DeviceResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device"
}

func (r *DeviceResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a device in Netbox. Devices represent physical or virtual hardware in your infrastructure, such as servers, switches, routers, and other network equipment. NetBox copies the component templates of the device type, such as interfaces and front ports, when it creates the device. If the same configuration manages those templates, name them in the device's `depends_on`. Otherwise NetBox can create the device without them, or fail with a server error.",
		Attributes: map[string]schema.Attribute{
			"id":          nbschema.IDAttribute("device"),
			"name":        nbschema.OptionalNameAttribute("device", 64),
			"device_type": nbschema.RequiredReferenceAttributeWithDiffSuppress("device type", "ID or slug of the device type for this device. Required."),
			"role":        nbschema.RequiredReferenceAttributeWithDiffSuppress("device role", "ID or slug of the device role. Required."),
			"tenant":      nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant that owns this device."),
			"platform":    devicePlatformAttribute(),
			"cluster":     nbschema.ReferenceAttributeWithDiffSuppress("cluster", "ID or name of the cluster this device belongs to."),
			"serial":      nbschema.SerialAttribute(),
			"asset_tag":   nbschema.AssetTagAttribute(),
			"site":        nbschema.RequiredReferenceAttributeWithDiffSuppress("site", "ID or slug of the site where this device is located. Required."),
			"location": schema.StringAttribute{
				MarkdownDescription: "ID or slug of the location within the site where this device is installed. If not set, this is the ID of the rack's location, which NetBox assigns to racked devices.",
				Optional:            true,
				Computed:            true, // see ModifyPlan in device_location.go
			},
			"rack": nbschema.ReferenceAttributeWithDiffSuppress("rack", "ID or name of the rack where this device is mounted."),
			"position": schema.Float64Attribute{
				MarkdownDescription: "Position in the rack (in rack units from the bottom). Must be a positive number.",
				Optional:            true,
				Validators: []validator.Float64{
					float64validator.AtLeast(0),
				},
			},
			"face": schema.StringAttribute{
				MarkdownDescription: "Which face of the rack the device is mounted on. Valid values: " + choices.List(netbox.AllowedDeviceFaceValueEnumValues) + ".",
				Optional:            true,
				Validators: []validator.String{
					choices.OneOf(netbox.AllowedDeviceFaceValueEnumValues, ""),
				},
			},
			"latitude": schema.Float64Attribute{
				MarkdownDescription: "GPS latitude coordinate in decimal format (xx.yyyyyy).",
				Optional:            true,
				Validators: []validator.Float64{
					validators.ValidLatitude(),
				},
			},
			"longitude": schema.Float64Attribute{
				MarkdownDescription: "GPS longitude coordinate in decimal format (xx.yyyyyy).",
				Optional:            true,
				Validators: []validator.Float64{
					validators.ValidLongitude(),
				},
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "Operational status of the device. Valid values: " + choices.ExtensibleList(netbox.AllowedDeviceStatusValueEnumValues) + ".",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
				},
			},
			"airflow":        deviceAirflowAttribute(),
			"cooling_method": coolingMethodAttribute("How the device is cooled. NetBox gives a new device without this attribute the cooling method of its device type, which stays when the device type changes."),
			"vc_position": schema.Int64Attribute{
				MarkdownDescription: "Position within a virtual chassis (0-255).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 255),
				},
			},
			"vc_priority": schema.Int64Attribute{
				MarkdownDescription: "Virtual chassis master election priority (0-255).",
				Optional:            true,
				Validators: []validator.Int64{
					int64validator.Between(0, 255),
				},
			},
			"config_template":    nbschema.ReferenceAttributeWithDiffSuppress("config template", "ID or name of the config template assigned to this device."),
			"local_context_data": localContextDataAttribute("device"),
		},
	}

	// Add common descriptive attributes (description, comments)
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("device"))

	// Add tags and custom fields
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *DeviceResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

func (r *DeviceResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *DeviceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data DeviceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating device", map[string]interface{}{
		"name":        data.Name.ValueString(),
		"device_type": data.DeviceType.ValueString(),
		"role":        data.Role.ValueString(),
		"site":        data.Site.ValueString(),
	})

	// Look up required references
	deviceType, diags := netboxlookup.LookupDeviceType(ctx, r.client, data.DeviceType.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	role, diags := netboxlookup.LookupDeviceRole(ctx, r.client, data.Role.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	site, diags := netboxlookup.LookupSite(ctx, r.client, data.Site.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the device request with required fields
	deviceRequest := netbox.WritableDeviceRequest{
		DeviceType: *deviceType,
		Role:       *role,
		Site:       *site,
	}

	// Set optional fields
	if !data.Name.IsNull() && !data.Name.IsUnknown() {
		deviceRequest.SetName(data.Name.ValueString())
	}

	if !data.Tenant.IsNull() && !data.Tenant.IsUnknown() {
		tenant, diags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetTenant(*tenant)
	}

	if !data.Platform.IsNull() && !data.Platform.IsUnknown() {
		platform, diags := netboxlookup.LookupPlatform(ctx, r.client, data.Platform.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetPlatform(*platform)
	}

	if !data.Cluster.IsNull() && !data.Cluster.IsUnknown() {
		cluster, diags := netboxlookup.LookupCluster(ctx, r.client, data.Cluster.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetCluster(*cluster)
	}

	if !data.Serial.IsNull() && !data.Serial.IsUnknown() {
		serial := data.Serial.ValueString()
		deviceRequest.Serial = &serial
	}

	if !data.AssetTag.IsNull() && !data.AssetTag.IsUnknown() {
		deviceRequest.SetAssetTag(data.AssetTag.ValueString())
	}

	if !data.Location.IsNull() && !data.Location.IsUnknown() {
		location, diags := netboxlookup.LookupLocation(ctx, r.client, data.Location.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetLocation(*location)
	}

	if !data.Rack.IsNull() && !data.Rack.IsUnknown() {
		rack, diags := netboxlookup.LookupRack(ctx, r.client, data.Rack.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetRack(*rack)
	}

	if !data.Position.IsNull() && !data.Position.IsUnknown() {
		position := data.Position.ValueFloat64()
		deviceRequest.SetPosition(position)
	}

	if !data.Face.IsNull() && !data.Face.IsUnknown() && data.Face.ValueString() != "" {
		face := netbox.DeviceFaceValue(data.Face.ValueString())
		deviceRequest.Face = *netbox.NewNullableDeviceFaceValue(&face)
	}

	if !data.Latitude.IsNull() && !data.Latitude.IsUnknown() {
		latitude := data.Latitude.ValueFloat64()
		deviceRequest.SetLatitude(latitude)
	}

	if !data.Longitude.IsNull() && !data.Longitude.IsUnknown() {
		longitude := data.Longitude.ValueFloat64()
		deviceRequest.SetLongitude(longitude)
	}

	if !data.Status.IsNull() && !data.Status.IsUnknown() {
		status := netbox.DeviceStatusValue(data.Status.ValueString())
		deviceRequest.Status = &status
	}

	if !data.Airflow.IsNull() && !data.Airflow.IsUnknown() && data.Airflow.ValueString() != "" {
		airflow := netbox.DeviceAirflowValue(data.Airflow.ValueString())
		deviceRequest.Airflow = *netbox.NewNullableDeviceAirflowValue(&airflow)
	}

	if sendCooling(data.CoolingMethod, types.StringNull()) {
		deviceRequest.CoolingMethod = *netbox.NewNullableDeviceCoolingMethodValue(coolingChoice[netbox.DeviceCoolingMethodValue](data.CoolingMethod))
	}

	if !data.ConfigTemplate.IsNull() && !data.ConfigTemplate.IsUnknown() {
		configTemplate, diags := netboxlookup.LookupConfigTemplate(ctx, r.client, data.ConfigTemplate.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetConfigTemplate(*configTemplate)
	}

	if utils.IsSet(data.LocalContextData) {
		var localContext interface{}
		if err := json.Unmarshal([]byte(data.LocalContextData.ValueString()), &localContext); err != nil {
			resp.Diagnostics.AddError("Invalid local_context_data", fmt.Sprintf("local_context_data must be valid JSON: %s", err))
			return
		}
		deviceRequest.LocalContextData = localContext
	}

	if !data.VcPosition.IsNull() && !data.VcPosition.IsUnknown() {
		vcPosition, err := utils.SafeInt32FromValue(data.VcPosition)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("VcPosition value overflow: %s", err))
			return
		}
		deviceRequest.SetVcPosition(vcPosition)
	}

	if !data.VcPriority.IsNull() && !data.VcPriority.IsUnknown() {
		vcPriority, err := utils.SafeInt32FromValue(data.VcPriority)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("VcPriority value overflow: %s", err))
			return
		}
		deviceRequest.SetVcPriority(vcPriority)
	}

	// Store plan values for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	// Set common fields (description, comments, tags, custom_fields)
	utils.ApplyDescriptiveFields(&deviceRequest, data.Description, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, &deviceRequest, data.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFields(ctx, &deviceRequest, data.CustomFields, &resp.Diagnostics)
	data.setOwner(ctx, r.client, &deviceRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Call the API
	device, httpResp, err := r.client.DcimAPI.DcimDevicesCreate(ctx).WritableDeviceRequest(deviceRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating device",
			utils.FormatAPIError("create device", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create device", httpResp, http.StatusCreated) {
		return
	}
	tflog.Debug(ctx, "Created device", map[string]interface{}{
		"id":   device.GetId(),
		"name": device.GetName(),
	})

	// Map response to state
	planAirflow, planPlatform := data.Airflow, data.Platform
	r.mapDeviceToState(ctx, device, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	if !planAirflow.IsNull() && planAirflow.ValueString() == "" && !planAirflow.IsUnknown() {
		// The device type's airflow replaces an empty one. The next plan shows that.
		data.Airflow = planAirflow
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, device.HasTags(), device.GetTags(), planTags)

	// Apply filter-to-owned pattern for custom fields:
	// Only return custom fields that the user declared in their config.
	// This prevents the framework from seeing extra fields from the API.
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, device.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	deviceAirflowManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	devicePlatformInherited.recordCreated(ctx, planPlatform, data.Platform, resp.Private, &resp.Diagnostics)
	localContextDataManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, device.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *DeviceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data DeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	deviceID := data.ID.ValueString()
	var deviceIDInt int64
	deviceIDInt, err := utils.ParseID(deviceID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device ID",
			fmt.Sprintf("Device ID must be a number, got: %s", deviceID),
		)
		return
	}
	tflog.Debug(ctx, "Reading device", map[string]interface{}{
		"id": deviceID,
	})

	// Call the API
	device, httpResp, err := r.client.DcimAPI.DcimDevicesRetrieve(ctx, deviceIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Device not found, removing from state", map[string]interface{}{
				"id": deviceID,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading device",
			utils.FormatAPIError(fmt.Sprintf("read device ID %s", deviceID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read device", httpResp, http.StatusOK) {
		return
	}

	// Map response to state
	// Preserve the custom_fields value from before mapping (for unmanaged/cleared fields)
	originalTags := data.Tags
	originalLocalContext := data.LocalContextData
	originalAirflow := data.Airflow
	originalCoolingMethod := data.CoolingMethod
	originalCustomFields := data.CustomFields

	r.mapDeviceToState(ctx, device, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, device.HasTags(), device.GetTags(), originalTags)

	// If custom_fields was null or empty before (not managed or explicitly cleared),
	// restore that state after mapping.
	// This prevents Terraform from trying to manage fields that aren't in the configuration.
	if originalCustomFields.IsNull() || (utils.IsSet(originalCustomFields) && len(originalCustomFields.Elements()) == 0) {
		tflog.Debug(ctx, "Custom fields unmanaged/cleared, preserving original state during Read", map[string]interface{}{
			"was_null":  originalCustomFields.IsNull(),
			"was_empty": !originalCustomFields.IsNull() && len(originalCustomFields.Elements()) == 0,
		})
		data.CustomFields = originalCustomFields
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)

	deviceAirflowManaged.recordRead(ctx, originalAirflow, data.Airflow, resp.Private, &resp.Diagnostics)
	devicePlatformInherited.forget(ctx, false, data.Platform, resp.Private, &resp.Diagnostics)
	localContextDataManaged.recordRead(ctx, originalLocalContext, data.LocalContextData, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordRead(ctx, originalCoolingMethod, data.CoolingMethod, resp.Private, &resp.Diagnostics)
	data.ownerRead(ctx, device.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *DeviceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Read both state and plan for merge-aware custom fields handling
	var state, plan DeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	deviceID := plan.ID.ValueString()
	var deviceIDInt int64
	deviceIDInt, err := utils.ParseID(deviceID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device ID",
			fmt.Sprintf("Device ID must be a number, got: %s", deviceID),
		)
		return
	}
	tflog.Debug(ctx, "Updating device", map[string]interface{}{
		"id":   deviceID,
		"name": plan.Name.ValueString(),
	})

	// Look up required references
	deviceType, diags := netboxlookup.LookupDeviceType(ctx, r.client, plan.DeviceType.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	role, diags := netboxlookup.LookupDeviceRole(ctx, r.client, plan.Role.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	site, diags := netboxlookup.LookupSite(ctx, r.client, plan.Site.ValueString())
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Build the device request with required fields
	deviceRequest := netbox.WritableDeviceRequest{
		DeviceType: *deviceType,
		Role:       *role,
		Site:       *site,
	}

	// Set optional fields (same as Create)
	if !plan.Name.IsNull() && !plan.Name.IsUnknown() {
		deviceRequest.SetName(plan.Name.ValueString())
	} else if plan.Name.IsNull() {
		deviceRequest.SetNameNil()
	}

	if !plan.Tenant.IsNull() && !plan.Tenant.IsUnknown() {
		tenant, diags := netboxlookup.LookupTenant(ctx, r.client, plan.Tenant.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetTenant(*tenant)
	} else if plan.Tenant.IsNull() {
		deviceRequest.SetTenantNil()
	}

	if !plan.Platform.IsNull() && !plan.Platform.IsUnknown() {
		platform, diags := netboxlookup.LookupPlatform(ctx, r.client, plan.Platform.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetPlatform(*platform)
	} else if plan.Platform.IsNull() {
		deviceRequest.SetPlatformNil()
	}

	if !plan.Cluster.IsNull() && !plan.Cluster.IsUnknown() {
		cluster, diags := netboxlookup.LookupCluster(ctx, r.client, plan.Cluster.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetCluster(*cluster)
	} else if plan.Cluster.IsNull() {
		deviceRequest.SetClusterNil()
	}

	if !plan.Serial.IsNull() && !plan.Serial.IsUnknown() {
		serial := plan.Serial.ValueString()
		deviceRequest.Serial = &serial
	} else if plan.Serial.IsNull() {
		deviceRequest.Serial = netbox.PtrString("")
	}

	if !plan.AssetTag.IsNull() && !plan.AssetTag.IsUnknown() {
		deviceRequest.SetAssetTag(plan.AssetTag.ValueString())
	} else if plan.AssetTag.IsNull() {
		deviceRequest.SetAssetTagNil()
	}

	if !plan.Location.IsNull() && !plan.Location.IsUnknown() {
		location, diags := netboxlookup.LookupLocation(ctx, r.client, plan.Location.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetLocation(*location)
	} else {
		// Null, or unknown until NetBox takes it from the rack.
		deviceRequest.SetLocationNil()
	}

	if !plan.Rack.IsNull() && !plan.Rack.IsUnknown() {
		rack, diags := netboxlookup.LookupRack(ctx, r.client, plan.Rack.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetRack(*rack)
	} else if plan.Rack.IsNull() {
		deviceRequest.SetRackNil()
	}

	if !plan.Position.IsNull() && !plan.Position.IsUnknown() {
		position := plan.Position.ValueFloat64()
		deviceRequest.SetPosition(position)
	} else if plan.Position.IsNull() {
		deviceRequest.SetPositionNil()
	}

	if !plan.Face.IsNull() && !plan.Face.IsUnknown() && plan.Face.ValueString() != "" {
		face := netbox.DeviceFaceValue(plan.Face.ValueString())
		deviceRequest.Face = *netbox.NewNullableDeviceFaceValue(&face)
	} else if plan.Face.IsNull() || plan.Face.ValueString() == "" {
		deviceRequest.Face = *netbox.NewNullableDeviceFaceValue(netbox.DEVICEFACEVALUE_EMPTY.Ptr())
	}

	if !plan.Latitude.IsNull() && !plan.Latitude.IsUnknown() {
		latitude := plan.Latitude.ValueFloat64()
		deviceRequest.SetLatitude(latitude)
	} else if plan.Latitude.IsNull() {
		deviceRequest.SetLatitudeNil()
	}

	if !plan.Longitude.IsNull() && !plan.Longitude.IsUnknown() {
		longitude := plan.Longitude.ValueFloat64()
		deviceRequest.SetLongitude(longitude)
	} else if plan.Longitude.IsNull() {
		deviceRequest.SetLongitudeNil()
	}

	if !plan.Status.IsNull() && !plan.Status.IsUnknown() {
		status := netbox.DeviceStatusValue(plan.Status.ValueString())
		deviceRequest.Status = &status
	}

	if !plan.Airflow.IsNull() && !plan.Airflow.IsUnknown() && plan.Airflow.ValueString() != "" {
		airflow := netbox.DeviceAirflowValue(plan.Airflow.ValueString())
		deviceRequest.Airflow = *netbox.NewNullableDeviceAirflowValue(&airflow)
	} else if !plan.Airflow.IsUnknown() && !state.Airflow.IsNull() {
		deviceRequest.Airflow = *netbox.NewNullableDeviceAirflowValue(netbox.DEVICEAIRFLOWVALUE_EMPTY.Ptr())
	}

	if sendCooling(plan.CoolingMethod, state.CoolingMethod) {
		deviceRequest.CoolingMethod = *netbox.NewNullableDeviceCoolingMethodValue(coolingChoice[netbox.DeviceCoolingMethodValue](plan.CoolingMethod))
	}

	if !plan.ConfigTemplate.IsNull() && !plan.ConfigTemplate.IsUnknown() {
		configTemplate, diags := netboxlookup.LookupConfigTemplate(ctx, r.client, plan.ConfigTemplate.ValueString())
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		deviceRequest.SetConfigTemplate(*configTemplate)
	} else if plan.ConfigTemplate.IsNull() {
		deviceRequest.SetConfigTemplateNil()
	}

	if utils.IsSet(plan.LocalContextData) {
		var localContext interface{}
		if err := json.Unmarshal([]byte(plan.LocalContextData.ValueString()), &localContext); err != nil {
			resp.Diagnostics.AddError("Invalid local_context_data", fmt.Sprintf("local_context_data must be valid JSON: %s", err))
			return
		}
		deviceRequest.LocalContextData = localContext
	}

	if !plan.VcPosition.IsNull() && !plan.VcPosition.IsUnknown() {
		vcPosition, err := utils.SafeInt32FromValue(plan.VcPosition)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("VcPosition value overflow: %s", err))
			return
		}
		deviceRequest.SetVcPosition(vcPosition)
	} else if plan.VcPosition.IsNull() {
		deviceRequest.SetVcPositionNil()
		if !state.VcPosition.IsNull() {
			// A member of a virtual chassis needs a position, so removing the
			// position takes the device out of it.
			deviceRequest.SetVirtualChassisNil()
		}
	}

	if !plan.VcPriority.IsNull() && !plan.VcPriority.IsUnknown() {
		vcPriority, err := utils.SafeInt32FromValue(plan.VcPriority)
		if err != nil {
			resp.Diagnostics.AddError("Invalid value", fmt.Sprintf("VcPriority value overflow: %s", err))
			return
		}
		deviceRequest.SetVcPriority(vcPriority)
	} else if plan.VcPriority.IsNull() {
		deviceRequest.SetVcPriorityNil()
	}

	// Store plan values for filter-to-owned pattern
	planTags := plan.Tags
	planCustomFields := plan.CustomFields

	// Set common fields with merge-aware custom fields handling
	// This preserves unmanaged custom fields during updates
	utils.ApplyDescriptiveFields(&deviceRequest, plan.Description, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, &deviceRequest, plan.Tags, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.ApplyCustomFieldsWithMerge(ctx, &deviceRequest, plan.CustomFields, state.CustomFields, &resp.Diagnostics)
	plan.setOwner(ctx, r.client, &deviceRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Call the API
	// PUT would reset virtual_chassis; see partialUpdate.
	patch := netbox.PatchedWritableDeviceRequest{AdditionalProperties: partialUpdate(&deviceRequest, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	clearLocalContextData(patch.AdditionalProperties, plan.LocalContextData, state.LocalContextData)
	device, httpResp, err := r.client.DcimAPI.DcimDevicesPartialUpdate(ctx, deviceIDInt).PatchedWritableDeviceRequest(patch).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating device",
			utils.FormatAPIError(fmt.Sprintf("update device ID %s", deviceID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update device", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Updated device", map[string]interface{}{
		"id":   device.GetId(),
		"name": device.GetName(),
	})

	// Map response to state
	r.mapDeviceToState(ctx, device, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, device.HasTags(), device.GetTags(), planTags)

	// Apply filter-to-owned pattern for custom fields:
	// Only return custom fields that the user declared in their config.
	// This prevents the framework from seeing extra fields from the API.
	// The ApplyCommonFieldsWithMerge already preserved unmanaged fields in the API,
	// we just don't expose them in state.
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, device.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)

	deviceAirflowManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	var configuredPlatform types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("platform"), &configuredPlatform)...)
	devicePlatformInherited.forget(ctx, !configuredPlatform.IsNull(), plan.Platform, resp.Private, &resp.Diagnostics)
	localContextDataManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	coolingMethodManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	plan.ownerApplied(ctx, device.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *DeviceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data DeviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	deviceID := data.ID.ValueString()
	var deviceIDInt int64
	deviceIDInt, err := utils.ParseID(deviceID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Device ID",
			fmt.Sprintf("Device ID must be a number, got: %s", deviceID),
		)
		return
	}
	tflog.Debug(ctx, "Deleting device", map[string]interface{}{
		"id": deviceID,
	})

	// Call the API
	httpResp, err := r.client.DcimAPI.DcimDevicesDestroy(ctx, deviceIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			// Already deleted
			tflog.Debug(ctx, "Device already deleted", map[string]interface{}{
				"id": deviceID,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting device",
			utils.FormatAPIError(fmt.Sprintf("delete device ID %s", deviceID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete device", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted device", map[string]interface{}{
		"id": deviceID,
	})
}

func (r *DeviceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		deviceIDInt, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError(
				"Invalid Device ID",
				fmt.Sprintf("Device ID must be a number, got: %s", parsed.ID),
			)
			return
		}

		device, httpResp, err := r.client.DcimAPI.DcimDevicesRetrieve(ctx, deviceIDInt).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error importing device",
				utils.FormatAPIError("read device", err, httpResp),
			)
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "import device", httpResp, http.StatusOK) {
			return
		}

		var data DeviceResourceModel
		data.Tags = types.SetNull(types.StringType)
		data.DeviceType = types.StringValue(fmt.Sprintf("%d", device.DeviceType.GetId()))
		data.Role = types.StringValue(fmt.Sprintf("%d", device.Role.GetId()))
		data.Site = types.StringValue(fmt.Sprintf("%d", device.Site.GetId()))
		if device.HasTenant() && device.Tenant.Get() != nil {
			data.Tenant = types.StringValue(fmt.Sprintf("%d", device.Tenant.Get().GetId()))
		}
		if device.HasPlatform() && device.Platform.Get() != nil {
			data.Platform = types.StringValue(fmt.Sprintf("%d", device.Platform.Get().GetId()))
		}
		if device.HasLocation() && device.Location.Get() != nil {
			data.Location = types.StringValue(fmt.Sprintf("%d", device.Location.Get().GetId()))
		}
		if device.HasRack() && device.Rack.Get() != nil {
			data.Rack = types.StringValue(fmt.Sprintf("%d", device.Rack.Get().GetId()))
		}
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
		data.LocalContextData = types.StringNull()

		r.mapDeviceToState(ctx, device, &data, &resp.Diagnostics)
		if resp.Diagnostics.HasError() {
			return
		}
		data.Airflow = types.StringNull() // Read adds it, and records that Terraform didn't set it.
		data.CoolingMethod = types.StringNull()
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, device.HasTags(), device.GetTags(), data.Tags)
		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, device.GetCustomFields(), &resp.Diagnostics)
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

	var data DeviceResourceModel
	data.ID = types.StringValue(req.ID)
	data.Tags = types.SetNull(types.StringType)
	data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)
	data.LocalContextData = types.StringNull()
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// mapDeviceToState maps a Device from the API to the Terraform state model.
func (r *DeviceResource) mapDeviceToState(ctx context.Context, device *netbox.Device, data *DeviceResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", device.GetId()))

	// Handle name
	if device.HasName() && device.Name.Get() != nil && *device.Name.Get() != "" {
		data.Name = types.StringValue(*device.Name.Get())
	} else if !data.Name.IsNull() {
		data.Name = types.StringNull()
	}

	// Handle device_type - preserve the original input value (slug or ID)
	data.DeviceType = utils.UpdateReferenceAttribute(data.DeviceType, device.DeviceType.GetSlug(), device.DeviceType.GetModel(), device.DeviceType.GetId())

	// References: keep the user's format (ID, name or slug) while it still names
	// the object NetBox reports; otherwise report the change so it shows as drift.
	data.Role = utils.UpdateReferenceAttribute(data.Role, device.Role.GetName(), device.Role.GetSlug(), device.Role.GetId())

	tenant := device.Tenant.Get()
	data.Tenant = utils.UpdateOptionalReferenceAttribute(data.Tenant, tenant != nil, tenant.GetName(), tenant.GetSlug(), tenant.GetId())

	if data.Platform.IsUnknown() {
		// Taken from the device type: report the ID, as an import does.
		data.Platform = types.StringNull()
	}
	platform := device.Platform.Get()
	data.Platform = utils.UpdateOptionalReferenceAttribute(data.Platform, platform != nil, platform.GetName(), platform.GetSlug(), platform.GetId())

	cluster := device.Cluster.Get()
	data.Cluster = utils.UpdateOptionalReferenceAttribute(data.Cluster, cluster != nil, cluster.GetName(), "", cluster.GetId())

	// Handle serial
	if device.HasSerial() && device.GetSerial() != "" {
		data.Serial = types.StringValue(device.GetSerial())
	} else if !data.Serial.IsNull() {
		data.Serial = types.StringNull()
	}

	// Handle asset_tag
	if device.HasAssetTag() && device.AssetTag.Get() != nil && *device.AssetTag.Get() != "" {
		data.AssetTag = types.StringValue(*device.AssetTag.Get())
	} else if !data.AssetTag.IsNull() {
		data.AssetTag = types.StringNull()
	}

	data.Site = utils.UpdateReferenceAttribute(data.Site, device.Site.GetName(), device.Site.GetSlug(), device.Site.GetId())

	if data.Location.IsUnknown() {
		// Taken from the rack: report the ID, as an import does.
		data.Location = types.StringNull()
	}
	location := device.Location.Get()
	data.Location = utils.UpdateOptionalReferenceAttribute(data.Location, location != nil, location.GetName(), location.GetSlug(), location.GetId())

	rack := device.Rack.Get()
	data.Rack = utils.UpdateOptionalReferenceAttribute(data.Rack, rack != nil, rack.GetName(), "", rack.GetId())

	// Handle position
	if device.HasPosition() && device.Position.Get() != nil {
		data.Position = types.Float64Value(*device.Position.Get())
	} else if !data.Position.IsNull() {
		data.Position = types.Float64Null()
	}

	// Handle face
	if device.HasFace() && device.Face != nil {
		data.Face = types.StringValue(string(device.Face.GetValue()))
	} else if !data.Face.IsNull() {
		data.Face = types.StringNull()
	}

	// Handle latitude
	if device.HasLatitude() && device.Latitude.Get() != nil {
		data.Latitude = types.Float64Value(*device.Latitude.Get())
	} else if !data.Latitude.IsNull() {
		data.Latitude = types.Float64Null()
	}

	// Handle longitude
	if device.HasLongitude() && device.Longitude.Get() != nil {
		data.Longitude = types.Float64Value(*device.Longitude.Get())
	} else if !data.Longitude.IsNull() {
		data.Longitude = types.Float64Null()
	}

	// Handle status - always set value since it's computed (defaults to 'active')
	if device.HasStatus() && device.Status != nil {
		data.Status = types.StringValue(string(device.Status.GetValue()))
	} else {
		// Set default value for computed field
		data.Status = types.StringValue("active")
	}

	data.Airflow = airflowFromAPI(device, data.Airflow)
	data.CoolingMethod = coolingChoiceFromAPI(device.CoolingMethod.Get().GetValue())

	// Handle vc_position
	if device.HasVcPosition() && device.VcPosition.Get() != nil {
		data.VcPosition = types.Int64Value(int64(*device.VcPosition.Get()))
	} else if !data.VcPosition.IsNull() {
		data.VcPosition = types.Int64Null()
	}

	// Handle vc_priority
	if device.HasVcPriority() && device.VcPriority.Get() != nil {
		data.VcPriority = types.Int64Value(int64(*device.VcPriority.Get()))
	} else if !data.VcPriority.IsNull() {
		data.VcPriority = types.Int64Null()
	}

	// Handle description
	if device.HasDescription() && device.GetDescription() != "" {
		data.Description = types.StringValue(device.GetDescription())
	} else if !data.Description.IsNull() {
		data.Description = types.StringNull()
	}

	// Handle comments
	if device.HasComments() && device.GetComments() != "" {
		data.Comments = types.StringValue(device.GetComments())
	} else if !data.Comments.IsNull() {
		data.Comments = types.StringNull()
	}

	// Report a template/platform changed or removed outside Terraform as drift.
	configTemplate := device.ConfigTemplate.Get()
	data.ConfigTemplate = utils.UpdateOptionalReferenceAttribute(data.ConfigTemplate, configTemplate != nil, configTemplate.GetName(), "", configTemplate.GetId())

	// Handle local context data
	if device.LocalContextData != nil {
		localContext, err := utils.JSONFromAPI(device.LocalContextData, data.LocalContextData)
		if err != nil {
			diags.AddError("Failed to serialize local_context_data", fmt.Sprintf("Unable to serialize local_context_data to JSON: %s", err))
			return
		}
		// An empty object that isn't configured is the same as no data.
		if localContext.ValueString() != "{}" || !data.LocalContextData.IsNull() {
			data.LocalContextData = localContext
		}
	} else {
		data.LocalContextData = types.StringNull()
	}

	// Handle custom fields using consolidated helper
	data.CustomFields = utils.PopulateCustomFieldsFromAPI(ctx, device.HasCustomFields(), device.GetCustomFields(), data.CustomFields, diags)
}
