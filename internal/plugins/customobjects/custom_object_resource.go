package customobjects

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/planmodifiers"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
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
type CustomObjectResource struct{ configured }

// Attributes that the API has under the same names.
const (
	ownerName    = "owner"
	localContext = "local_context_data"
)

type customObjectModel struct {
	ID           types.String  `tfsdk:"id"`
	Type         types.String  `tfsdk:"type"`
	TypeID       types.String  `tfsdk:"type_id"`
	Fields       types.Dynamic `tfsdk:"fields"`
	Owner        types.String  `tfsdk:"owner"`
	LocalContext types.String  `tfsdk:"local_context_data"`
	Tags         types.Set     `tfsdk:"tags"`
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
		MarkdownDescription: "Manages an object of a type that `netbox_custom_object_type` or the NetBox UI defines." + experimental,
		Attributes: map[string]schema.Attribute{
			"id": nbschema.IDAttribute("custom object"),
			"type": schema.StringAttribute{
				MarkdownDescription: "ID or slug of the custom object type. Another type creates a new object. Use the ID for a type that the same configuration manages, because its slug can change.",
				Required:            true,
			},
			"type_id": schema.StringAttribute{
				MarkdownDescription: "ID of the custom object type. Unlike the slug, it always means the same type.",
				Computed:            true,
			},
			"fields": schema.DynamicAttribute{
				MarkdownDescription: "The fields of the object, by name, such as `{ hostname = \"web\", cpu_cores = 8 }`.\n" +
					"  - A selection is its value, and an object is its ID. Selections and objects of a field for several are a list, whose order doesn't matter.\n" +
					"  - If a field accepts several types of objects, each is `{ object_type = \"dcim.device\", object_id = netbox_device.web.id }`. For a custom object, use the `object_type` of its `netbox_custom_object_type`, or `custom-objects.` and the slug.\n" +
					"  - Coordinates are two fields, `<name>_latitude` and `<name>_longitude`. The title of a URL is `<name>_title`.\n" +
					"  - Fields that aren't configured are not managed. Removing a field clears it in NetBox.",
				Required: true,
			},
			ownerName: schema.StringAttribute{
				MarkdownDescription: "ID or name of the owner of the object, which `netbox_owner` manages. An owner that isn't configured is not managed. Removing the attribute clears it in NetBox.",
				Optional:            true,
			},
			localContext: schema.StringAttribute{
				MarkdownDescription: "Local config context data, serialized as JSON. The type needs `config_context_enabled`. Data that isn't configured is not managed. Removing the attribute clears it in NetBox.",
				Optional:            true,
				Validators:          []validator.String{jsonObject{}},
				PlanModifiers:       []planmodifier.String{planmodifiers.IgnoreJSONFormatting()},
			},
			"tags": nbschema.TagsSlugAttribute(),
		},
	}
}

// IdentitySchema defines what identifies the object in an import.
func (r *CustomObjectResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
		"type": identityschema.StringAttribute{RequiredForImport: true, Description: "ID of the custom object type. An import also accepts the slug."},
		"id":   identityschema.StringAttribute{RequiredForImport: true, Description: "ID of the object, which is only unique within its type."},
	}}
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
	var state customObjectModel
	isNew := req.State.Raw.IsNull()
	if !isNew {
		resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}
	if plan.Type.IsUnknown() {
		if !isNew {
			resp.RequiresReplace = append(resp.RequiresReplace, path.Root("type"))
		}
		return
	}
	objectType, err := findType(ctx, r.client, plan.Type.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return
	}
	switch {
	case objectType == nil && isNew:
		return // The same apply may create it.
	case objectType == nil && !plan.Type.Equal(state.Type):
		// Replacing the object would delete it, and then fail if the type is wrong.
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Unknown custom object type",
			fmt.Sprintf("NetBox has no custom object type with the ID or slug %q, so the existing object can't move to it. "+
				"If the same apply creates the type or changes its slug, refer to the ID of its resource instead.", plan.Type.ValueString()))
		return
	case objectType == nil:
		return
	case !isNew && objectType.idText() != state.TypeID.ValueString():
		resp.RequiresReplace = append(resp.RequiresReplace, path.Root("type"))
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("type_id"), types.StringUnknown())...)
		return
	case !isNew:
		// The ID and the slug are the same type.
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("type"), state.Type)...)
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("type_id"), state.TypeID)...)
	}
	planned, ok := elements(plan.Fields)
	if !ok {
		return
	}
	definitions := objectType.fields()
	if missing := undefined(planned, definitions); len(missing) > 0 {
		// The same apply may create them, so this can't be an error yet.
		resp.Diagnostics.AddAttributeWarning(path.Root("fields"), "Unknown fields",
			undefinedMessage(plan.Type.ValueString(), missing, definitions)+" The apply will fail, unless it also creates them.")
		return
	}
	current, ok := elements(state.Fields)
	if isNew || !ok || !fullyKnown(plan.Fields) || len(current) != len(planned) {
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
	if objectType := r.write(ctx, &plan, nil, &resp.Diagnostics); objectType != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setIdentity(ctx, resp.Identity, objectType, plan.ID, &resp.Diagnostics)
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
	if objectType := r.write(ctx, &plan, &state, &resp.Diagnostics); objectType != nil {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		setIdentity(ctx, resp.Identity, objectType, plan.ID, &resp.Diagnostics)
	}
}

