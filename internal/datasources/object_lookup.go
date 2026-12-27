package datasources

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// objectDataSource holds what data sources for one NetBox object have in common.
type objectDataSource struct {
	client *netbox.APIClient
}

// Configure adds the provider configured client to the data source.
func (d *objectDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*netbox.APIClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Data Source Configure Type",
			fmt.Sprintf("Expected *netbox.APIClient, got: %T. Please report this issue to the provider developers.", req.ProviderData),
		)
		return
	}
	d.client = client
}

// requireLookup checks that the server has the objects to look up. The error
// names the first of the lookup attributes that is set.
func (d *objectDataSource) requireLookup(capability netboxversion.Capability, id types.String, otherAttribute string, diags *diag.Diagnostics) bool {
	attribute := otherAttribute
	if !id.IsNull() {
		attribute = "id"
	}
	return netboxversion.Require(d.client, capability, path.Root(attribute), diags)
}

// lookupRequest sends a request, and returns the response or nil after an
// error. object describes what it reads: "virtual circuit".
func lookupRequest[T any](object string, execute func() (*T, *http.Response, error), diags *diag.Diagnostics) *T {
	result, httpResp, err := execute()
	defer utils.CloseResponseBody(httpResp)
	if err != nil {
		diags.AddError("Could not read "+object, utils.FormatAPIError("read "+object, err, httpResp))
		return nil
	}
	if !utils.ValidateStatusCode(diags, "read "+object, httpResp, http.StatusOK) {
		return nil
	}
	return result
}

// lookupID parses the ID of an object to look up.
func lookupID(attribute string, value types.String, diags *diag.Diagnostics) (int64, bool) {
	id, err := utils.ParseID(value.ValueString())
	if err != nil {
		diags.AddAttributeError(path.Root(attribute), "Invalid ID", err.Error())
		return 0, false
	}
	return id, true
}

// onlyMatch returns the only result of a search, or nil after an error.
func onlyMatch[T any](object, search string, results []T, diags *diag.Diagnostics) *T {
	result, _ := utils.ExpectSingleResult(results,
		"No "+object+" found", fmt.Sprintf("No %s found with %s.", object, search),
		"Multiple objects found", fmt.Sprintf("More than one %s found with %s. Narrow the search, or use the ID.", object, search),
		diags)
	return result
}

// tagSlugsAttribute is the list of tags of an object.
func tagSlugsAttribute(object string) schema.ListAttribute {
	return schema.ListAttribute{
		MarkdownDescription: "The slugs of the tags assigned to this " + object + ".",
		Computed:            true,
		ElementType:         types.StringType,
	}
}

// idString returns an ID as a string attribute.
func idString(id int64) types.String {
	return types.StringValue(fmt.Sprintf("%d", id))
}
