package customobjects

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure   = &CustomObjectTypeResource{}
	_ resource.ResourceWithIdentity    = &CustomObjectTypeResource{}
	_ resource.ResourceWithImportState = &CustomObjectTypeResource{}
	_ resource.ResourceWithModifyPlan  = &CustomObjectTypeResource{}
)

const experimental = "\n\n~> **Experimental.** This may still change in a patch release. It needs the plugin [Custom Objects](https://github.com/netboxlabs/netbox-custom-objects) 1.0 or later on the NetBox server. See the [guide](../guides/custom-objects)."

const forceDestroy = "force_destroy"

// NewCustomObjectTypeResource returns the resource netbox_custom_object_type.
func NewCustomObjectTypeResource() resource.Resource {
	return &CustomObjectTypeResource{definitionResource{object: "custom object type", path: typesPath}}
}

// CustomObjectTypeResource manages a type of custom objects.
type CustomObjectTypeResource struct{ definitionResource }

type typeAttributes struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Slug              types.String `tfsdk:"slug"`
	VerboseName       types.String `tfsdk:"verbose_name"`
	VerboseNamePlural types.String `tfsdk:"verbose_name_plural"`
	Description       types.String `tfsdk:"description"`
	Version           types.String `tfsdk:"version"`
	GroupName         types.String `tfsdk:"group_name"`
	DisplayExpression types.String `tfsdk:"display_expression"`
	ConfigContext     types.Bool   `tfsdk:"config_context_enabled"`
	ObjectType        types.String `tfsdk:"object_type"`
	Tags              types.Set    `tfsdk:"tags"`
}

type typeModel struct {
	typeAttributes
	ForceDestroy types.Bool `tfsdk:"force_destroy"`
}

// internalName is what the plugin accepts as the name of types, fields and
// constraints.
var internalName = regexp.MustCompile(`^[a-z0-9]+(_[a-z0-9]+)*$`)

func nameAttribute(object string, length int) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Internal name of the " + object + ": lowercase letters, digits and single underscores.",
		Required:            true,
		Validators: []validator.String{
			stringvalidator.LengthAtMost(length),
			stringvalidator.RegexMatches(internalName, "must have only lowercase letters, digits and single underscores between them"),
		},
	}
}

// Metadata sets the name of the resource.
func (r *CustomObjectTypeResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object_type"
}