// write creates the object, or updates it if there is a state. It returns the type
// of the object, or nil after an error.
func (r *CustomObjectResource) write(ctx context.Context, plan, state *customObjectModel, diags *diag.Diagnostics) *objectType {
	name := plan.Type.ValueString()
	if state != nil {
		name = state.typeReference()
	}
	planned, _ := elements(plan.Fields)
	found, err := findType(ctx, r.client, name)
	if err == nil && found != nil && len(undefined(planned, found.fields())) > 0 {
		// Something other than this provider may have added the fields.
		forgetTypes(r.client)
		found, err = findType(ctx, r.client, name)
	}
	if err != nil {
		diags.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return nil
	}
	if found == nil {
		diags.AddAttributeError(path.Root("type"), "Unknown custom object type", fmt.Sprintf("NetBox has no custom object type with the ID or slug %q.", name))
		return nil
	}
	definitions := found.fields()
	// NetBox ignores fields that it doesn't know.
	if missing := undefined(planned, definitions); len(missing) > 0 {
		diags.AddAttributeError(path.Root("fields"), "Unknown fields", undefinedMessage(found.Slug, missing, definitions))
		return nil
	}

	var previous map[string]attr.Value
	isNew := state == nil
	if isNew {
		state = &customObjectModel{}
	}
	previous, _ = elements(state.Fields)
	references, body := newReferenceTypes(ctx, r.client), map[string]any{}
	for name, f := range definitions {
		// Version 1.0 of the plugin fails on a new object without a value for these.
		if isNew && f.Default != nil && (f.Kind == kindDate || f.Kind == kindDatetime) {
			body[name] = f.Default
		}
	}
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
	r.addOwner(ctx, plan, state, body, diags)
	switch {
	case !plan.LocalContext.IsNull() && !found.ConfigContext:
		diags.AddAttributeError(path.Root(localContext), "Config context not enabled", fmt.Sprintf("The custom object type %s doesn't have config_context_enabled.", found.Slug))
	case !plan.LocalContext.IsNull():
		body[localContext] = json.RawMessage(plan.LocalContext.ValueString())
	case !state.LocalContext.IsNull():
		body[localContext] = nil
	}
	if diags.HasError() {
		return nil
	}

	method, address, action := http.MethodPost, objectPath(found.Slug, ""), "create"
	if !isNew {
		method, address, action = http.MethodPatch, objectPath(found.Slug, plan.ID.ValueString()), "update"
	}
	var saved map[string]any
	if err := request(ctx, r.client, method, address, body, &saved); err != nil {
		diags.AddError(fmt.Sprintf("Could not %s custom object", action), err.Error())
		return nil
	}
	plan.ID, plan.TypeID = types.StringValue(scalar(saved["id"])), types.StringValue(found.idText())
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
	return found
}

// addOwner adds the owner to a request, or null if it is no longer configured.
func (r *CustomObjectResource) addOwner(ctx context.Context, plan, state *customObjectModel, body map[string]any, diags *diag.Diagnostics) {
	if plan.Owner.IsNull() {
		if !state.Owner.IsNull() {
			body[ownerName] = nil
		}
		return
	}
	id, lookupDiags := netboxlookup.LookupOwner(ctx, r.client, plan.Owner.ValueString())
	diags.Append(lookupDiags...)
	body[ownerName] = id
}

