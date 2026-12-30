package customobjects

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// configured is what every resource of the plugin has.
type configured struct {
	client *netbox.APIClient
}

// Configure stores the client.
func (c *configured) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	c.client = clientFrom(req.ProviderData, &resp.Diagnostics)
}

func clientFrom(data any, diags *diag.Diagnostics) *netbox.APIClient {
	if data == nil {
		return nil // Terraform only validates the configuration.
	}
	client, ok := data.(*netbox.APIClient)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", data))
	}
	return client
}

// definitionResource is what the resources for types, fields and constraints
// have in common. They are objects with an ID below one path.
type definitionResource struct {
	configured
	object string // in messages
	path   string
}

type definitionIdentity struct {
	ID types.String `tfsdk:"id"`
}

// IdentitySchema defines what identifies the object in an import.
func (r *definitionResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{Attributes: map[string]identityschema.Attribute{
		"id": identityschema.StringAttribute{RequiredForImport: true, Description: "ID of the " + r.object + "."},
	}}
}

// ImportState imports an object by its ID.
func (r *definitionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id := req.ID
	if id == "" && req.Identity != nil && !req.Identity.Raw.IsNull() {
		var identity definitionIdentity
		resp.Diagnostics.Append(req.Identity.Get(ctx, &identity)...)
		id = identity.ID.ValueString()
	}
	if _, err := utils.ParseID(id); err != nil {
		resp.Diagnostics.AddError("Invalid import ID", "The ID must be the numeric ID of the "+r.object+" in NetBox.")
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	setDefinitionIdentity(ctx, resp.Identity, types.StringValue(id), &resp.Diagnostics)
}

func setDefinitionIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, id types.String, diags *diag.Diagnostics) {
	if identity != nil {
		diags.Append(identity.Set(ctx, definitionIdentity{ID: id})...)
	}
}

// save creates the object, or updates it if it has an ID. It returns what NetBox
// has then, or nil after an error.
func (r *definitionResource) save(ctx context.Context, id types.String, body map[string]any, diags *diag.Diagnostics) map[string]any {
	method, address, action := http.MethodPost, r.path, "create"
	if utils.IsSet(id) {
		method, address, action = http.MethodPatch, r.path+url.PathEscape(id.ValueString())+"/", "update"
	}
	var saved map[string]any
	if err := changeDefinition(ctx, r.client, method, address, body, &saved); err != nil {
		diags.AddError(fmt.Sprintf("Could not %s %s", action, r.object), err.Error())
		return nil
	}
	return saved
}

// read returns the object, or nil after an error and if it is gone.
func (r *definitionResource) read(ctx context.Context, id types.String, resp *resource.ReadResponse) map[string]any {
	setDefinitionIdentity(ctx, resp.Identity, id, &resp.Diagnostics)
	var saved map[string]any
	err := request(ctx, r.client, http.MethodGet, r.path+url.PathEscape(id.ValueString())+"/", nil, &saved)
	switch {
	case isNotFound(err):
		// Without the plugin, everything seems to be gone.
		if plugin.Require(ctx, r.client, path.Root("id"), &resp.Diagnostics) {
			resp.State.RemoveResource(ctx)
		}
		return nil
	case err != nil:
		resp.Diagnostics.AddError("Could not read "+r.object, err.Error())
		return nil
	}
	return saved
}

func (r *definitionResource) delete(ctx context.Context, id types.String, diags *diag.Diagnostics) {
	err := changeDefinition(ctx, r.client, http.MethodDelete, r.path+url.PathEscape(id.ValueString())+"/", nil, nil)
	switch {
	case isNotFound(err):
		plugin.Require(ctx, r.client, path.Root("id"), diags)
	case err != nil:
		diags.AddError("Could not delete "+r.object, err.Error())
	}
}

// Attributes. NetBox has a value for each of these, so that a removed attribute
// gets the default.

func optionalString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: description, Optional: true, Validators: validators}
}

func defaultString(description, value string, choices ...string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%s`.", description, value), Optional: true, Computed: true,
		Default: stringdefault.StaticString(value), Validators: []validator.String{stringvalidator.OneOf(choices...)},
	}
}

func defaultBool(description string, value bool) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%t`.", description, value), Optional: true, Computed: true,
		Default: booldefault.StaticBool(value),
	}
}

func defaultInt64(description string, value int64) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("%s Defaults to `%d`.", description, value), Optional: true, Computed: true,
		Default: int64default.StaticInt64(value),
	}
}

func isID() validator.String {
	return stringvalidator.RegexMatches(validators.IntegerRegex(), "must be the numeric ID of the object")
}

// Conversions of what NetBox returned.

// textFrom keeps a configured text that only differs in the white space around it,
// which NetBox removes. An empty one is not null.
func textFrom(current types.String, value any) types.String {
	text := scalar(value)
	if utils.IsSet(current) && strings.TrimSpace(current.ValueString()) == strings.TrimSpace(text) {
		return current
	}
	if text == "" {
		return types.StringNull()
	}
	return types.StringValue(text)
}

func boolFrom(value any) types.Bool {
	set, _ := value.(bool)
	return types.BoolValue(set)
}

func int64From(value any) types.Int64 {
	if number, err := strconv.ParseInt(scalar(value), 10, 64); err == nil {
		return types.Int64Value(number)
	}
	return types.Int64Null()
}

func numberFrom(value any) types.Number {
	converted, err := fromJSON(value)
	if number, ok := converted.(types.Number); ok && err == nil {
		return number
	}
	return types.NumberNull()
}

// nullable returns what to send for a number: null clears it.
func nullable(value attr.Value) any {
	converted, _ := toJSON(value)
	return converted
}

// dynamicFrom keeps the current value if it means the same as that of NetBox.
func dynamicFrom(current types.Dynamic, value any, same func(a, b any) bool) (types.Dynamic, error) {
	if !current.IsUnknown() {
		if old, err := toJSON(current); err == nil && same(old, value) {
			return current, nil
		}
	}
	return dynamicValue(value)
}

func dynamicValue(value any) (types.Dynamic, error) {
	converted, err := fromJSON(value)
	if err != nil || value == nil {
		return types.DynamicNull(), err
	}
	return types.DynamicValue(converted), nil
}

// sameDynamic reports whether two known values mean the same.
func sameDynamic(a, b types.Dynamic, same func(a, b any) bool) bool {
	if !fullyKnown(a) || !fullyKnown(b) {
		return false
	}
	x, err := toJSON(a)
	if err != nil {
		return false
	}
	y, err := toJSON(b)
	return err == nil && same(x, y)
}
