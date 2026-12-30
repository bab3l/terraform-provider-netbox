package customobjects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/plugins/pluginapi"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.ResourceWithConfigure      = &CustomObjectResource{}
	_ resource.ResourceWithIdentity       = &CustomObjectResource{}
	_ resource.ResourceWithImportState    = &CustomObjectResource{}
	_ resource.ResourceWithModifyPlan     = &CustomObjectResource{}
	_ resource.ResourceWithValidateConfig = &CustomObjectResource{}
)

// NewCustomObjectResource returns the resource netbox_custom_object.
func NewCustomObjectResource() resource.Resource { return &CustomObjectResource{} }

// CustomObjectResource manages a custom object of any type.
type CustomObjectResource struct {
	client *netbox.APIClient
}

type customObjectModel struct {
	ID     types.String  `tfsdk:"id"`
	Type   types.String  `tfsdk:"type"`
	Fields types.Dynamic `tfsdk:"fields"`
	Tags   types.Set     `tfsdk:"tags"`
}

type customObjectIdentity struct {
	Type types.String `tfsdk:"type"`
	ID   types.String `tfsdk:"id"`
}

// Metadata sets the name of the resource.
func (r *CustomObjectResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_custom_object"
}

// Schema defines the attributes.
func (r *CustomObjectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an object of a type that was defined with the NetBox plugin [Custom Objects](https://github.com/netboxlabs/netbox-custom-objects).\n\n~> **Experimental.** This resource may still change in a patch release. It needs the plugin on the NetBox server.",
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute("custom object"),
			"type": schema.StringAttribute{
				MarkdownDescription: "Slug of the custom object type. Changing it creates a new object.",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"fields": schema.DynamicAttribute{
				MarkdownDescription: "The fields of the object, by name, such as `{ hostname = \"web\", cpu_cores = 8 }`.\n" +
					"  - A selection is its value, and an object is its ID. Selections and objects of a field for several are a list, whose order doesn't matter.\n" +
					"  - If a field accepts several types of objects, each is `{ object_type = \"dcim.device\", object_id = netbox_device.web.id }`. The type of a custom object is `custom-objects.` and the slug of its type.\n" +
					"  - Coordinates are two fields, `<name>_latitude` and `<name>_longitude`. The title of a URL is `<name>_title`.\n" +
					"  - Fields that aren't configured are not managed. Removing a field clears it in NetBox.",
				Required: true,
			},
			"tags": nbschema.TagsSlugAttribute(),
		},
	}
}

// IdentitySchema defines what identifies the object in an import.
func (r *CustomObjectResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
		"type": identityschema.StringAttribute{RequiredForImport: true, Description: "Slug of the custom object type."},
		"id":   identityschema.StringAttribute{RequiredForImport: true, Description: "ID of the object, which is only unique within its type."},
	}}
}

// Configure stores the client.
func (r *CustomObjectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData))
		return
	}
	r.client = client
}

// ValidateConfig checks what the schema can't say about a dynamic attribute.
func (r *CustomObjectResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var fields types.Dynamic
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("fields"), &fields)...)
	if resp.Diagnostics.HasError() || fields.IsUnknown() || fields.IsUnderlyingValueUnknown() {
		return
	}
	if _, ok := elements(fields); !ok {
		resp.Diagnostics.AddAttributeError(path.Root("fields"), "Invalid fields", "fields must be an object with the fields by name, such as { hostname = \"web\" }.")
	}
}

// ModifyPlan reports a missing plugin, warns about unknown fields, and drops
// differences between the state and the configuration that mean nothing.
func (r *CustomObjectResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || r.client == nil {
		return
	}
	var plan customObjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || !plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics) {
		return
	}
	planned, ok := elements(plan.Fields)
	if !ok || plan.Type.IsUnknown() {
		return
	}
	objectType, err := findType(ctx, r.client, plan.Type.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return
	}
	if objectType == nil {
		return // The same apply may create it.
	}
	definitions := objectType.fields()
	if missing := undefined(planned, definitions); len(missing) > 0 {
		// The same apply may create them, so this can't be an error yet.
		resp.Diagnostics.AddAttributeWarning(path.Root("fields"), "Unknown fields",
			undefinedMessage(plan.Type.ValueString(), missing, definitions)+" The apply will fail, unless it also creates them.")
		return
	}
	if req.State.Raw.IsNull() || !fullyKnown(plan.Fields) {
		return
	}
	var state customObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	current, ok := elements(state.Fields)
	if !ok || resp.Diagnostics.HasError() || !state.Type.Equal(plan.Type) || len(current) != len(planned) {
		return
	}
	references := newReferenceTypes(ctx, r.client)
	for name, value := range planned {
		old, exists := current[name]
		if !exists {
			return
		}
		same, err := compare(references, definitions[name], old, value)
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("fields"), "Invalid field", fmt.Sprintf("Field %s: %s.", name, err))
			return
		}
		if !same {
			return
		}
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("fields"), state.Fields)...)
}