// Read refreshes the fields in the state. After an import, it adds every field
// that has a value.
func (r *CustomObjectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state customObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := findType(ctx, r.client, state.typeReference())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("type"), "Error reading custom object type", err.Error())
		return
	}
	var saved map[string]any
	if found != nil {
		state.TypeID = types.StringValue(found.idText())
		if _, isID := utils.ParseReferenceID(state.Type.ValueString()); !isID {
			state.Type = types.StringValue(found.Slug) // It may have changed.
		}
		setIdentity(ctx, resp.Identity, found, state.ID, &resp.Diagnostics)
		err = request(ctx, r.client, http.MethodGet, objectPath(found.Slug, state.ID.ValueString()), nil, &saved)
	}
	switch {
	case found == nil || isNotFound(err):
		// Without the plugin, every object seems to be gone.
		if plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics) {
			if resp.Identity != nil && resp.Identity.Raw.IsNull() { // The framework wants one even now.
				resp.Diagnostics.Append(resp.Identity.Set(ctx, customObjectIdentity{Type: state.Type, ID: state.ID})...)
			}
			resp.State.RemoveResource(ctx)
		}
		return
	case err != nil:
		resp.Diagnostics.AddError("Could not read custom object", err.Error())
		return
	}

	current, managed := elements(state.Fields)
	state.Tags = tagsFrom(ctx, state.Tags, saved, !managed, &resp.Diagnostics)
	state.refreshOwnerAndContext(saved, !managed, &resp.Diagnostics)

	references, refreshed, changed := newReferenceTypes(ctx, r.client), map[string]attr.Value{}, !managed
	for name, f := range found.fields() {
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

// typeReference returns what finds the type of an existing object. A slug can
// change, or mean another type later.
func (m *customObjectModel) typeReference() string {
	if utils.IsSet(m.TypeID) {
		return m.TypeID.ValueString()
	}
	return m.Type.ValueString()
}

// refreshOwnerAndContext updates these if they are configured, or if all is true.
func (m *customObjectModel) refreshOwnerAndContext(saved map[string]any, all bool, diags *diag.Diagnostics) {
	if all || !m.Owner.IsNull() {
		owner, exists := saved[ownerName].(map[string]any)
		m.Owner = utils.UpdateOptionalReferenceAttribute(m.Owner, exists, scalar(owner["name"]), "", int64From(owner["id"]).ValueInt64())
	}
	if all || !m.LocalContext.IsNull() {
		data := saved[localContext]
		if data == nil {
			m.LocalContext = types.StringNull()
			return
		}
		text, err := json.Marshal(data)
		if err != nil {
			diags.AddAttributeError(path.Root(localContext), "Could not read local context data", err.Error())
			return
		}
		if m.LocalContext.IsNull() || !utils.JSONEqual(m.LocalContext.ValueString(), string(text)) {
			m.LocalContext = types.StringValue(string(text))
		}
	}
}

// Delete deletes the object.
func (r *CustomObjectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state customObjectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := findType(ctx, r.client, state.typeReference())
	if err == nil && found != nil {
		err = request(ctx, r.client, http.MethodDelete, objectPath(found.Slug, state.ID.ValueString()), nil, nil)
	}
	switch {
	case found == nil && err == nil || isNotFound(err):
		plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics)
	case err != nil:
		resp.Diagnostics.AddError("Could not delete custom object", err.Error())
	}
}

// ImportState imports an object by "<ID or slug of the type>/<ID>" or by its identity.
func (r *CustomObjectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	slug, id, _ := strings.Cut(req.ID, "/")
	if req.ID == "" && req.Identity != nil && !req.Identity.Raw.IsNull() {
		var identity customObjectIdentity
		resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)
		slug, id = identity.Type.ValueString(), identity.ID.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := utils.ParseID(id); err != nil || slug == "" {
		resp.Diagnostics.AddError("Invalid import ID", "The ID must be the ID or slug of the type and the ID of the object, such as dhcp_scope/12.")
		return
	}
	if !plugin.Require(ctx, r.client, path.Root("type"), &resp.Diagnostics) {
		return
	}
	found, err := findType(ctx, r.client, slug)
	if err == nil && found == nil {
		err = fmt.Errorf("NetBox has no custom object type with the ID or slug %q, or the API token can't read it", slug)
	}
	if err != nil {
		resp.Diagnostics.AddError("Could not import custom object", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type"), slug)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("type_id"), found.idText())...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	setIdentity(ctx, resp.Identity, found, types.StringValue(id), &resp.Diagnostics)
}

// setIdentity uses the ID of the type, because an identity can't change and a slug
// can.
func setIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, objectType *objectType, id types.String, diags *diag.Diagnostics) {
	if identity != nil {
		diags.Append(identity.Set(ctx, customObjectIdentity{Type: types.StringValue(objectType.idText()), ID: id})...)
	}
}

func objectPath(slug, id string) string {
	address := url.PathEscape(slug) + "/"
	if id != "" {
		address += url.PathEscape(id) + "/"
	}
	return address
}

// tagsFrom returns the slugs of the tags of an object. Unless all is true, it
// leaves out those that Terraform doesn't manage.
func tagsFrom(ctx context.Context, current types.Set, saved map[string]any, all bool, diags *diag.Diagnostics) types.Set {
	data, err := json.Marshal(saved["tags"])
	var tags []netbox.NestedTag
	if err == nil {
		err = json.Unmarshal(data, &tags)
	}
	if err != nil {
		diags.AddAttributeError(path.Root("tags"), "Could not read the tags", err.Error())
		return current
	}
	if all {
		return utils.PopulateTagsSlugFromAPI(ctx, len(tags) > 0, tags, current)
	}
	return utils.PopulateTagsSlugFilteredToOwned(ctx, len(tags) > 0, tags, current)
}

// jsonObject accepts a serialized JSON object.
type jsonObject struct{}

func (jsonObject) Description(context.Context) string { return "must be a JSON object" }

func (v jsonObject) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (jsonObject) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if !utils.IsSet(req.ConfigValue) {
		return
	}
	var object map[string]any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &object); err != nil || object == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object", fmt.Sprintf("%s must be a JSON object, such as jsonencode({ mtu = 9000 }).", req.Path))
	}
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
