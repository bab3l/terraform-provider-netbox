package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	nbschema "github.com/bab3l/terraform-provider-netbox/internal/schema"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// objectResource holds what resources for one NetBox object have in common.
type objectResource struct {
	client *netbox.APIClient
}

// Configure adds the provider configured client to the resource.
func (r *objectResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// IdentitySchema defines the identity used for imports.
func (r *objectResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = nbschema.ImportIdentityWithCustomFieldsSchema()
}

// objectRequest sends a request, and returns the object in the response or nil
// after an error. action and object describe it in errors: "create", "virtual
// circuit". notFound, if set, handles an object that doesn't exist.
func objectRequest[T any](action, object string, wantStatus int, execute func() (*T, *http.Response, error), notFound func(), diags *diag.Diagnostics) *T {
	result, httpResp, err := execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if notFound == nil || !utils.HandleNotFound(httpResp, notFound) {
			diags.AddError(fmt.Sprintf("Could not %s %s", action, object), utils.FormatAPIError(action+" "+object, err, httpResp))
		}
		return nil
	}
	if !utils.ValidateStatusCode(diags, action+" "+object, httpResp, wantStatus) {
		return nil
	}
	return result
}

// deleteRequest sends a delete request. An object that is already gone is fine.
func deleteRequest(object string, execute func() (*http.Response, error), diags *diag.Diagnostics) {
	httpResp, err := execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		if !utils.HandleNotFound(httpResp, nil) {
			diags.AddError("Could not delete "+object, utils.FormatAPIError("delete "+object, err, httpResp))
		}
		return
	}
	utils.ValidateStatusCode(diags, "delete "+object, httpResp, http.StatusNoContent)
}

// objectID parses the ID in a state or plan.
func objectID(id types.String, diags *diag.Diagnostics) int64 {
	return referencedID("id", id, diags)
}

// importObject imports an object by ID, or by an identity that also names the
// custom fields to manage. load returns the state model of the object with these
// custom fields and all its tags.
func importObject(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, load func(id int64, customFields types.Set) any) {
	parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics)
	if !ok {
		utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
		return
	}
	if resp.Diagnostics.HasError() {
		return
	}
	id := objectID(types.StringValue(parsed.ID), &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}

	elemType := utils.GetCustomFieldsAttributeType().ElemType
	customFields := types.SetNull(elemType)
	if parsed.HasCustomFields {
		customFields = types.SetValueMust(elemType, []attr.Value{})
		if len(parsed.CustomFields) > 0 {
			var setDiags diag.Diagnostics
			customFields, setDiags = types.SetValueFrom(ctx, elemType, parsed.CustomFields)
			resp.Diagnostics.Append(setDiags...)
		}
	}
	data := load(id, customFields)
	if resp.Diagnostics.HasError() {
		return
	}

	if resp.Identity != nil {
		names, listDiags := types.ListValueFrom(ctx, types.StringType, parsed.CustomFieldItems)
		resp.Diagnostics.Append(listDiags...)
		resp.Diagnostics.Append(resp.Identity.Set(ctx, &utils.ImportIdentityCustomFieldsModel{
			ID:           types.StringValue(parsed.ID),
			CustomFields: names,
		})...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, data)...)
}

// attributeRequirement is what the server needs to accept an attribute.
type attributeRequirement struct {
	attribute  string
	capability netboxversion.Capability
}

// requireInPlan adds an error to the plan for the first configured attribute
// that the server is too old for. NetBox ignores fields it doesn't know. An empty
// set asks for nothing, so every server accepts it.
func requireInPlan(ctx context.Context, client *netbox.APIClient, req resource.ModifyPlanRequest, diags *diag.Diagnostics, requirements ...attributeRequirement) {
	if req.Plan.Raw.IsNull() {
		return // destroy
	}
	for _, requirement := range requirements {
		attribute := path.Root(requirement.attribute)
		var value attr.Value
		diags.Append(req.Config.GetAttribute(ctx, attribute, &value)...)
		if diags.HasError() {
			return
		}
		if set, ok := value.(types.Set); value.IsNull() || ok && !set.IsUnknown() && len(set.Elements()) == 0 {
			continue
		}
		if !netboxversion.Require(client, requirement.capability, attribute, diags) {
			return
		}
	}
}

// requiredIDAttribute is a required reference to an object that has no unique
// name, or whose name NetBox doesn't return.
func requiredIDAttribute(description string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description,
		Required:            true,
		Validators:          []validator.String{stringvalidator.RegexMatches(validators.IntegerRegex(), "must be a valid integer ID")},
	}
}

// referencedID parses the value of a requiredIDAttribute.
func referencedID(attribute string, value types.String, diags *diag.Diagnostics) int64 {
	id, err := utils.ParseID(value.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root(attribute), "Invalid ID", err.Error())
	}
	return id
}
