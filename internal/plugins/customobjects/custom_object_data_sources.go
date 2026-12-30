package customobjects

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &CustomObjectDataSource{}
	_ datasource.DataSourceWithConfigure = &CustomObjectsDataSource{}
	_ datasource.DataSourceWithConfigure = &CustomObjectLinksDataSource{}
)

const fieldsDescription = "The fields by name, in the form of `netbox_custom_object`. A field without a value is null."

// allFields returns every field of an object, in the form for configurations.
func (t *objectType) allFields(references *referenceTypes, saved map[string]any) (map[string]attr.Value, error) {
	result := map[string]attr.Value{}
	for name, f := range t.fields() {
		configured, err := references.configured(f, saved[name])
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", name, err)
		}
		if result[name], err = fromJSON(configured); err != nil {
			return nil, fmt.Errorf("field %s: %w", name, err)
		}
	}
	return result, nil
}

// NewCustomObjectDataSource returns the data source netbox_custom_object.
func NewCustomObjectDataSource() datasource.DataSource { return &CustomObjectDataSource{} }

// CustomObjectDataSource reads a custom object.
type CustomObjectDataSource struct{ dataSource }

type customObjectData struct {
	customObjectModel
	Display       types.String `tfsdk:"display_name"`
	OwnerID       types.String `tfsdk:"owner_id"`
	ConfigContext types.String `tfsdk:"config_context"`
}

// Metadata sets the name of the data source.
func (d *CustomObjectDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object"
}

// Schema defines the attributes.
func (d *CustomObjectDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a custom object by its type and ID. To find one by its fields, use `netbox_custom_objects`." + experimental,
		Attributes: map[string]schema.Attribute{
			"type":           schema.StringAttribute{MarkdownDescription: "ID or slug of the custom object type.", Required: true},
			"type_id":        readString("ID of the custom object type."),
			"id":             schema.StringAttribute{MarkdownDescription: "ID of the object.", Required: true, Validators: []validator.String{isID()}},
			"display_name":   readString("Name that NetBox displays."),
			fieldsName:       readDynamic(fieldsDescription),
			ownerName:        readString("Name of the owner of the object."),
			"owner_id":       readString("ID of the owner of the object."),
			localContext:     readString("Local config context data, serialized as JSON."),
			"config_context": readString("Config context of the object, serialized as JSON, if the type has it."),
			"tags":           readStrings("Slugs of the tags."),
		},
	}
}

// Read reads the object.
func (d *CustomObjectDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data customObjectData
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !plugin.Require(ctx, d.client, path.Root("type"), &resp.Diagnostics) {
		return
	}
	found := requireType(ctx, d.client, "type", data.Type.ValueString(), &resp.Diagnostics)
	if found == nil {
		return
	}
	var saved map[string]any
	if err := request(ctx, d.client, http.MethodGet, objectPath(found.Slug, data.ID.ValueString()), nil, &saved); err != nil {
		resp.Diagnostics.AddError("Could not read custom object", err.Error())
		return
	}
	fields, err := found.allFields(newReferenceTypes(ctx, d.client), saved)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root(fieldsName), "Could not read the fields", err.Error())
		return
	}
	data.Fields, data.TypeID = object(fields), types.StringValue(found.idText())
	data.Display = types.StringValue(scalar(saved["display"]))
	data.Tags = tagsFrom(ctx, data.Tags, saved, true, &resp.Diagnostics)
	data.refreshOwnerAndContext(saved, true, &resp.Diagnostics)
	data.OwnerID = ownerID(saved)
	if data.ConfigContext, err = utils.JSONFromAPI(saved["config_context"], types.StringNull()); err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("config_context"), "Could not read the config context", err.Error())
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func ownerID(saved map[string]any) types.String {
	if owner, ok := saved[ownerName].(map[string]any); ok {
		return types.StringValue(scalar(owner["id"]))
	}
	return types.StringNull()
}

