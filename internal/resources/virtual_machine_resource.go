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
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &VirtualMachineResource{}
	_ resource.ResourceWithConfigure   = &VirtualMachineResource{}
	_ resource.ResourceWithImportState = &VirtualMachineResource{}
	_ resource.ResourceWithIdentity    = &VirtualMachineResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualMachineResource{}
)

// NewVirtualMachineResource returns a new Virtual Machine resource.
func NewVirtualMachineResource() resource.Resource {
	return &VirtualMachineResource{}
}

// VirtualMachineResource defines the resource implementation.
type VirtualMachineResource struct {
	ownedResource
}

// VirtualMachineResourceModel describes the resource data model.
type VirtualMachineResourceModel struct {
	ID                 types.String  `tfsdk:"id"`
	Name               types.String  `tfsdk:"name"`
	Status             types.String  `tfsdk:"status"`
	Site               types.String  `tfsdk:"site"`
	Cluster            types.String  `tfsdk:"cluster"`
	Role               types.String  `tfsdk:"role"`
	Tenant             types.String  `tfsdk:"tenant"`
	Platform           types.String  `tfsdk:"platform"`
	VirtualMachineType types.String  `tfsdk:"virtual_machine_type"`
	Device             types.String  `tfsdk:"device"`
	Serial             types.String  `tfsdk:"serial"`
	Vcpus              types.Float64 `tfsdk:"vcpus"`
	Memory             types.Int64   `tfsdk:"memory"`
	Disk               types.Int64   `tfsdk:"disk"`
	Description        types.String  `tfsdk:"description"`
	Comments           types.String  `tfsdk:"comments"`
	ConfigTemplate     types.String  `tfsdk:"config_template"`
	LocalContextData   types.String  `tfsdk:"local_context_data"`
	Tags               types.Set     `tfsdk:"tags"`
	CustomFields       types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VirtualMachineResource) Metadata(ctx context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_machine"
}

// Schema defines the schema for the resource.
func (r *VirtualMachineResource) Schema(ctx context.Context, req resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual machine in Netbox. Virtual machines represent virtualized compute instances that run on clusters or hypervisors.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The unique numeric ID of the virtual machine.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": nbschema.NameAttribute("virtual machine", 64),
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the virtual machine. Valid values are: " + choices.ExtensibleList(netbox.AllowedVirtualMachineStatusValueEnumValues) + ". Defaults to `active`.",
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString("active"),
			},
			"site":                 nbschema.ReferenceAttributeWithDiffSuppress("site", "ID or slug of the site where this virtual machine is located."),
			"cluster":              nbschema.ReferenceAttributeWithDiffSuppress("cluster", "ID or name of the cluster this virtual machine belongs to."),
			"role":                 nbschema.ReferenceAttributeWithDiffSuppress("device role", "ID or slug of the device role for this virtual machine."),
			"tenant":               nbschema.ReferenceAttributeWithDiffSuppress("tenant", "ID or slug of the tenant this virtual machine is assigned to."),
			"platform":             virtualMachinePlatformAttribute(),
			"virtual_machine_type": virtualMachineType.reference("ID, slug or name of the virtual machine type. NetBox gives a new virtual machine the platform, vCPUs and memory of its type if they aren't configured. It doesn't do that when the type of an existing virtual machine changes."),
			"device":               nbschema.ReferenceAttributeWithDiffSuppress("device", "ID or name of the device hosting this virtual machine."),
			"serial":               nbschema.SerialAttribute(),
			"vcpus": schema.Float64Attribute{
				MarkdownDescription: "The number of virtual CPUs allocated to this virtual machine." + inheritedFromVirtualMachineType,
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Float64{virtualMachineVcpusInherited.planModifier()},
				Validators:          []validator.Float64{float64validator.AtLeast(0)},
			},
			"memory": schema.Int64Attribute{
				MarkdownDescription: "The amount of memory (in MB) allocated to this virtual machine." + inheritedFromVirtualMachineType,
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
					virtualMachineMemoryInherited.planModifier(),
				},
				Validators: []validator.Int64{int64validator.AtLeast(0)},
			},
			"disk": schema.Int64Attribute{
				MarkdownDescription: "The total disk space (in MB) allocated to this virtual machine. Leave it out if the virtual machine has virtual disks (`netbox_virtual_disk`): NetBox then sets it to the sum of their sizes and rejects any other value. The attribute is null in that case; use the `netbox_virtual_machine` data source to read the sum.",
				Optional:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Int64{int64validator.AtLeast(0)},
			},
			"config_template":    nbschema.ReferenceAttributeWithDiffSuppress("config template", "ID or name of the config template assigned to this virtual machine."),
			"local_context_data": localContextDataAttribute("virtual machine"),
		},
	}

	// Add description and comments attributes
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("virtual machine"))

	// Add common metadata attributes (tags, custom_fields)
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

