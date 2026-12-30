package customobjects

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ datasource.DataSourceWithConfigure = &CustomObjectTypeDataSource{}
	_ datasource.DataSourceWithConfigure = &CustomObjectTypeFieldDataSource{}
	_ datasource.DataSourceWithConfigure = &CustomObjectTypeConstraintDataSource{}
)

// dataSource is what every data source of the plugin has.
type dataSource struct {
	client *netbox.APIClient
}

// Configure stores the client.
func (d *dataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

// findOne returns the only object below a path that matches, by its ID or by the
// query. It returns nil after an error, and also if there is none.
func (d *dataSource) findOne(ctx context.Context, object, address string, id types.String, query url.Values, diags *diag.Diagnostics) map[string]any {
	if !plugin.Require(ctx, d.client, path.Empty(), diags) {
		return nil
	}
	if utils.IsSet(id) {
		var found map[string]any
		if err := request(ctx, d.client, http.MethodGet, address+url.PathEscape(id.ValueString())+"/", nil, &found); err != nil {
			diags.AddError("Could not read "+object, err.Error())
			return nil
		}
		return found
	}
	var list struct {
		Results []map[string]any `json:"results"`
	}
	if err := request(ctx, d.client, http.MethodGet, address+"?"+query.Encode(), nil, &list); err != nil {
		diags.AddError("Could not read "+object, err.Error())
		return nil
	}
	if len(list.Results) != 1 {
		diags.AddError("Could not find "+object, fmt.Sprintf("NetBox has %d that match %s, and there must be one.", len(list.Results), query.Encode()))
		return nil
	}
	return list.Results[0]
}

// Attributes of data sources.

func readString(description string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: description, Computed: true}
}

func readBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{MarkdownDescription: description, Computed: true}
}

func readInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{MarkdownDescription: description, Computed: true}
}

func readNumber(description string) schema.NumberAttribute {
	return schema.NumberAttribute{MarkdownDescription: description, Computed: true}
}

func readDynamic(description string) schema.DynamicAttribute {
	return schema.DynamicAttribute{MarkdownDescription: description, Computed: true}
}

func readStrings(description string) schema.SetAttribute {
	return schema.SetAttribute{MarkdownDescription: description, Computed: true, ElementType: types.StringType}
}

// searched is an attribute that finds the object if it is configured.
func searched(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: description, Optional: true, Computed: true, Validators: validators}
}

// partOfType returns the attributes that find a field or a constraint.
func partOfType(object string) (id, objectType, name schema.StringAttribute) {
	return searched("ID of the "+object+". Set this, or `custom_object_type` and `name`.", isID(), stringvalidator.ExactlyOneOf(path.MatchRoot("name"))),
		searched("ID or slug of the custom object type. It is read as the ID if the "+object+" is found by its ID.", stringvalidator.AlsoRequires(path.MatchRoot("name"))),
		searched("Internal name of the "+object+".", stringvalidator.AlsoRequires(path.MatchRoot("custom_object_type")))
}

// partQuery returns the query for a field or a constraint, or nil after an error.
func (d *dataSource) partQuery(ctx context.Context, id, objectType, name types.String, diags *diag.Diagnostics) url.Values {
	if utils.IsSet(id) {
		return url.Values{}
	}
	if !plugin.Require(ctx, d.client, path.Root("custom_object_type"), diags) {
		return nil
	}
	found := requireType(ctx, d.client, "custom_object_type", objectType.ValueString(), diags)
	if found == nil {
		return nil
	}
	return url.Values{"custom_object_type_id": {fmt.Sprint(found.ID)}, "name": {name.ValueString()}}
}

// requireType returns the type with the ID or slug, or adds an error.
func requireType(ctx context.Context, client *netbox.APIClient, attribute, name string, diags *diag.Diagnostics) *objectType {
	found, err := findType(ctx, client, name)
	if err == nil && found == nil {
		err = fmt.Errorf("NetBox has no custom object type with the ID or slug %q, or the API token can't read it", name)
	}
	if err != nil {
		diags.AddAttributeError(path.Root(attribute), "Could not read custom object type", err.Error())
		return nil
	}
	return found
}

// NewCustomObjectTypeDataSource returns the data source netbox_custom_object_type.
func NewCustomObjectTypeDataSource() datasource.DataSource { return &CustomObjectTypeDataSource{} }

// CustomObjectTypeDataSource reads a type of custom objects.
type CustomObjectTypeDataSource struct{ dataSource }

