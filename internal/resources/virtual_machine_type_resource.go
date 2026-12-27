package resources

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.Resource                = &VirtualMachineTypeResource{}
	_ resource.ResourceWithConfigure   = &VirtualMachineTypeResource{}
	_ resource.ResourceWithImportState = &VirtualMachineTypeResource{}
	_ resource.ResourceWithIdentity    = &VirtualMachineTypeResource{}
	_ resource.ResourceWithModifyPlan  = &VirtualMachineTypeResource{}
)

// NewVirtualMachineTypeResource returns a new virtual machine type resource.
func NewVirtualMachineTypeResource() resource.Resource {
	return &VirtualMachineTypeResource{}
}

// VirtualMachineTypeResource defines the resource implementation.
type VirtualMachineTypeResource struct {
	client *netbox.APIClient
}

// VirtualMachineTypeResourceModel describes the resource data model.
type VirtualMachineTypeResourceModel struct {
	ID              types.String  `tfsdk:"id"`
	Name            types.String  `tfsdk:"name"`
	Slug            types.String  `tfsdk:"slug"`
	DefaultPlatform types.String  `tfsdk:"default_platform"`
	DefaultVcpus    types.Float64 `tfsdk:"default_vcpus"`
	DefaultMemory   types.Int64   `tfsdk:"default_memory"`
	Description     types.String  `tfsdk:"description"`
	Comments        types.String  `tfsdk:"comments"`
	Tags            types.Set     `tfsdk:"tags"`
	CustomFields    types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the resource type name.
func (r *VirtualMachineTypeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_machine_type"
}

// Schema defines the schema for the resource.
func (r *VirtualMachineTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a virtual machine type in NetBox. A type has default values for new virtual machines; assign it with the `virtual_machine_type` attribute of `netbox_virtual_machine`. NetBox uses the defaults only when it creates a virtual machine, so changing them doesn't change existing ones. NetBox doesn't delete a type that virtual machines still have. Requires NetBox 4.6 or later.",
		Attributes: map[string]schema.Attribute{
			"id":               nbschema.IDAttribute("virtual machine type"),
			"name":             nbschema.NameAttribute("virtual machine type", 100),
			"slug":             nbschema.SlugAttribute("virtual machine type"),
			"default_platform": nbschema.ReferenceAttributeWithDiffSuppress("platform", "ID or slug of the platform of new virtual machines that don't set `platform`."),
			"default_vcpus": schema.Float64Attribute{
				MarkdownDescription: "The number of virtual CPUs of new virtual machines that don't set `vcpus`, at least 0.01.",
				Optional:            true,
				Validators:          []validator.Float64{float64validator.AtLeast(0.01)},
			},
			"default_memory": schema.Int64Attribute{
				MarkdownDescription: "The amount of memory (in MB) of new virtual machines that don't set `memory`.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(0, math.MaxInt32)},
			},
		},
	}
	maps.Copy(resp.Schema.Attributes, nbschema.CommonDescriptiveAttributes("virtual machine type"))
	resp.Schema.Attributes["tags"] = nbschema.TagsSlugAttribute()
	resp.Schema.Attributes["owner"] = ownerAttribute()
	resp.Schema.Attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
}

// IdentitySchema defines the identity used for imports.
func (r *VirtualMachineTypeResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *VirtualMachineTypeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without virtual machine types.
func (r *VirtualMachineTypeResource) ModifyPlan(_ context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.VirtualMachineTypes, "name", req, resp)
}

