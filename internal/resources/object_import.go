package resources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// importObject imports an object with tags and custom fields by ID or identity.
// It sets what Read can't find out: which tags belong to the resource, which are
// all of the object's, and which custom fields do, which are those named in the
// identity. Read adds everything else.
func importObject[T interface{ GetTags() []netbox.NestedTag }](
	ctx context.Context,
	objectName string,
	retrieve func(ctx context.Context, id int64) (T, *http.Response, error),
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
) {
	utils.ImportStatePassthroughIDWithValidation(ctx, req, resp, path.Root("id"), true)
	if resp.Diagnostics.HasError() {
		return
	}
	var importedID types.String
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("id"), &importedID)...)
	id, err := utils.ParseID(importedID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid ID", err.Error())
		return
	}
	object, httpResp, err := retrieve(ctx, id)
	defer utils.CloseResponseBody(httpResp)
	if utils.HandleNotFound(httpResp, nil) {
		return // Read finds that out too, and then Terraform says it.
	}
	if err != nil {
		resp.Diagnostics.AddError("Error importing "+objectName, utils.FormatAPIError(fmt.Sprintf("read %s ID %d", objectName, id), err, httpResp))
		return
	}

	tags := utils.PopulateTagsSlugFromAPI(ctx, true, object.GetTags(), types.SetNull(types.StringType))
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tags"), tags)...)

	parsed, ok := utils.ParseImportIdentityCustomFields(ctx, req.Identity, &resp.Diagnostics)
	if !ok || !parsed.HasCustomFields || resp.Diagnostics.HasError() {
		return
	}
	elemType := utils.GetCustomFieldsAttributeType().ElemType
	customFields := types.SetValueMust(elemType, []attr.Value{})
	if len(parsed.CustomFields) > 0 {
		owned, diags := types.SetValueFrom(ctx, elemType, parsed.CustomFields)
		resp.Diagnostics.Append(diags...)
		customFields = owned
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("custom_fields"), customFields)...)
}