// Create creates the object.
func (r *CustomObjectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan customObjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if r.write(ctx, http.MethodPost, &plan, nil, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setIdentity(ctx, resp.Identity, plan, &resp.Diagnostics)
	}
}

// Update changes the configured fields, and clears those that no longer are.
func (r *CustomObjectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state customObjectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	previous, _ := elements(state.Fields)
	if r.write(ctx, http.MethodPatch, &plan, previous, &resp.Diagnostics) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setIdentity(ctx, resp.Identity, plan, &resp.Diagnostics)
	}
}

// write creates or updates the object, and reports whether it did.
func (r *CustomObjectResource) write(ctx context.Context, method string, plan *customObjectModel, previous map[string]attr.Value, diags *diag.Diagnostics) bool {
	slug := plan.Type.ValueString()
	objectType, err := findType(ctx, r.client, slug)
	if err != nil {
		diags.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return false
	}
	if objectType == nil {
		diags.AddAttributeError(path.Root("type"), "Unknown custom object type", fmt.Sprintf("NetBox has no custom object type with the slug %q.", slug))
		return false
	}
	definitions := objectType.fields()
	planned, _ := elements(plan.Fields)
	// NetBox ignores fields that it doesn't know.
	if missing := undefined(planned, definitions); len(missing) > 0 {
		diags.AddAttributeError(path.Root("fields"), "Unknown fields", undefinedMessage(slug, missing, definitions))
		return false
	}

	references, body := newReferenceTypes(ctx, r.client), map[string]any{}
	for name := range previous {
		if f, exists := definitions[name]; exists {
			body[name] = empty(f)
		}
	}
	for name, value := range planned {
		converted, err := toJSON(value)
		if err == nil {
			converted, err = references.request(definitions[name], converted)
		}
		if err != nil {
			diags.AddAttributeError(path.Root("fields"), "Invalid field", fmt.Sprintf("Field %s: %s.", name, err))
			continue
		}
		body[name] = converted
	}
	if utils.IsSet(plan.Tags) {
		body["tags"] = utils.TagSlugsToNestedTagRequests(ctx, r.client, utils.SetToStringSlice(ctx, plan.Tags), diags)
	}
	if diags.HasError() {
		return false
	}

	address, action := objectPath(slug, ""), "create"
	if method == http.MethodPatch {
		address, action = objectPath(slug, plan.ID.ValueString()), "update"
	}
	var saved map[string]any
	if err := plugin.Request(ctx, r.client, method, address, body, &saved); err != nil {
		diags.AddError(fmt.Sprintf("Could not %s custom object", action), err.Error())
		return false
	}
	plan.ID = types.StringValue(scalar(saved["id"]))
	for name, value := range planned {
		converted, err := toJSON(value)
		if err != nil {
			continue // reported above
		}
		if same, err := references.equal(definitions[name], converted, saved[name]); err != nil || !same {
			diags.AddAttributeWarning(path.Root("fields"), "NetBox changed a field",
				fmt.Sprintf("NetBox stored %v for the field %s, and not the configured value. The next plan will show a change.", saved[name], name))
		}
	}
	return true
}