// NewCustomObjectsDataSource returns the data source netbox_custom_objects.
func NewCustomObjectsDataSource() datasource.DataSource { return &CustomObjectsDataSource{} }

// CustomObjectsDataSource finds custom objects of one type.
type CustomObjectsDataSource struct{ dataSource }

type customObjectsData struct {
	Type    types.String             `tfsdk:"type"`
	Filter  []utils.QueryFilterModel `tfsdk:"filter"`
	IDs     types.List               `tfsdk:"ids"`
	Objects types.Dynamic            `tfsdk:"objects"`
}

// Metadata sets the name of the data source.
func (d *CustomObjectsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_objects"
}

// Schema defines the attributes.
func (d *CustomObjectsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Finds the custom objects of a type. An object must match every `filter`. Without a filter, the result has every object of the type." + experimental,
		Attributes: map[string]schema.Attribute{
			"type": schema.StringAttribute{MarkdownDescription: "ID or slug of the custom object type.", Required: true},
			"ids":  schema.ListAttribute{MarkdownDescription: "IDs of the objects, in ascending order.", Computed: true, ElementType: types.StringType},
			"objects": readDynamic("The objects in the order of `ids`, each `{ id, display_name, fields, tags, owner_id }`. `fields` has the fields by name, in the form of `netbox_custom_object`. " +
				"For `for_each`, use `{ for o in data.netbox_custom_objects.example.objects : o.id => o }`."),
		},
		Blocks: map[string]schema.Block{
			"filter": schema.SetNestedBlock{
				MarkdownDescription: "Filter criteria.",
				NestedObject: schema.NestedBlockObject{Attributes: map[string]schema.Attribute{
					"name": schema.StringAttribute{
						MarkdownDescription: "Name of a field, or `id`, `q`, `tag`, `owner_id`, `created` or `last_updated`, with a lookup if necessary, such as `hostname__isw` or `cpu_cores__gte`. " +
							"A field that accepts several types of objects has a filter for each, such as `target_dcim_device`. Fields with the filter logic `disabled` have no filter, and `loose` fields match parts of a text: use `__ie` for all of it.",
						Required: true,
					},
					"values": schema.ListAttribute{
						MarkdownDescription: "Values. An object matches if it has one of them, except that it must have all tags in a `tag` filter.",
						Required:            true,
						ElementType:         types.StringType,
						Validators:          []validator.List{listvalidator.SizeAtLeast(1), listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
					},
				}},
			},
		},
	}
}

// Read finds the objects.
func (d *CustomObjectsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data customObjectsData
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !plugin.Require(ctx, d.client, path.Root("type"), &resp.Diagnostics) {
		return
	}
	found := requireType(ctx, d.client, "type", data.Type.ValueString(), &resp.Diagnostics)
	filters, diags := utils.ExpandQueryFilters(ctx, data.Filter)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	for name := range filters {
		if err := found.checkFilter(name); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("filter"), "Unknown filter", err.Error())
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}

	ids, objects := []attr.Value{}, []attr.Value{}
	references := newReferenceTypes(ctx, d.client)
	err := eachObject(ctx, d.client, found.Slug, filters, func(saved map[string]any) bool {
		one, err := found.listed(ctx, references, saved, &resp.Diagnostics)
		if err != nil {
			resp.Diagnostics.AddError("Could not read custom object", fmt.Sprintf("Object ID %v: %s.", saved["id"], err))
			return false
		}
		ids, objects = append(ids, types.StringValue(scalar(saved["id"]))), append(objects, one)
		return true
	})
	if err != nil {
		resp.Diagnostics.AddError("Could not read custom objects", err.Error())
	}
	if resp.Diagnostics.HasError() {
		return
	}
	data.IDs = types.ListValueMust(types.StringType, ids)
	data.Objects = tuple(objects)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// listed returns an element of objects.
