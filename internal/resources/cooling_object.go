package resources

import (
	"context"
	"fmt"
	"maps"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/choices"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxlookup"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
)

// coolingObject describes a type of cooling object: what differs between the
// resources for cooling sources, feeds, intakes, outflows and their templates.
type coolingObject[Model, Request, Object any] struct {
	typeName    string // without the provider: "cooling_source"
	name        string // in messages: "cooling source"
	description string
	attributes  map[string]schema.Attribute
	// parents are the attributes that NetBox can't change on an existing object.
	parents []templateParent

	id func(*Model) *types.String
	// customFields is nil for objects without tags and custom fields.
	customFields func(*Model) *types.Set
	// owner and ownerOf return the owner in the model and in the object from the
	// API. They are set if customFields is.
	owner   func(*Model) *OwnerModel
	ownerOf func(*Object) netbox.NullableBriefOwner
	// buildRequest gets an empty state for Create.
	buildRequest func(ctx context.Context, client *netbox.APIClient, plan, state *Model, diags *diag.Diagnostics) *Request
	mapToState   func(ctx context.Context, object *Object, data *Model, diags *diag.Diagnostics)

	create   func(ctx context.Context, api netbox.DcimAPI, request Request) (*Object, *http.Response, error)
	retrieve func(ctx context.Context, api netbox.DcimAPI, id int64) (*Object, *http.Response, error)
	update   func(ctx context.Context, api netbox.DcimAPI, id int64, request Request) (*Object, *http.Response, error)
	destroy  func(ctx context.Context, api netbox.DcimAPI, id int64) (*http.Response, error)
}

// coolingResource is the resource for a type of cooling object.
type coolingResource[Model, Request, Object any] struct {
	coolingObject[Model, Request, Object]
	client *netbox.APIClient
}

// taggedCoolingResource is a coolingResource for objects with tags and custom
// fields, which can be imported by identity.
type taggedCoolingResource[Model, Request, Object any] struct {
	coolingResource[Model, Request, Object]
}

// Ensure provider defined types fully satisfy framework interfaces.
var (
	_ resource.ResourceWithConfigure   = &coolingResource[struct{}, struct{}, struct{}]{}
	_ resource.ResourceWithModifyPlan  = &coolingResource[struct{}, struct{}, struct{}]{}
	_ resource.ResourceWithImportState = &coolingResource[struct{}, struct{}, struct{}]{}
	_ resource.ResourceWithImportState = &taggedCoolingResource[struct{}, struct{}, struct{}]{}
	_ resource.ResourceWithIdentity    = &taggedCoolingResource[struct{}, struct{}, struct{}]{}
)

func newCoolingResource[Model, Request, Object any](object coolingObject[Model, Request, Object]) resource.Resource {
	base := coolingResource[Model, Request, Object]{coolingObject: object}
	if object.customFields == nil {
		return &base
	}
	return &taggedCoolingResource[Model, Request, Object]{base}
}

// Metadata returns the resource type name.
func (r *coolingResource[Model, Request, Object]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.typeName
}

// Schema defines the schema for the resource.
func (r *coolingResource[Model, Request, Object]) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{"id": nbschema.IDAttribute(r.name)}
	maps.Copy(attributes, nbschema.DescriptionOnlyAttributes(r.name))
	if r.customFields != nil {
		attributes["tags"] = nbschema.TagsSlugAttribute()
		attributes["owner"] = ownerAttribute()
		attributes["custom_fields"] = nbschema.CustomFieldsAttribute()
	}
	maps.Copy(attributes, r.attributes)
	resp.Schema = schema.Schema{MarkdownDescription: r.description + " Requires NetBox 4.7 or later.", Attributes: attributes}
}

// IdentitySchema defines the identity used for imports.
func (r *taggedCoolingResource[Model, Request, Object]) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// Configure adds the provider configured client to the resource.
func (r *coolingResource[Model, Request, Object]) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan refuses NetBox releases without cooling objects, and replaces the
// object when its parent changes.
func (r *coolingResource[Model, Request, Object]) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	requireRelease(r.client, netboxversion.Cooling, "name", req, resp)
	if !resp.Diagnostics.HasError() {
		replaceOnTemplateParentChange(ctx, r.client, req, resp, r.parents...)
	}
}