type typeDataModel struct {
	typeAttributes
	Fields []typeFieldModel `tfsdk:"fields"`
}

type typeFieldModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Label       types.String `tfsdk:"label"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
	Unique      types.Bool   `tfsdk:"unique"`
	Primary     types.Bool   `tfsdk:"primary"`
}

// Metadata sets the name of the data source.
func (d *CustomObjectTypeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type"
}

// Schema defines the attributes.
func (d *CustomObjectTypeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a type of custom objects with its fields, by its ID, slug or name." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                     searched("ID of the type. Set this, `slug` or `name`.", isID(), stringvalidator.ExactlyOneOf(path.MatchRoot("slug"), path.MatchRoot("name"))),
			"slug":                   searched("Slug of the type."),
			"name":                   searched("Internal name of the type."),
			"verbose_name":           readString("Name that NetBox displays, if it isn't derived from the name."),
			"verbose_name_plural":    readString("Plural of the name that NetBox displays."),
			"description":            readString("Description of the type."),
			"version":                readString("Version of the definition."),
			"group_name":             readString("Group in the navigation menu."),
			"display_expression":     readString("Jinja expression for the displayed name of an object."),
			"config_context_enabled": readBool("Whether objects of the type can have local config context data."),
			"object_type":            readString("Name of the type for references to its objects, such as `related_object_type` of a field."),
			"tags":                   readStrings("Slugs of the tags."),
			"fields": schema.ListNestedAttribute{
				MarkdownDescription: "The fields of the type. The data source `netbox_custom_object_type_field` has all of their attributes.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          readString("ID of the field."),
					"name":        readString("Internal name of the field."),
					"type":        readString("Type of the field."),
					"label":       readString("Name that NetBox displays, if it isn't derived from the name."),
					"description": readString("Description of the field."),
					"required":    readBool("Whether every object needs a value."),
					"unique":      readBool("Whether every object needs another value."),
					"primary":     readBool("Whether the value is the name of the object."),
				}},
			},
		},
	}
}

// Read reads the type.
func (d *CustomObjectTypeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data typeDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	query := url.Values{}
	if !data.Slug.IsNull() {
		query.Set("slug", data.Slug.ValueString())
	} else {
		query.Set("name", data.Name.ValueString())
	}
	saved := d.findOne(ctx, "custom object type", typesPath, data.ID, query, &resp.Diagnostics)
	if saved == nil {
		return
	}
	data.refresh(ctx, saved, true, &resp.Diagnostics)
	list, _ := saved[fieldsName].([]any)
	data.Fields = make([]typeFieldModel, 0, len(list))
	for _, element := range list {
		f, _ := element.(map[string]any)
		data.Fields = append(data.Fields, typeFieldModel{
			ID:          types.StringValue(scalar(f["id"])),
			Name:        types.StringValue(scalar(f["name"])),
			Type:        types.StringValue(scalar(choice(f["type"]))),
			Label:       textFrom(types.StringNull(), f["label"]),
			Description: textFrom(types.StringNull(), f["description"]),
			Required:    boolFrom(f["required"]),
			Unique:      boolFrom(f["unique"]),
			Primary:     boolFrom(f["primary"]),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// NewCustomObjectTypeFieldDataSource returns the data source netbox_custom_object_type_field.
func NewCustomObjectTypeFieldDataSource() datasource.DataSource {
	return &CustomObjectTypeFieldDataSource{}
}

// CustomObjectTypeFieldDataSource reads a field of a type of custom objects.
type CustomObjectTypeFieldDataSource struct{ dataSource }

// Metadata sets the name of the data source.
func (d *CustomObjectTypeFieldDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type_field"
}

// Schema defines the attributes.
func (d *CustomObjectTypeFieldDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	id, objectType, name := partOfType("field")
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a field of a type of custom objects, by its ID, or by its type and name." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                    id,
			"custom_object_type":    objectType,
			"name":                  name,
			"type":                  readString("Type of the field, such as `text`."),
			"label":                 readString("Name that NetBox displays, if it isn't derived from the name."),
			"description":           readString("Description of the field."),
			"group_name":            readString("Group that the field is displayed in."),
			"comments":              readString("Notes about the field."),
			"required":              readBool("Whether every object needs a value."),
			"unique":                readBool("Whether every object needs another value."),
			"primary":               readBool("Whether the value is the name of the object."),
			"context":               readBool("Whether NetBox displays the value where another object refers to the object."),
			"default":               readDynamic("Value for new objects that have none."),
			"choice_set":            readString("ID of the custom field choice set."),
			"validation_regex":      readString("Regular expression that a value must match."),
			"validation_minimum":    readNumber("Smallest number allowed."),
			"validation_maximum":    readNumber("Largest number allowed."),
			"array_element_type":    readString("Type of the values in an array."),
			"array_tuple_size":      readInt64("Number of values in each list, if the array is a list of lists."),
			"array_min_length":      readInt64("Smallest number of items in an array."),
			"array_max_length":      readInt64("Largest number of items in an array."),
			"related_object_type":   readString("Type of the objects that the field can have, such as `dcim.device`."),
			"related_object_types":  readStrings("Types of the objects that the field can have, if there are several."),
			"related_object_filter": readDynamic("Limits the objects that the NetBox UI offers."),
			"related_name":          readString("Name for the relation from the other object."),
			"on_delete_behavior":    readString("What happens to a custom object when the object in the field is deleted: `set_null`, `cascade` or `protect`."),
			"weight":                readInt64("Fields with a higher weight are displayed later."),
			"search_weight":         readInt64("Weight in the search."),
			"filter_logic":          readString("How filters compare the value: `loose`, `exact` or `disabled`."),
			"ui_visible":            readString("Whether the UI displays the field."),
			"ui_editable":           readString("Whether the UI can edit the field."),
			"is_cloneable":          readBool("Whether cloning an object copies the value."),
			"deprecated":            readBool("Whether the field is marked as deprecated."),
			"deprecated_since":      readString("Version of the type that deprecated the field."),
			"scheduled_removal":     readString("Version of the type that will remove the field."),
			"schema_id":             readInt64("Number of the field within its type, in the portable schema of the plugin."),
		},
	}
}

// Read reads the field.
func (d *CustomObjectTypeFieldDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config, data fieldAttributes
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	query := d.partQuery(ctx, config.ID, config.CustomObjectType, config.Name, &resp.Diagnostics)
	if query == nil {
		return
	}
	saved := d.findOne(ctx, "custom object type field", fieldsPath, config.ID, query, &resp.Diagnostics)
	if saved == nil {
		return
	}
	data.refresh(ctx, newReferenceTypes(ctx, d.client), saved, &resp.Diagnostics)
	data.OnDeleteBehavior = textFrom(types.StringNull(), choice(saved["on_delete_behavior"]))
	if !config.CustomObjectType.IsNull() {
		data.CustomObjectType = config.CustomObjectType
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// NewCustomObjectTypeConstraintDataSource returns the data source netbox_custom_object_type_constraint.
func NewCustomObjectTypeConstraintDataSource() datasource.DataSource {
	return &CustomObjectTypeConstraintDataSource{}
}

// CustomObjectTypeConstraintDataSource reads a constraint of a type of custom objects.
type CustomObjectTypeConstraintDataSource struct{ dataSource }

// Metadata sets the name of the data source.
func (d *CustomObjectTypeConstraintDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type_constraint"
}

// Schema defines the attributes.
func (d *CustomObjectTypeConstraintDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	id, objectType, name := partOfType("constraint")
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a constraint of a type of custom objects, by its ID, or by its type and name." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                 id,
			"custom_object_type": objectType,
			"name":               name,
			"type":               readString("`unique` or `check`."),
			"description":        readString("Description of the constraint."),
			fieldsName: schema.ListAttribute{
				MarkdownDescription: "IDs of the fields of a `unique` constraint.",
				Computed:            true,
				ElementType:         types.Int64Type,
			},
			"case_insensitive": readBool("Whether a `unique` constraint ignores the case."),
			"nulls_distinct":   readBool("Whether objects with an empty field never conflict in a `unique` constraint."),
			conditionName:      readDynamic("The objects that the constraint applies to: a list of `{ field, lookup, value }`."),
			ruleName:           readDynamic("What every object must satisfy in a `check` constraint: a list of `{ field, lookup, value }`."),
			"error_message":    readString("Error for an object that breaks a `check` constraint."),
		},
	}
}

// Read reads the constraint.
func (d *CustomObjectTypeConstraintDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config, data constraintModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	query := d.partQuery(ctx, config.ID, config.CustomObjectType, config.Name, &resp.Diagnostics)
	if query == nil {
		return
	}
	saved := d.findOne(ctx, "custom object type constraint", constraintsPath, config.ID, query, &resp.Diagnostics)
	if saved == nil {
		return
	}
	data.refresh(saved, &resp.Diagnostics)
	if !config.CustomObjectType.IsNull() {
		data.CustomObjectType = config.CustomObjectType
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}
