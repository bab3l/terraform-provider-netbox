package datasources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// coolingObject describes a type of cooling object: what differs between the
// data sources for cooling sources, feeds, intakes, outflows and their templates.
type coolingObject[Model, Object any] struct {
	typeName string // without the provider: "cooling_source"
	name     string // in messages: "cooling source"
	// parents are the numeric attributes that narrow a search by name.
	parents    []string
	attributes map[string]schema.Attribute
	// tagged objects have tags, custom fields and an owner.
	tagged bool

	key        func(*Model) (id, name types.String)
	mapToState func(ctx context.Context, object *Object, data *Model, diags *diag.Diagnostics)
	retrieve   func(ctx context.Context, api netbox.DcimAPI, id int64) (*Object, *http.Response, error)
	// list searches by name and the parents that are set.
	list func(ctx context.Context, api netbox.DcimAPI, data *Model) ([]Object, *http.Response, error)
}

// coolingDataSource is the data source for a type of cooling object.
type coolingDataSource[Model, Object any] struct {
	coolingObject[Model, Object]
	client *netbox.APIClient
}

// Ensure provider defined types fully satisfy framework interfaces.
var _ datasource.DataSourceWithConfigure = &coolingDataSource[struct{}, struct{}]{}

func newCoolingDataSource[Model, Object any](object coolingObject[Model, Object]) datasource.DataSource {
	return &coolingDataSource[Model, Object]{coolingObject: object}
}

// Metadata returns the data source type name.
func (d *coolingDataSource[Model, Object]) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.typeName
}

// Schema defines the schema for the data source.
func (d *coolingDataSource[Model, Object]) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			MarkdownDescription: "The ID of the " + d.name + ". Either `id` or `name` must be specified.",
			Optional:            true,
			Computed:            true,
			Validators:          []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name"))},
		},
		"name":         nbschema.DSNameAttribute(d.name),
		"display_name": nbschema.DSComputedStringAttribute("The display name of the " + d.name + "."),
		"description":  nbschema.DSComputedStringAttribute("The description of the " + d.name + "."),
	}
	if d.tagged {
		attributes["tags"] = schema.ListAttribute{
			MarkdownDescription: "The slugs of the tags assigned to the " + d.name + ".",
			Computed:            true,
			ElementType:         types.StringType,
		}
		attributes["custom_fields"] = nbschema.DSCustomFieldsAttribute()
		addOwnerAttributes(attributes)
	}
	for _, parent := range d.parents {
		object := coolingParents[parent]
		attributes[parent] = schema.Int64Attribute{
			MarkdownDescription: "The ID of the " + object + " of the " + d.name + ". Set it to narrow a search by `name`, which is only unique within a " + object + ".",
			Optional:            true,
			Computed:            true,
			Validators:          []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("name"))},
		}
	}
	maps.Copy(attributes, d.attributes)
	resp.Schema = schema.Schema{
		MarkdownDescription: "Use this data source to get information about a " + d.name + " in NetBox, by ID or name. Requires NetBox 4.7 or later.",
		Attributes:          attributes,
	}
}

var coolingParents = map[string]string{
	"site_id":           "site",
	"cooling_source_id": "cooling source",
	"device_id":         "device",
	"device_type_id":    "device type",
	"module_type_id":    "module type",
}

// Configure adds the provider configured client to the data source.
func (d *coolingDataSource[Model, Object]) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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
func (d *coolingDataSource[Model, Object]) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	lookup := path.Root("name")
	if id, _ := d.key(&data); utils.IsSet(id) {
		lookup = path.Root("id")
	}
	if !netboxversion.Require(d.client, netboxversion.Cooling, lookup, &resp.Diagnostics) {
		return
	}
	object := d.find(ctx, &data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	d.mapToState(ctx, object, &data, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// find retrieves the object by ID, or searches the one that matches.
func (d *coolingDataSource[Model, Object]) find(ctx context.Context, data *Model, diags *diag.Diagnostics) *Object {
	idValue, name := d.key(data)
	if utils.IsSet(idValue) {
		id, err := utils.ParseID(idValue.ValueString())
		if err != nil {
			diags.AddAttributeError(path.Root("id"), "Invalid ID", err.Error())
			return nil
		}
		object, httpResp, err := d.retrieve(ctx, d.client.DcimAPI, id)
		defer utils.CloseResponseBody(httpResp)
		if err != nil {
			diags.AddError("Error reading "+d.name, utils.FormatAPIError(fmt.Sprintf("read %s ID %d", d.name, id), err, httpResp))
			return nil
		}
		return object
	}

	objects, httpResp, err := d.list(ctx, d.client.DcimAPI, data)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Error listing "+d.name+"s", utils.FormatAPIError(fmt.Sprintf("list %ss named %q", d.name, name.ValueString()), err, httpResp))
		return nil
	}
	object, _ := utils.ExpectSingleResult(objects,
		"No matching "+d.name+" found", fmt.Sprintf("No %s named %q matches the configuration.", d.name, name.ValueString()),
		"Multiple "+d.name+"s found", fmt.Sprintf("Several %ss are named %q. Specify what they belong to, or the ID.", d.name, name.ValueString()), diags)
	return object
}

// coolingRelated returns the ID and name of a related object, or nulls without one.
func coolingRelated[P interface {
	comparable
	GetId() int64
}](object P, name func(P) string) (types.Int64, types.String) {
	var none P
	if object == none {
		return types.Int64Null(), types.StringNull()
	}
	return types.Int64Value(object.GetId()), types.StringValue(name(object))
}

// coolingChoiceFromAPI returns a choice for the state, or null without a value.
func coolingChoiceFromAPI[T ~string](value T) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(string(value))
}