func (t *objectType) listed(ctx context.Context, references *referenceTypes, saved map[string]any, diags *diag.Diagnostics) (attr.Value, error) {
	fields, err := t.allFields(references, saved)
	if err != nil {
		return nil, err
	}
	tags := tagsFrom(ctx, types.SetNull(types.StringType), saved, true, diags)
	if tags.IsNull() {
		tags = types.SetValueMust(types.StringType, []attr.Value{})
	}
	return object(map[string]attr.Value{
		"id":           types.StringValue(scalar(saved["id"])),
		"display_name": types.StringValue(scalar(saved["display"])),
		fieldsName:     object(fields).UnderlyingValue(),
		"tags":         tags,
		"owner_id":     ownerID(saved),
	}).UnderlyingValue(), nil
}

func tuple(values []attr.Value) types.Dynamic {
	elementTypes := make([]attr.Type, len(values))
	for i, value := range values {
		elementTypes[i] = value.Type(context.Background())
	}
	return types.DynamicValue(types.TupleValueMust(elementTypes, values))
}

// NewCustomObjectLinksDataSource returns the data source netbox_custom_object_links.
func NewCustomObjectLinksDataSource() datasource.DataSource { return &CustomObjectLinksDataSource{} }

// CustomObjectLinksDataSource finds the custom objects that refer to an object.
type CustomObjectLinksDataSource struct{ dataSource }

type customObjectLinksData struct {
	ObjectType types.String            `tfsdk:"object_type"`
	ObjectID   types.String            `tfsdk:"object_id"`
	Links      []customObjectLinkModel `tfsdk:"links"`
}

type customObjectLinkModel struct {
	Type    types.String `tfsdk:"type"`
	TypeID  types.String `tfsdk:"type_id"`
	Field   types.String `tfsdk:"field"`
	ID      types.String `tfsdk:"id"`
	Display types.String `tfsdk:"display_name"`
}

// Metadata sets the name of the data source.
func (d *CustomObjectLinksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_links"
}

// Schema defines the attributes.
func (d *CustomObjectLinksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Finds the custom objects of every type that refer to an object, such as a device." + experimental,
		Attributes: map[string]schema.Attribute{
			"object_type": schema.StringAttribute{MarkdownDescription: "Type of the object, " + objectTypeExample + ".", Required: true},
			"object_id":   schema.StringAttribute{MarkdownDescription: "ID of the object.", Required: true, Validators: []validator.String{isID()}},
			"links": schema.ListNestedAttribute{
				MarkdownDescription: "The references to the object.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"type":         readString("Slug of the type of the custom object."),
					"type_id":      readString("ID of the type of the custom object."),
					"field":        readString("Name of the field that refers to the object."),
					"id":           readString("ID of the custom object."),
					"display_name": readString("Name of the custom object that NetBox displays."),
				}},
			},
		},
	}
}

// Read finds the references.
func (d *CustomObjectLinksDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data customObjectLinksData
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() || !plugin.Require(ctx, d.client, path.Root("object_type"), &resp.Diagnostics) {
		return
	}
	target, err := newReferenceTypes(ctx, d.client).toTable(data.ObjectType.ValueString())
	var list struct {
		Results []struct {
			Type   objectType     `json:"custom_object_type"`
			Field  string         `json:"field_name"`
			Object map[string]any `json:"object"`
		} `json:"results"`
	}
	if err == nil {
		query := url.Values{"object_type": {target}, "object_id": {data.ObjectID.ValueString()}}
		err = request(ctx, d.client, http.MethodGet, "linked-objects/?"+query.Encode(), nil, &list)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not read the custom objects that refer to the object", err.Error())
		return
	}
	data.Links = make([]customObjectLinkModel, 0, len(list.Results))
	for _, link := range list.Results {
		data.Links = append(data.Links, customObjectLinkModel{
			Type:    types.StringValue(link.Type.Slug),
			TypeID:  types.StringValue(fmt.Sprint(link.Type.ID)),
			Field:   types.StringValue(link.Field),
			ID:      types.StringValue(scalar(link.Object["id"])),
			Display: types.StringValue(scalar(link.Object["display"])),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