func (r *VirtualMachineResource) IdentitySchema(ctx context.Context, req resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure sets up the resource with the provider client.
func (r *VirtualMachineResource) Configure(ctx context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// mapVirtualMachineToState maps a VirtualMachine from the API to the Terraform state model.
func (r *VirtualMachineResource) mapVirtualMachineToState(vm *netbox.VirtualMachine, data *VirtualMachineResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", vm.GetId()))
	data.Name = types.StringValue(vm.GetName())

	// Status - always set since it's computed (defaults to "active")
	if vm.HasStatus() {
		data.Status = types.StringValue(string(vm.Status.GetValue()))
	} else {
		data.Status = types.StringValue("active")
	}

	// Site
	// Only populate site if it was originally configured (not null in the state/plan)
	// The API may return a site inherited from the cluster, but we shouldn't populate it
	// if the user didn't explicitly configure it
	if vm.Site.IsSet() && vm.Site.Get() != nil && !data.Site.IsNull() {
		siteObj := vm.Site.Get()
		data.Site = utils.UpdateReferenceAttribute(data.Site, siteObj.GetName(), siteObj.GetSlug(), siteObj.GetId())
	} else if data.Site.IsNull() {
		// Keep it null if it was null before (not configured by user)
		data.Site = types.StringNull()
	}

	// Cluster
	if vm.Cluster.IsSet() && vm.Cluster.Get() != nil {
		clusterObj := vm.Cluster.Get()
		data.Cluster = utils.UpdateReferenceAttribute(data.Cluster, clusterObj.GetName(), "", clusterObj.GetId())
	} else {
		data.Cluster = types.StringNull()
	}

	// Role
	if vm.Role.IsSet() && vm.Role.Get() != nil {
		roleObj := vm.Role.Get()
		data.Role = utils.UpdateReferenceAttribute(data.Role, roleObj.GetName(), roleObj.GetSlug(), roleObj.GetId())
	} else {
		data.Role = types.StringNull()
	}

	// Tenant
	if vm.Tenant.IsSet() && vm.Tenant.Get() != nil {
		tenantObj := vm.Tenant.Get()
		data.Tenant = utils.UpdateReferenceAttribute(data.Tenant, tenantObj.GetName(), tenantObj.GetSlug(), tenantObj.GetId())
	} else {
		data.Tenant = types.StringNull()
	}

	// Platform
	if data.Platform.IsUnknown() {
		// Taken from the virtual machine type: report the ID, as an import does.
		data.Platform = types.StringNull()
	}
	if vm.Platform.IsSet() && vm.Platform.Get() != nil {
		platformObj := vm.Platform.Get()
		data.Platform = utils.UpdateReferenceAttribute(data.Platform, platformObj.GetName(), platformObj.GetSlug(), platformObj.GetId())
	} else {
		data.Platform = types.StringNull()
	}

	// Virtual machine type
	vmType := vm.VirtualMachineType.Get()
	data.VirtualMachineType = utils.UpdateOptionalReferenceAttribute(data.VirtualMachineType, vmType != nil, vmType.GetName(), vmType.GetSlug(), vmType.GetId())

	// Device
	if vm.Device.IsSet() && vm.Device.Get() != nil {
		deviceObj := vm.Device.Get()
		data.Device = utils.UpdateReferenceAttribute(data.Device, deviceObj.GetName(), "", deviceObj.GetId())
	} else {
		data.Device = types.StringNull()
	}

	// Serial
	data.Serial = utils.NullableStringFromAPI(vm.Serial != nil, func() string { return *vm.Serial }, data.Serial)

	// Vcpus
	if vm.Vcpus.IsSet() && vm.Vcpus.Get() != nil {
		data.Vcpus = types.Float64Value(*vm.Vcpus.Get())
	} else {
		data.Vcpus = types.Float64Null()
	}

	// Memory
	if vm.Memory.IsSet() && vm.Memory.Get() != nil {
		data.Memory = types.Int64Value(int64(*vm.Memory.Get()))
	} else {
		data.Memory = types.Int64Null()
	}

	// Disk. NetBox sets it to the total size of the virtual disks, if there are
	// any. That is not a change to report unless the configuration sets it too.
	calculated := data.Disk.IsNull() && vm.GetVirtualDiskCount() > 0
	if disk := vm.Disk.Get(); disk != nil && !calculated {
		data.Disk = types.Int64Value(int64(*disk))
	} else {
		data.Disk = types.Int64Null()
	}

	// Description
	if vm.HasDescription() && vm.GetDescription() != "" {
		data.Description = types.StringValue(vm.GetDescription())
	} else {
		data.Description = types.StringNull()
	}

	// Comments
	if vm.HasComments() && vm.GetComments() != "" {
		data.Comments = types.StringValue(vm.GetComments())
	} else {
		data.Comments = types.StringNull()
	}

	// Config template
	if vm.ConfigTemplate.IsSet() && vm.ConfigTemplate.Get() != nil {
		configTemplateObj := vm.ConfigTemplate.Get()
		data.ConfigTemplate = utils.UpdateReferenceAttribute(data.ConfigTemplate, configTemplateObj.GetName(), "", configTemplateObj.GetId())
	} else {
		data.ConfigTemplate = types.StringNull()
	}

	// Local context data
	if vm.LocalContextData != nil {
		localContext, err := utils.JSONFromAPI(vm.LocalContextData, data.LocalContextData)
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

	// Tags and custom fields are now handled in Create/Read/Update with filter-to-owned pattern
}

// buildVirtualMachineRequest builds a WritableVirtualMachineRequest from the resource model.
func (r *VirtualMachineResource) buildVirtualMachineRequest(ctx context.Context, data *VirtualMachineResourceModel, diags *diag.Diagnostics) *netbox.WritableVirtualMachineRequest {
	vmRequest := &netbox.WritableVirtualMachineRequest{
		Name: data.Name.ValueString(),
	}

	// Status
	if utils.IsSet(data.Status) {
		status := netbox.VirtualMachineStatusValue(data.Status.ValueString())
		vmRequest.Status = &status
	}

	// Site
	if utils.IsSet(data.Site) {
		site, siteDiags := netboxlookup.LookupSite(ctx, r.client, data.Site.ValueString())
		diags.Append(siteDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Site = *netbox.NewNullableInt64(site)
	}

	// Cluster
	if utils.IsSet(data.Cluster) {
		cluster, clusterDiags := netboxlookup.LookupCluster(ctx, r.client, data.Cluster.ValueString())
		diags.Append(clusterDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Cluster = *netbox.NewNullableInt64(cluster)
	}

	// Role
	if utils.IsSet(data.Role) {
		role, roleDiags := netboxlookup.LookupDeviceRole(ctx, r.client, data.Role.ValueString())
		diags.Append(roleDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Role = *netbox.NewNullableInt64(role)
	}

	// Tenant
	if utils.IsSet(data.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, data.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Tenant = *netbox.NewNullableInt64(tenant)
	}

	// Platform
	if utils.IsSet(data.Platform) {
		platform, platformDiags := netboxlookup.LookupPlatform(ctx, r.client, data.Platform.ValueString())
		diags.Append(platformDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Platform = *netbox.NewNullableInt64(platform)
	}

	// Virtual machine type
	setReference(ctx, r.client, &vmRequest.VirtualMachineType, data.VirtualMachineType, types.StringNull(), netboxlookup.LookupVirtualMachineType, diags)

	// Device
	if utils.IsSet(data.Device) {
		device, deviceDiags := netboxlookup.LookupDevice(ctx, r.client, data.Device.ValueString())
		diags.Append(deviceDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Device = *netbox.NewNullableInt64(device)
	}

	// Serial
	if utils.IsSet(data.Serial) {
		serial := data.Serial.ValueString()
		vmRequest.Serial = &serial
	}

	// Vcpus
	if utils.IsSet(data.Vcpus) {
		vcpus := data.Vcpus.ValueFloat64()
		vmRequest.Vcpus = *netbox.NewNullableFloat64(&vcpus)
	}

	// Memory
	if utils.IsSet(data.Memory) {
		memory, err := utils.SafeInt32FromValue(data.Memory)
		if err != nil {
			diags.AddError("Invalid memory value", fmt.Sprintf("Memory value overflow: %s", err))
			return nil
		}
		vmRequest.Memory = *netbox.NewNullableInt32(&memory)
	}

	// Disk
	if utils.IsSet(data.Disk) {
		disk, err := utils.SafeInt32FromValue(data.Disk)
		if err != nil {
			diags.AddError("Invalid disk value", fmt.Sprintf("Disk value overflow: %s", err))
			return nil
		}
		vmRequest.Disk = *netbox.NewNullableInt32(&disk)
	}

	// Config template
	if utils.IsSet(data.ConfigTemplate) {
		configTemplate, configTemplateDiags := netboxlookup.LookupConfigTemplate(ctx, r.client, data.ConfigTemplate.ValueString())
		diags.Append(configTemplateDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.ConfigTemplate = *netbox.NewNullableInt64(configTemplate)
	}

	// Local context data
	if utils.IsSet(data.LocalContextData) {
		var localContext interface{}
		if err := json.Unmarshal([]byte(data.LocalContextData.ValueString()), &localContext); err != nil {
			diags.AddError("Invalid local_context_data", fmt.Sprintf("local_context_data must be valid JSON: %s", err))
			return nil
		}
		vmRequest.LocalContextData = localContext
	}

	// Set common fields (description, comments, tags, custom_fields)
	utils.ApplyDescription(vmRequest, data.Description)
	utils.ApplyComments(vmRequest, data.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, vmRequest, data.Tags, diags)
	utils.ApplyCustomFields(ctx, vmRequest, data.CustomFields, diags)
	if diags.HasError() {
		return nil
	}
	return vmRequest
}

// buildVirtualMachineRequestWithState builds a WritableVirtualMachineRequest with merge-aware custom fields.
func (r *VirtualMachineResource) buildVirtualMachineRequestWithState(ctx context.Context, plan *VirtualMachineResourceModel, state *VirtualMachineResourceModel, diags *diag.Diagnostics) *netbox.WritableVirtualMachineRequest {
	vmRequest := &netbox.WritableVirtualMachineRequest{
		Name: plan.Name.ValueString(),
	}

	// Status
	if utils.IsSet(plan.Status) {
		status := netbox.VirtualMachineStatusValue(plan.Status.ValueString())
		vmRequest.Status = &status
	} else {
		// Clear status when removed (will revert to default "active")
		status := netbox.VirtualMachineStatusValue("")
		vmRequest.Status = &status
	}

	// Site
	if utils.IsSet(plan.Site) {
		site, siteDiags := netboxlookup.LookupSite(ctx, r.client, plan.Site.ValueString())
		diags.Append(siteDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Site = *netbox.NewNullableInt64(site)
	} else if plan.Site.IsNull() && (state == nil || !state.Site.IsNull() || !plan.Cluster.Equal(state.Cluster)) {
		// NetBox then takes the site from the cluster. Otherwise the site isn't
		// Terraform's, and no plan shows it.
		vmRequest.SetSiteNil()
	}

	// Cluster
	if utils.IsSet(plan.Cluster) {
		cluster, clusterDiags := netboxlookup.LookupCluster(ctx, r.client, plan.Cluster.ValueString())
		diags.Append(clusterDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Cluster = *netbox.NewNullableInt64(cluster)
	} else if plan.Cluster.IsNull() {
		vmRequest.SetClusterNil()
	}

	// Role
	if utils.IsSet(plan.Role) {
		role, roleDiags := netboxlookup.LookupDeviceRole(ctx, r.client, plan.Role.ValueString())
		diags.Append(roleDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Role = *netbox.NewNullableInt64(role)
	} else if plan.Role.IsNull() {
		vmRequest.SetRoleNil()
	}

	// Tenant
	if utils.IsSet(plan.Tenant) {
		tenant, tenantDiags := netboxlookup.LookupTenant(ctx, r.client, plan.Tenant.ValueString())
		diags.Append(tenantDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Tenant = *netbox.NewNullableInt64(tenant)
	} else if plan.Tenant.IsNull() {
		vmRequest.SetTenantNil()
	}

	// Platform
	if utils.IsSet(plan.Platform) {
		platform, platformDiags := netboxlookup.LookupPlatform(ctx, r.client, plan.Platform.ValueString())
		diags.Append(platformDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Platform = *netbox.NewNullableInt64(platform)
	} else if plan.Platform.IsNull() {
		vmRequest.SetPlatformNil()
	}

	// Virtual machine type
	setReference(ctx, r.client, &vmRequest.VirtualMachineType, plan.VirtualMachineType, state.VirtualMachineType, netboxlookup.LookupVirtualMachineType, diags)

	// Device
	if utils.IsSet(plan.Device) {
		device, deviceDiags := netboxlookup.LookupDevice(ctx, r.client, plan.Device.ValueString())
		diags.Append(deviceDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.Device = *netbox.NewNullableInt64(device)
	} else if plan.Device.IsNull() {
		vmRequest.SetDeviceNil()
	}

	// Serial
	if utils.IsSet(plan.Serial) {
		serial := plan.Serial.ValueString()
		vmRequest.Serial = &serial
	} else if plan.Serial.IsNull() {
		vmRequest.SetSerial("")
	}

	// Vcpus
	if utils.IsSet(plan.Vcpus) {
		vcpus := plan.Vcpus.ValueFloat64()
		vmRequest.Vcpus = *netbox.NewNullableFloat64(&vcpus)
	} else {
		// Clear vcpus when removed
		vmRequest.Vcpus = *netbox.NewNullableFloat64(nil)
	}

	// Memory
	if utils.IsSet(plan.Memory) {
		memory, err := utils.SafeInt32FromValue(plan.Memory)
		if err != nil {
			diags.AddError("Invalid memory value", fmt.Sprintf("Memory value overflow: %s", err))
			return nil
		}
		vmRequest.Memory = *netbox.NewNullableInt32(&memory)
	} else {
		// Clear memory when removed
		vmRequest.Memory = *netbox.NewNullableInt32(nil)
	}

	// Disk
	if utils.IsSet(plan.Disk) {
		disk, err := utils.SafeInt32FromValue(plan.Disk)
		if err != nil {
			diags.AddError("Invalid disk value", fmt.Sprintf("Disk value overflow: %s", err))
			return nil
		}
		vmRequest.Disk = *netbox.NewNullableInt32(&disk)
	} // Update clears it when removed

	// Config template
	if utils.IsSet(plan.ConfigTemplate) {
		configTemplate, configTemplateDiags := netboxlookup.LookupConfigTemplate(ctx, r.client, plan.ConfigTemplate.ValueString())
		diags.Append(configTemplateDiags...)
		if diags.HasError() {
			return nil
		}
		vmRequest.ConfigTemplate = *netbox.NewNullableInt64(configTemplate)
	} else if plan.ConfigTemplate.IsNull() {
		vmRequest.SetConfigTemplateNil()
	}

	// Local context data

	if utils.IsSet(plan.LocalContextData) {
		var localContext interface{}
		if err := json.Unmarshal([]byte(plan.LocalContextData.ValueString()), &localContext); err != nil {
			diags.AddError("Invalid local_context_data", fmt.Sprintf("local_context_data must be valid JSON: %s", err))
			return nil
		}
		vmRequest.LocalContextData = localContext
	}

	// Apply description and comments
	utils.ApplyDescriptiveFields(vmRequest, plan.Description, plan.Comments)

	// Apply tags
	utils.ApplyTagsFromSlugs(ctx, r.client, vmRequest, plan.Tags, diags)
	if diags.HasError() {
		return nil
	}

	// Apply custom fields with merge (merge-aware)
	utils.ApplyCustomFieldsWithMerge(ctx, vmRequest, plan.CustomFields, state.CustomFields, diags)
	if diags.HasError() {
		return nil
	}

	return vmRequest
}

// Create creates a new virtual machine resource.
func (r *VirtualMachineResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualMachineResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating virtual machine", map[string]interface{}{
		"name": data.Name.ValueString(),
	})

	// Build the VM request
	vmRequest := r.buildVirtualMachineRequest(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.setOwner(ctx, r.client, &vmRequest.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Call the API
	vm, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesCreate(ctx).WritableVirtualMachineRequest(*vmRequest).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error creating virtual machine",
			utils.FormatAPIError("create virtual machine", err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create virtual machine", httpResp, http.StatusCreated) {
		return
	}
	tflog.Debug(ctx, "Created virtual machine", map[string]interface{}{
		"id":   vm.GetId(),
		"name": vm.GetName(),
	})

	// Save plan state for filter-to-owned pattern
	planTags := data.Tags
	planCustomFields := data.CustomFields

	planned := data

	// Map response to state
	r.mapVirtualMachineToState(vm, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags and custom_fields
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, vm.HasTags(), vm.GetTags(), planTags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, vm.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	localContextDataManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	virtualMachineType.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	virtualMachinePlatformInherited.recordCreated(ctx, planned.Platform, data.Platform, resp.Private, &resp.Diagnostics)
	virtualMachineVcpusInherited.recordCreated(ctx, planned.Vcpus, data.Vcpus, resp.Private, &resp.Diagnostics)
	virtualMachineMemoryInherited.recordCreated(ctx, planned.Memory, data.Memory, resp.Private, &resp.Diagnostics)
	data.ownerApplied(ctx, vm.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualMachineResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualMachineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vmID := data.ID.ValueString()
	var vmIDInt int64
	vmIDInt, err := utils.ParseID(vmID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Virtual Machine ID",
			fmt.Sprintf("Virtual Machine ID must be a number, got: %s", vmID),
		)
		return
	}
	tflog.Debug(ctx, "Reading virtual machine", map[string]interface{}{
		"id": vmID,
	})

	// Call the API
	vm, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, vmIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			tflog.Debug(ctx, "Virtual machine not found, removing from state", map[string]interface{}{
				"id": vmID,
			})
			utils.RemoveMissingResource(ctx, req, resp)
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error reading virtual machine",
			utils.FormatAPIError(fmt.Sprintf("read virtual machine ID %s", vmID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read virtual machine", httpResp, http.StatusOK) {
		return
	}

	// Save state for filter-to-owned pattern
	stateTags := data.Tags
	originalLocalContext := data.LocalContextData
	originalType := data.VirtualMachineType
	stateCustomFields := data.CustomFields

	// Map response to state
	r.mapVirtualMachineToState(vm, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Preserve null/empty state values for tags and custom_fields; on import, populate from API
	if stateTags.IsUnknown() {
		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, vm.HasTags(), vm.GetTags(), stateTags)
	} else {
		data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, vm.HasTags(), vm.GetTags(), stateTags)
	}
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, stateCustomFields, vm.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(data.ID.ValueString()), data.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	localContextDataManaged.recordRead(ctx, originalLocalContext, data.LocalContextData, resp.Private, &resp.Diagnostics)
	virtualMachineType.recordRead(ctx, originalType, data.VirtualMachineType, resp.Private, &resp.Diagnostics)
	forgetVirtualMachineDefaults(ctx, &VirtualMachineResourceModel{}, &data, resp.Private, &resp.Diagnostics)
	data.ownerRead(ctx, vm.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state.
func (r *VirtualMachineResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	// Read both state and plan for merge-aware custom fields
	var state, plan VirtualMachineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vmID := plan.ID.ValueString()
	var vmIDInt int64
	vmIDInt, err := utils.ParseID(vmID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Virtual Machine ID",
			fmt.Sprintf("Virtual Machine ID must be a number, got: %s", vmID),
		)
		return
	}
	tflog.Debug(ctx, "Updating virtual machine", map[string]interface{}{
		"id":   vmID,
		"name": plan.Name.ValueString(),
	})

	// Build the VM request with state for merge-aware custom fields
	vmRequest := r.buildVirtualMachineRequestWithState(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Clear disk when removed, unless NetBox calculates it from the virtual disks:
	// it would accept the null and lose the total.
	if plan.Disk.IsNull() && !state.Disk.IsNull() {
		current, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, vmIDInt).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError(
				"Error updating virtual machine",
				utils.FormatAPIError(fmt.Sprintf("read virtual machine ID %s", vmID), err, httpResp),
			)
			return
		}
		if current.GetVirtualDiskCount() == 0 {
			vmRequest.Disk = *netbox.NewNullableInt32(nil)
		}
	}

	plan.setOwner(ctx, r.client, &vmRequest.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	// Call the API
	// PUT would reset virtual_machine_type (NetBox 4.7); see partialUpdate.
	patch := netbox.PatchedWritableVirtualMachineRequest{AdditionalProperties: partialUpdate(vmRequest, &resp.Diagnostics)}
	if resp.Diagnostics.HasError() {
		return
	}
	clearLocalContextData(patch.AdditionalProperties, plan.LocalContextData, state.LocalContextData)
	vm, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesPartialUpdate(ctx, vmIDInt).PatchedWritableVirtualMachineRequest(patch).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError(
			"Error updating virtual machine",
			utils.FormatAPIError(fmt.Sprintf("update virtual machine ID %s", vmID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update virtual machine", httpResp, http.StatusOK) {
		return
	}
	tflog.Debug(ctx, "Updated virtual machine", map[string]interface{}{
		"id":   vm.GetId(),
		"name": vm.GetName(),
	})

	// Save plan state for filter-to-owned pattern
	planTags := plan.Tags
	planCustomFields := plan.CustomFields

	// Map response to state
	r.mapVirtualMachineToState(vm, &plan, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	// Apply filter-to-owned pattern for tags and custom_fields
	plan.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, vm.HasTags(), vm.GetTags(), planTags)
	plan.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, planCustomFields, vm.GetCustomFields(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	utils.SetIdentityCustomFields(ctx, resp.Identity, types.StringValue(plan.ID.ValueString()), plan.CustomFields, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	localContextDataManaged.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	virtualMachineType.recordApplied(ctx, req.Config, resp.Private, &resp.Diagnostics)
	var config VirtualMachineResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	forgetVirtualMachineDefaults(ctx, &config, &plan, resp.Private, &resp.Diagnostics)
	plan.ownerApplied(ctx, vm.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state.
func (r *VirtualMachineResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualMachineResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Parse the ID
	vmID := data.ID.ValueString()
	var vmIDInt int64
	vmIDInt, err := utils.ParseID(vmID)
	if err != nil {
		resp.Diagnostics.AddError(
			"Invalid Virtual Machine ID",
			fmt.Sprintf("Virtual Machine ID must be a number, got: %s", vmID),
		)
		return
	}
	tflog.Debug(ctx, "Deleting virtual machine", map[string]interface{}{
		"id": vmID,
	})

	// Call the API
	httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesDestroy(ctx, vmIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() {
			// Already deleted, consider success
			tflog.Debug(ctx, "Virtual machine already deleted", map[string]interface{}{
				"id": vmID,
			})
		}) {
			return
		}
		resp.Diagnostics.AddError(
			"Error deleting virtual machine",
			utils.FormatAPIError(fmt.Sprintf("delete virtual machine ID %s", vmID), err, httpResp),
		)
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "delete virtual machine", httpResp, http.StatusNoContent) {
		return
	}
	tflog.Debug(ctx, "Deleted virtual machine", map[string]interface{}{
		"id": vmID,
	})
}

// ImportState imports an existing resource into Terraform.
func (r *VirtualMachineResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics); ok {
		if resp.Diagnostics.HasError() {
			return
		}
		if parsed.ID == "" {
			resp.Diagnostics.AddError("Invalid import identity", "Identity id must be provided")
			return
		}

		vmIDInt, err := utils.ParseID(parsed.ID)
		if err != nil {
			resp.Diagnostics.AddError("Invalid Virtual Machine ID", fmt.Sprintf("Virtual Machine ID must be a number, got: %s", parsed.ID))
			return
		}

		vm, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, vmIDInt).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			resp.Diagnostics.AddError("Error importing virtual machine", utils.FormatAPIError(fmt.Sprintf("read virtual machine ID %s", parsed.ID), err, httpResp))
			return
		}
		if !utils.ValidateStatusCode(&resp.Diagnostics, "read virtual machine", httpResp, http.StatusOK) {
			return
		}

		var data VirtualMachineResourceModel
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

		data.Site = r.importedSite(ctx, vm)
		r.mapVirtualMachineToState(vm, &data, &resp.Diagnostics)
		data.VirtualMachineType = types.StringNull() // Read adds it, and records that Terraform didn't set it.
		if resp.Diagnostics.HasError() {
			return
		}

		data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(vm.GetTags()) > 0, vm.GetTags(), types.SetNull(types.StringType))

		if parsed.HasCustomFields {
			data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, vm.GetCustomFields(), &resp.Diagnostics)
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

	vmIDInt, err := utils.ParseID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Virtual Machine ID", fmt.Sprintf("Virtual Machine ID must be a number, got: %s", req.ID))
		return
	}

	vm, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachinesRetrieve(ctx, vmIDInt).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error importing virtual machine", utils.FormatAPIError(fmt.Sprintf("read virtual machine ID %s", req.ID), err, httpResp))
		return
	}

	var data VirtualMachineResourceModel
	data.CustomFields = types.SetNull(utils.GetCustomFieldsAttributeType().ElemType)

	data.Site = r.importedSite(ctx, vm)
	r.mapVirtualMachineToState(vm, &data, &resp.Diagnostics)
	data.VirtualMachineType = types.StringNull() // Read adds it, and records that Terraform didn't set it.
	if resp.Diagnostics.HasError() {
		return
	}

	data.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(vm.GetTags()) > 0, vm.GetTags(), types.SetNull(types.StringType))

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
