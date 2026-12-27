package utils

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// RemoveMissingResource is for a Read that didn't find the object in NetBox. It
// removes the resource from the state.
//
// Every Read must return an identity if the resource can have one, even for an
// object that is gone. There is none yet after an import by ID and in a state
// from a provider release without identities. Terraform would then report a bug
// in the provider instead of the missing object.
func RemoveMissingResource(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	resp.State.RemoveResource(ctx)
	if resp.Identity == nil || !resp.Identity.Raw.IsFullyNull() {
		return
	}
	id := stateID(ctx, req.State, &resp.Diagnostics)
	SetIdentityCustomFields(ctx, resp.Identity, id, types.SetNull(GetCustomFieldsAttributeType().ElemType), &resp.Diagnostics)
}

// stateID returns the ID as a string, which a few resources have as a number.
func stateID(ctx context.Context, state tfsdk.State, diags *diag.Diagnostics) types.String {
	attribute, d := state.Schema.AttributeAtPath(ctx, path.Root("id"))
	diags.Append(d...)
	if attribute != nil && attribute.GetType().Equal(types.Int64Type) {
		var number types.Int64
		diags.Append(state.GetAttribute(ctx, path.Root("id"), &number)...)
		return types.StringValue(strconv.FormatInt(number.ValueInt64(), 10))
	}
	var id types.String
	diags.Append(state.GetAttribute(ctx, path.Root("id"), &id)...)
	return id
}