// Create creates the resource and sets the initial Terraform state.
func (r *VirtualMachineTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data VirtualMachineTypeResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, &data, &VirtualMachineTypeResourceModel{}, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating virtual machine type", map[string]interface{}{"name": data.Name.ValueString()})
	data.setOwner(ctx, r.client, &request.Owner, types.StringNull(), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachineTypesCreate(ctx).VirtualMachineTypeRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating virtual machine type", utils.FormatAPIError("create virtual machine type", err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create virtual machine type", httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *VirtualMachineTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data VirtualMachineTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachineTypesRetrieve(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading virtual machine type", utils.FormatAPIError(fmt.Sprintf("read virtual machine type ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read virtual machine type", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, data.ID, data.CustomFields, &resp.Diagnostics)
	data.ownerRead(ctx, object.Owner, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *VirtualMachineTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan VirtualMachineTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(plan.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	request := r.buildRequest(ctx, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating virtual machine type", map[string]interface{}{"id": id, "name": plan.Name.ValueString()})
	plan.setOwner(ctx, r.client, &request.Owner, state.Owner, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachineTypesUpdate(ctx, id).VirtualMachineTypeRequest(*request).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating virtual machine type", utils.FormatAPIError(fmt.Sprintf("update virtual machine type ID %d", id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update virtual machine type", httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	utils.SetIdentityCustomFields(ctx, resp.Identity, plan.ID, plan.CustomFields, &resp.Diagnostics)
	plan.ownerApplied(ctx, object.Owner, req.Config, resp.Private, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *VirtualMachineTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data VirtualMachineTypeResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := utils.ParseID(data.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	tflog.Debug(ctx, "Deleting virtual machine type", map[string]interface{}{"id": id})
	httpResp, err := r.client.VirtualizationAPI.VirtualizationVirtualMachineTypesDestroy(ctx, id).Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting virtual machine type", utils.FormatAPIError(fmt.Sprintf("delete virtual machine type ID %d", id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete virtual machine type", httpResp, http.StatusNoContent)
}

// ImportState imports an existing virtual machine type by ID or identity.
func (r *VirtualMachineTypeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, "virtual machine type", func(ctx context.Context, id int64) (*netbox.VirtualMachineType, *http.Response, error) {
		return r.client.VirtualizationAPI.VirtualizationVirtualMachineTypesRetrieve(ctx, id).Execute()
	}, req, resp)
}

// buildRequest builds the request of Create, where the state is empty, or Update.
func (r *VirtualMachineTypeResource) buildRequest(ctx context.Context, plan, state *VirtualMachineTypeResourceModel, diags *diag.Diagnostics) *netbox.VirtualMachineTypeRequest {
	request := netbox.NewVirtualMachineTypeRequest(plan.Name.ValueString(), plan.Slug.ValueString())
	setReference(ctx, r.client, &request.DefaultPlatform, plan.DefaultPlatform, state.DefaultPlatform, netboxlookup.LookupPlatform, diags)
	if utils.IsSet(plan.DefaultVcpus) {
		request.SetDefaultVcpus(plan.DefaultVcpus.ValueFloat64())
	} else {
		request.SetDefaultVcpusNil()
	}
	if utils.IsSet(plan.DefaultMemory) {
		request.SetDefaultMemory(int32(plan.DefaultMemory.ValueInt64())) //nolint:gosec // The validator limits it.
	} else {
		request.SetDefaultMemoryNil()
	}
	utils.ApplyDescription(request, plan.Description)
	utils.ApplyComments(request, plan.Comments)
	utils.ApplyTagsFromSlugs(ctx, r.client, request, plan.Tags, diags)
	utils.ApplyCustomFieldsWithMerge(ctx, request, plan.CustomFields, state.CustomFields, diags)
	return request
}

// mapToState maps a virtual machine type from the API to the Terraform state model.
func (r *VirtualMachineTypeResource) mapToState(ctx context.Context, object *netbox.VirtualMachineType, data *VirtualMachineTypeResourceModel, diags *diag.Diagnostics) {
	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.Slug = types.StringValue(object.GetSlug())
	platform := object.DefaultPlatform.Get()
	data.DefaultPlatform = utils.UpdateOptionalReferenceAttribute(data.DefaultPlatform, platform != nil, platform.GetName(), platform.GetSlug(), platform.GetId())
	data.DefaultVcpus = types.Float64PointerValue(object.DefaultVcpus.Get())
	data.DefaultMemory = types.Int64Null()
	if memory := object.DefaultMemory.Get(); memory != nil {
		data.DefaultMemory = types.Int64Value(int64(*memory))
	}
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, object.HasTags(), object.GetTags(), data.Tags)
	data.CustomFields = utils.PopulateCustomFieldsFilteredToOwned(ctx, data.CustomFields, object.GetCustomFields(), diags)
}