// Read refreshes the fields in the state. After an import, it adds every field
// that has a value.
func (r *CustomObjectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state customObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	setIdentity(ctx, resp.Identity, state, &resp.Diagnostics)
	slug := state.Type.ValueString()
	var saved map[string]any
	if err := plugin.Request(ctx, r.client, http.MethodGet, objectPath(slug, state.ID.ValueString()), nil, &saved); err != nil {
		var status *pluginapi.StatusError
		if errors.As(err, &status) && status.Status == http.StatusNotFound {
			// Without the plugin, every object seems to be gone.
			if plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics) {
				resp.State.RemoveResource(ctx)
			}
			return
		}
		resp.Diagnostics.AddError("Could not read custom object", err.Error())
		return
	}
	objectType, err := findType(ctx, r.client, slug)
	if err == nil && objectType == nil {
		err = fmt.Errorf("NetBox has no custom object type with the slug %q, or the API token can't read it", slug)
	}
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return
	}

	tags, err := objectTags(saved)
	if err != nil {
		resp.Diagnostics.AddError("Could not read the tags of the custom object", err.Error())
		return
	}
	current, managed := elements(state.Fields)
	if managed {
		state.Tags = utils.PopulateTagsSlugFilteredToOwned(ctx, len(tags) > 0, tags, state.Tags)
	} else {
		state.Tags = utils.PopulateTagsSlugFromAPI(ctx, len(tags) > 0, tags, state.Tags)
	}

	references, refreshed, changed := newReferenceTypes(ctx, r.client), map[string]attr.Value{}, !managed
	for name, f := range objectType.fields() {
		old, exists := current[name]
		var value attr.Value
		if exists {
			converted, err := toJSON(old)
			same := false
			if err == nil {
				same, err = references.equal(f, converted, saved[name])
			}
			if err == nil && same {
				refreshed[name] = old
				continue
			}
		} else if normal, err := references.normal(f, saved[name]); managed || err == nil && normal == nil {
			continue
		}
		converted, err := references.configured(f, saved[name])
		if err == nil {
			value, err = fromJSON(converted)
		}
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("fields"), "Could not read a field", fmt.Sprintf("Field %s: %s.", name, err))
			continue
		}
		refreshed[name], changed = value, true
	}
	if changed || len(refreshed) != len(current) {
		state.Fields = object(refreshed)
	}
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	}
}

// Delete deletes the object.
func (r *CustomObjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state customObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := plugin.Request(ctx, r.client, http.MethodDelete, objectPath(state.Type.ValueString(), state.ID.ValueString()), nil, nil)
	var status *pluginapi.StatusError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not delete custom object", err.Error())
	}
}

// ImportState imports an object by "<type>/<ID>" or by its identity.
func (r *CustomObjectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	slug, id, _ := strings.Cut(req.ID, "/")
	if req.ID == "" && req.Identity != nil {
		var identity customObjectIdentity
		resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)
		slug, id = identity.Type.ValueString(), identity.ID.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := utils.ParseID(id); err != nil || slug == "" {
		resp.Diagnostics.AddError("Invalid import ID", "The ID must be the slug of the type and the ID of the object, such as dhcp_scope/12.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type"), slug)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	setIdentity(ctx, resp.Identity, customObjectModel{Type: types.StringValue(slug), ID: types.StringValue(id)}, &resp.Diagnostics)
}

func setIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, object customObjectModel, diags *diag.Diagnostics) {
	if identity != nil {
		diags.Append(identity.Set(ctx, customObjectIdentity{Type: object.Type, ID: object.ID})...)
	}
}

func objectPath(slug, id string) string {
	address := url.PathEscape(slug) + "/"
	if id != "" {
		address += url.PathEscape(id) + "/"
	}
	return address
}

func objectTags(saved map[string]any) ([]netbox.NestedTag, error) {
	data, err := json.Marshal(saved["tags"])
	if err != nil {
		return nil, err
	}
	var tags []netbox.NestedTag
	err = json.Unmarshal(data, &tags)
	return tags, err
}

// compare reports whether two configured values mean the same.
func compare(references *referenceTypes, f field, a, b attr.Value) (bool, error) {
	x, err := toJSON(a)
	if err != nil {
		return false, err
	}
	y, err := toJSON(b)
	if err != nil {
		return false, err
	}
	return references.equal(f, x, y)
}

func undefined(fields map[string]attr.Value, definitions map[string]field) []string {
	var missing []string
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		if _, exists := definitions[name]; !exists {
			missing = append(missing, name)
		}
	}
	return missing
}

func undefinedMessage(slug string, missing []string, definitions map[string]field) string {
	return fmt.Sprintf("The custom object type %s has no field %s. Its fields are: %s.", slug, strings.Join(missing, ", "), strings.Join(slices.Sorted(maps.Keys(definitions)), ", "))
}
