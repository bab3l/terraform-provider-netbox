package datasources

import (
	"context"
	"fmt"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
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
	_ datasource.DataSource              = &VirtualMachineTypeDataSource{}
	_ datasource.DataSourceWithConfigure = &VirtualMachineTypeDataSource{}
)

// NewVirtualMachineTypeDataSource returns a new virtual machine type data source.
func NewVirtualMachineTypeDataSource() datasource.DataSource {
	return &VirtualMachineTypeDataSource{}
}

// VirtualMachineTypeDataSource defines the data source implementation.
type VirtualMachineTypeDataSource struct {
	client *netbox.APIClient
}

// VirtualMachineTypeDataSourceModel describes the data source data model.
type VirtualMachineTypeDataSourceModel struct {
	ID                types.String  `tfsdk:"id"`
	Name              types.String  `tfsdk:"name"`
	Slug              types.String  `tfsdk:"slug"`
	DisplayName       types.String  `tfsdk:"display_name"`
	DefaultPlatform   types.String  `tfsdk:"default_platform"`
	DefaultPlatformID types.String  `tfsdk:"default_platform_id"`
	DefaultVcpus      types.Float64 `tfsdk:"default_vcpus"`
	DefaultMemory     types.Int64   `tfsdk:"default_memory"`
	Description       types.String  `tfsdk:"description"`
	Comments          types.String  `tfsdk:"comments"`
	Tags              types.List    `tfsdk:"tags"`
	CustomFields      types.Set     `tfsdk:"custom_fields"`
	OwnerModel
}

// Metadata returns the data source type name.
func (d *VirtualMachineTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_virtual_machine_type"
}

// Schema defines the schema for the data source.
func (d *VirtualMachineTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a virtual machine type in NetBox, by ID, slug or name. Requires NetBox 4.6 or later.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the virtual machine type. Either `id`, `slug` or `name` must be specified.",
				Optional:            true,
				Computed:            true,
				Validators: []validator.String{
					stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("slug"), path.MatchRoot("name")),
				},
			},
			"name":                nbschema.DSNameAttribute("virtual machine type"),
			"slug":                nbschema.DSSlugAttribute("virtual machine type"),
			"default_platform":    nbschema.DSComputedStringAttribute("The name of the default platform of new virtual machines."),
			"default_platform_id": nbschema.DSComputedStringAttribute("The ID of the default platform of new virtual machines."),
			"default_vcpus":       nbschema.DSComputedFloat64Attribute("The default number of virtual CPUs of new virtual machines."),
			"default_memory":      nbschema.DSComputedInt64Attribute("The default amount of memory (in MB) of new virtual machines."),
			"display_name":        nbschema.DSComputedStringAttribute("The display name of the virtual machine type."),
			"description":         nbschema.DSComputedStringAttribute("The description of the virtual machine type."),
			"comments":            nbschema.DSComputedStringAttribute("Comments for the virtual machine type."),
			"tags": schema.ListAttribute{
				MarkdownDescription: "The slugs of the tags assigned to the virtual machine type.",
				Computed:            true,
				ElementType:         types.StringType,
			},
			"custom_fields": nbschema.DSCustomFieldsAttribute(),
		},
	}
	addOwnerAttributes(resp.Schema.Attributes)
}

// Configure adds the provider configured client to the data source.
func (d *VirtualMachineTypeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *VirtualMachineTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data VirtualMachineTypeDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if utils.IsSet(data.ID) {
		lookup = path.Root("id")
	} else if utils.IsSet(data.Slug) {
		lookup = path.Root("slug")
	}
	if !netboxversion.Require(d.client, netboxversion.VirtualMachineTypes, lookup, &resp.Diagnostics) {
		return
	}
	object := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	data.ID = types.StringValue(fmt.Sprintf("%d", object.GetId()))
	data.Name = types.StringValue(object.GetName())
	data.DisplayName = types.StringValue(object.GetDisplay())
	data.Slug = types.StringValue(object.GetSlug())
	if platform := object.DefaultPlatform.Get(); platform != nil {
		data.DefaultPlatform = types.StringValue(platform.GetName())
		data.DefaultPlatformID = types.StringValue(fmt.Sprintf("%d", platform.GetId()))
	}
	data.DefaultVcpus = types.Float64PointerValue(object.DefaultVcpus.Get())
	data.DefaultMemory = types.Int64Null()
	if memory := object.DefaultMemory.Get(); memory != nil {
		data.DefaultMemory = types.Int64Value(int64(*memory))
	}
	data.Description = utils.StringFromAPI(object.HasDescription(), object.GetDescription, data.Description)
	data.Comments = utils.StringFromAPI(object.HasComments(), object.GetComments, data.Comments)
	data.Tags = utils.PopulateTagsSlugListFromAPI(ctx, object.HasTags(), object.GetTags(), &resp.Diagnostics)
	data.CustomFields = utils.CustomFieldsSetFromAPI(ctx, object.HasCustomFields(), object.GetCustomFields(), &resp.Diagnostics)
	data.OwnerModel = ownerFromAPI(object.Owner)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the virtual machine type by ID, or searches the one that matches.
func (d *VirtualMachineTypeDataSource) find(ctx context.Context, data *VirtualMachineTypeDataSourceModel, diags *diag.Diagnostics) *netbox.VirtualMachineType {
	if utils.IsSet(data.ID) {
		id, err := utils.ParseID(data.ID.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := d.client.VirtualizationAPI.VirtualizationVirtualMachineTypesRetrieve(ctx, id).Execute()
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading virtual machine type", utils.FormatAPIError(fmt.Sprintf("read virtual machine type ID %d", id), err, httpResp))
			return nil
		}
		return object
	}

	request := d.client.VirtualizationAPI.VirtualizationVirtualMachineTypesList(ctx)
	if utils.IsSet(data.Slug) {
		request = request.Slug([]string{data.Slug.ValueString()})
	} else {
		request = request.Name([]string{data.Name.ValueString()})
	}
	list, httpResp, err := request.Execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing virtual machine types", utils.FormatAPIError("list virtual machine types", err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(list.GetResults(),
		"Virtual machine type not found", "No virtual machine type matches the configuration.",
		"Multiple virtual machine types found", "Several virtual machine types match the configuration. Use the ID.", diags)
	return object
}