// Create creates the resource and sets the initial Terraform state.
func (r *coolingResource[Model, Request, Object]) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data, empty Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, r.client, &data, &empty, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Creating "+r.name)
	object, httpResp, err := r.create(ctx, r.client.DcimAPI, *request)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error creating "+r.name, utils.FormatAPIError("create "+r.name, err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "create "+r.name, httpResp, http.StatusCreated) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	if r.customFields != nil {
		r.owner(&data).ownerApplied(ctx, r.ownerOf(object), req.Config, resp.Private, &resp.Diagnostics)
		utils.SetIdentityCustomFields(ctx, resp.Identity, *r.id(&data), *r.customFields(&data), &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Read refreshes the Terraform state with the latest data.
func (r *coolingResource[Model, Request, Object]) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := r.parseID(&data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	object, httpResp, err := r.retrieve(ctx, r.client.DcimAPI, id)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, func() { utils.RemoveMissingResource(ctx, req, resp) }) {
			return
		}
		resp.Diagnostics.AddError("Error reading "+r.name, utils.FormatAPIError(fmt.Sprintf("read %s ID %d", r.name, id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "read "+r.name, httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &data, &resp.Diagnostics)
	if r.customFields != nil {
		r.owner(&data).ownerRead(ctx, r.ownerOf(object), resp.Private, &resp.Diagnostics)
		utils.SetIdentityCustomFields(ctx, resp.Identity, *r.id(&data), *r.customFields(&data), &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// Update updates the resource and sets the updated Terraform state on success.
func (r *coolingResource[Model, Request, Object]) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var state, plan Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	id := r.parseID(&state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	request := r.buildRequest(ctx, r.client, &plan, &state, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Updating "+r.name, map[string]interface{}{"id": id})
	object, httpResp, err := r.update(ctx, r.client.DcimAPI, id, *request)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		resp.Diagnostics.AddError("Error updating "+r.name, utils.FormatAPIError(fmt.Sprintf("update %s ID %d", r.name, id), err, httpResp))
		return
	}
	if !utils.ValidateStatusCode(&resp.Diagnostics, "update "+r.name, httpResp, http.StatusOK) {
		return
	}
	r.mapToState(ctx, object, &plan, &resp.Diagnostics)
	if r.customFields != nil {
		r.owner(&plan).ownerApplied(ctx, r.ownerOf(object), req.Config, resp.Private, &resp.Diagnostics)
		utils.SetIdentityCustomFields(ctx, resp.Identity, *r.id(&plan), *r.customFields(&plan), &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete deletes the resource and removes the Terraform state on success.
func (r *coolingResource[Model, Request, Object]) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	id := r.parseID(&data, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	tflog.Debug(ctx, "Deleting "+r.name, map[string]interface{}{"id": id})
	httpResp, err := r.destroy(ctx, r.client.DcimAPI, id)
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if utils.HandleNotFound(httpResp, nil) {
			return
		}
		resp.Diagnostics.AddError("Error deleting "+r.name, utils.FormatAPIError(fmt.Sprintf("delete %s ID %d", r.name, id), err, httpResp))
		return
	}
	utils.ValidateStatusCode(&resp.Diagnostics, "delete "+r.name, httpResp, http.StatusNoContent)
}

// ImportState imports an existing object by ID.
func (r *coolingResource[Model, Request, Object]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
}

type withTags interface{ GetTags() []netbox.NestedTag }

// ImportState imports an existing object by ID or identity.
func (r *taggedCoolingResource[Model, Request, Object]) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importObject(ctx, r.name, func(ctx context.Context, id int64) (withTags, *http.Response, error) {
		object, httpResp, err := r.retrieve(ctx, r.client.DcimAPI, id)
		tagged, _ := any(object).(withTags)
		return tagged, httpResp, err
	}, req, resp)
}

func (r *coolingResource[Model, Request, Object]) parseID(data *Model, diags *diag.Diagnostics) int64 {
	if diags.HasError() {
		return 0
	}
	id, err := utils.ParseID(r.id(data).ValueString())
	if err != nil {
		diags.AddError("Invalid ID", err.Error())
	}
	return id
}

// NetBox can't move a component to another device.
var coolingDevice = templateParent{
	attribute: "device",
	same: func(ctx context.Context, client *netbox.APIClient, state, plan string) (bool, diag.Diagnostics) {
		return sameObject(ctx, state, plan, netboxlookup.DeviceLookupConfig(client))
	},
}

// The attributes that several cooling objects have.

func coolingComponentAttributes(name string, more map[string]schema.Attribute) map[string]schema.Attribute {
	attributes := map[string]schema.Attribute{
		"device": nbschema.RequiredReferenceAttributeWithDiffSuppress("device", "The device the "+name+" belongs to (ID or name). Changing it to another device replaces the "+name+"."),
		"name":   nbschema.NameAttribute(name, 64),
		"label": schema.StringAttribute{
			MarkdownDescription: "Physical label of the " + name + ".",
			Optional:            true,
			Validators:          []validator.String{stringvalidator.LengthAtMost(64)},
		},
		"type": schema.StringAttribute{
			MarkdownDescription: "Type of connector. Valid values: " + choices.List(netbox.AllowedCoolingIntakeTypeValueEnumValues) + ".",
			Optional:            true,
			Validators:          []validator.String{choices.OneOf(netbox.AllowedCoolingIntakeTypeValueEnumValues)},
		},
	}
	maps.Copy(attributes, coolingQuantity("diameter", "Inner diameter of the connection", choices.List(netbox.AllowedCoolingIntakeDiameterUnitValueEnumValues),
		choices.OneOf(netbox.AllowedCoolingIntakeDiameterUnitValueEnumValues)))
	maps.Copy(attributes, more)
	return attributes
}

func coolingTemplateAttributes(name string, more map[string]schema.Attribute) map[string]schema.Attribute {
	deviceType := nbschema.ReferenceAttributeWithDiffSuppress("device_type",
		"The device type ID or slug. Exactly one of `device_type` and `module_type` must be specified. Changing it to another object replaces the template.")
	deviceType.Validators = []validator.String{stringvalidator.ExactlyOneOf(path.MatchRoot("device_type"), path.MatchRoot("module_type"))}
	attributes := coolingComponentAttributes(name, more)
	delete(attributes, "device")
	attributes["device_type"] = deviceType
	attributes["module_type"] = nbschema.ReferenceAttributeWithDiffSuppress("module_type",
		"The module type ID or model name. Exactly one of `device_type` and `module_type` must be specified. Changing it to another object replaces the template.")
	attributes["name"] = schema.StringAttribute{
		MarkdownDescription: "Name of the " + name + ". Use `{module}` as a substitution for the module bay position when attached to a module type.",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 64)},
	}
	return attributes
}

func coolingFlowAttributes(description string) map[string]schema.Attribute {
	return coolingQuantity("max_flow", description, choices.List(netbox.AllowedCoolingIntakeMaxFlowUnitValueEnumValues),
		choices.OneOf(netbox.AllowedCoolingIntakeMaxFlowUnitValueEnumValues))
}

// coolingQuantity returns an attribute and the one for its unit. NetBox rejects
// a quantity without a unit, and drops a unit without a quantity.
func coolingQuantity(name, description, units string, validUnit validator.String) map[string]schema.Attribute {
	unit := name + "_unit"
	return map[string]schema.Attribute{
		name: schema.Float64Attribute{
			MarkdownDescription: description + ", with at most two decimals. Requires `" + unit + "`.",
			Optional:            true,
			Validators:          []validator.Float64{float64validator.AtLeast(0.01), float64validator.AlsoRequires(path.MatchRoot(unit))},
		},
		unit: schema.StringAttribute{
			MarkdownDescription: "Unit of `" + name + "`. Valid values: " + units + ". Requires `" + name + "`.",
			Optional:            true,
			Validators:          []validator.String{validUnit, stringvalidator.AlsoRequires(path.MatchRoot(name))},
		},
	}
}

func coolingCapacityAttribute(description string) schema.Float64Attribute {
	return schema.Float64Attribute{
		MarkdownDescription: description + " in kilowatts, with at most two decimals.",
		Optional:            true,
		Validators:          []validator.Float64{float64validator.AtLeast(0)},
	}
}

func coolingStatusAttribute(name, values string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "Status of the " + name + ". Valid values: " + values + ". Default: `active`.",
		Optional:            true,
		Computed:            true,
		Default:             stringdefault.StaticString("active"),
	}
}

// coolingReference looks up an optional reference. The result is nil without one, which
// clears it in NetBox.
func coolingReference(
	ctx context.Context,
	client *netbox.APIClient,
	value types.String,
	lookup func(context.Context, *netbox.APIClient, string) (*int64, diag.Diagnostics),
	diags *diag.Diagnostics,
) netbox.NullableInt64 {
	if !utils.IsSet(value) {
		return *netbox.NewNullableInt64(nil)
	}
	return *netbox.NewNullableInt64(coolingRequiredReference(ctx, client, value, lookup, diags))
}

// coolingRequiredReference looks up a reference. The result is never nil.
func coolingRequiredReference(
	ctx context.Context,
	client *netbox.APIClient,
	value types.String,
	lookup func(context.Context, *netbox.APIClient, string) (*int64, diag.Diagnostics),
	diags *diag.Diagnostics,
) *int64 {
	id, lookupDiags := lookup(ctx, client, value.ValueString())
	diags.Append(lookupDiags...)
	if id == nil {
		return new(int64)
	}
	return id
}

// coolingChoice returns a choice for a request, or nil without a value.
func coolingChoice[T ~string](value types.String) *T {
	if !utils.IsSet(value) {
		return nil
	}
	choice := T(value.ValueString())
	return &choice
}

// coolingChoiceFromAPI returns a choice for the state, or null without a value.
func coolingChoiceFromAPI[T ~string](value T) types.String {
	if value == "" {
		return types.StringNull()
	}
	return types.StringValue(string(value))
}