// Schema defines the attributes.
func (r *CustomObjectTypeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	contextEnabled := defaultBool("Whether objects of the type can have local config context data. Changing it creates a new type.", false)
	contextEnabled.PlanModifiers = []planmodifier.Bool{boolplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages a type of custom objects. `netbox_custom_object_type_field` manages its fields, and `netbox_custom_object` objects of the type." + experimental,
		Attributes: map[string]schema.Attribute{
			"id":                     nbschema.IDAttribute("custom object type"),
			"name":                   nameAttribute("type", 100),
			"slug":                   nbschema.SlugAttribute("custom object type"),
			"verbose_name":           optionalString("Name that NetBox displays. NetBox derives it from the name if it isn't set."),
			"verbose_name_plural":    optionalString("Plural of the name that NetBox displays."),
			"description":            nbschema.DescriptionAttribute("custom object type"),
			"version":                optionalString("Version of the definition, such as `1.0.0`."),
			"group_name":             optionalString("Types with the same group are together in the navigation menu."),
			"display_expression":     optionalString("Jinja expression for the displayed name of an object, such as `{{ hostname }} ({{ site }})`. It replaces the primary field."),
			"config_context_enabled": contextEnabled,
			"object_type": schema.StringAttribute{
				MarkdownDescription: "Name of the type for references to its objects, such as `related_object_type` of a field. It stays the same if the slug changes.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"tags":       nbschema.TagsSlugAttribute(),
			forceDestroy: defaultBool("Whether the type can be destroyed while it has objects. NetBox deletes all of them with it, also those that Terraform doesn't manage, and the fields of other types that refer to this type. To take effect, `true` must be applied before the type is destroyed.", false),
		},
	}
}

// ModifyPlan reports a missing plugin.
func (r *CustomObjectTypeResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.Plan.Raw.IsNull() && r.client != nil {
		plugin.Require(ctx, r.client, path.Root("name"), &resp.Diagnostics)
	}
}

func (r *CustomObjectTypeResource) write(ctx context.Context, plan *typeModel, diags *diag.Diagnostics) bool {
	body := map[string]any{
		"name":                plan.Name.ValueString(),
		"slug":                plan.Slug.ValueString(),
		"verbose_name":        plan.VerboseName.ValueString(),
		"verbose_name_plural": plan.VerboseNamePlural.ValueString(),
		"description":         plan.Description.ValueString(),
		"version":             plan.Version.ValueString(),
		"group_name":          plan.GroupName.ValueString(),
		"display_expression":  plan.DisplayExpression.ValueString(),
	}
	if !utils.IsSet(plan.ID) {
		body["config_context_enabled"] = plan.ConfigContext.ValueBool()
	}
	if utils.IsSet(plan.Tags) {
		body["tags"] = utils.TagSlugsToNestedTagRequests(ctx, r.client, utils.SetToStringSlice(ctx, plan.Tags), diags)
	}
	if diags.HasError() {
		return false
	}
	saved := r.save(ctx, plan.ID, body, diags)
	if saved == nil {
		return false
	}
	plan.refresh(ctx, saved, false, diags)
	return !diags.HasError()
}

// refresh takes the attributes from what NetBox returned. Tags that aren't
// configured are only wanted after an import and in data sources.
func (m *typeAttributes) refresh(ctx context.Context, saved map[string]any, allTags bool, diags *diag.Diagnostics) {
	m.ID = types.StringValue(scalar(saved["id"]))
	m.Name = textFrom(m.Name, saved["name"])
	m.Slug = textFrom(m.Slug, saved["slug"])
	m.VerboseName = textFrom(m.VerboseName, saved["verbose_name"])
	m.VerboseNamePlural = textFrom(m.VerboseNamePlural, saved["verbose_name_plural"])
	m.Description = textFrom(m.Description, saved["description"])
	m.Version = textFrom(m.Version, saved["version"])
	m.GroupName = textFrom(m.GroupName, saved["group_name"])
	m.DisplayExpression = textFrom(m.DisplayExpression, saved["display_expression"])
	m.ConfigContext = boolFrom(saved["config_context_enabled"])
	m.ObjectType = textFrom(m.ObjectType, saved["object_type_name"])
	m.Tags = tagsFrom(ctx, m.Tags, saved, allTags, diags)
}

// Create creates the type.
func (r *CustomObjectTypeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan typeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	plan.ID = types.StringNull()
	if !resp.Diagnostics.HasError() && r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Read refreshes the state.
func (r *CustomObjectTypeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state typeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	saved := r.read(ctx, state.ID, resp)
	if saved == nil {
		return
	}
	imported := state.Name.IsNull()
	state.refresh(ctx, saved, imported, &resp.Diagnostics)
	if imported {
		state.ForceDestroy = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update updates the type.
func (r *CustomObjectTypeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan typeModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !resp.Diagnostics.HasError() && r.write(ctx, &plan, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setDefinitionIdentity(ctx, resp.Identity, plan.ID, &resp.Diagnostics)
	}
}

// Delete deletes the type, unless it still has objects.
func (r *CustomObjectTypeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state typeModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.ForceDestroy.ValueBool() {
		objects, err := r.countObjects(ctx, state.ID)
		if err != nil {
			resp.Diagnostics.AddError("Could not check whether the custom object type has objects", err.Error())
			return
		}
		if objects > 0 {
			resp.Diagnostics.AddError("Custom object type has objects",
				fmt.Sprintf("NetBox has %d objects of the type %s, and would delete them with it. Delete them first, or apply force_destroy = true before you destroy the type.", objects, state.Slug.ValueString()))
			return
		}
	}
	fields, err := r.fieldsOfOtherTypes(ctx, state.ID, state.ObjectType)
	switch {
	case err != nil:
		resp.Diagnostics.AddError("Could not check whether other custom object types refer to this one", err.Error())
		return
	case len(fields) > 0 && !state.ForceDestroy.ValueBool():
		resp.Diagnostics.AddError("Other custom object types refer to this one",
			fmt.Sprintf("NetBox would delete these fields and their values together with the type %s: %s. Remove them first, or apply force_destroy = true before you destroy the type.", state.Slug.ValueString(), strings.Join(fields, ", ")))
		return
	}
	r.delete(ctx, state.ID, &resp.Diagnostics)
	if len(fields) > 0 && !resp.Diagnostics.HasError() {
		resp.Diagnostics.AddWarning("Fields of other custom object types changed",
			fmt.Sprintf("These fields could refer to the type %s, and NetBox deleted them with it: %s.", state.Slug.ValueString(), strings.Join(fields, ", ")))
	}
}

// fieldsOfOtherTypes returns the fields that can only refer to objects of the type.
// NetBox deletes them with it.
func (r *CustomObjectTypeResource) fieldsOfOtherTypes(ctx context.Context, id, objectType types.String) ([]string, error) {
	fields := []string{}
	err := eachBelow(ctx, r.client, fieldsPath, nil, func(field map[string]any) bool {
		one, _ := field["related_object_type"].(map[string]any)
		related, _ := field["related_object_types"].([]any)
		if len(related) == 1 {
			one, _ = related[0].(map[string]any)
		}
		name := scalar(one["app_label"]) + "." + scalar(one["model"])
		if owner := scalar(objectID(field["custom_object_type"])); len(related) < 2 && name == objectType.ValueString() && owner != id.ValueString() {
			fields = append(fields, fmt.Sprintf("%s of the type ID %s", scalar(field["name"]), owner))
		}
		return true
	})
	if isNotFound(err) {
		return nil, nil // The plugin is gone, which delete reports.
	}
	return fields, err
}

func (r *CustomObjectTypeResource) countObjects(ctx context.Context, id types.String) (int64, error) {
	forgetTypes(r.client) // The slug may have changed.
	number, err := utils.ParseID(id.ValueString())
	if err != nil {
		return 0, err
	}
	objectType, err := typeByID(ctx, r.client, number)
	if err != nil || objectType == nil {
		return 0, err
	}
	var objects struct {
		Count int64 `json:"count"`
	}
	err = request(ctx, r.client, http.MethodGet, objectPath(objectType.Slug, "")+"?limit=1", nil, &objects)
	return objects.Count, err
}
