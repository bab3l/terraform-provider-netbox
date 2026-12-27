package resources

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// NewAvailablePrefixResource returns the resource that allocates the next free
// child prefix of a prefix.
func NewAvailablePrefixResource() resource.Resource {
	base := &PrefixResource{}
	return &allocatedResource{
		base:     base,
		typeName: "available_prefix",
		description: "Allocates the next free child prefix of a given length in a prefix, and manages it like `netbox_prefix`. " +
			"NetBox picks the prefix once, when the resource is created. It stays the same until the resource is replaced or destroyed, even if a lower prefix becomes free. " +
			"Changing `parent_prefix_id` or `prefix_length` replaces the resource and allocates another prefix.",
		allocated: map[string]schema.Attribute{
			"prefix": allocatedString("The allocated prefix in CIDR notation (e.g., 192.168.1.0/24)."),
			"vrf":    allocatedString("ID of the VRF the prefix is in. NetBox takes it from the parent prefix."),
		},
		allocation: map[string]schema.Attribute{
			"parent_prefix_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the prefix to allocate from. Changing it allocates a new prefix.",
				Required:            true,
				PlanModifiers:       []planmodifier.Int64{replaceIfReallocated()},
			},
			"prefix_length": schema.Int64Attribute{
				MarkdownDescription: "Length of the prefix to allocate, for example 28 for a /28. Changing it allocates a new prefix.",
				Required:            true,
				Validators:          []validator.Int64{int64validator.Between(1, 128)},
				PlanModifiers:       []planmodifier.Int64{replaceIfReallocated()},
			},
		},
		parents: []string{"parent_prefix_id"},
		prepareCreate: func(ctx context.Context, plan tfsdk.Plan, result *allocationResult) diag.Diagnostics {
			var parentID types.Int64
			var length int32
			diags := plan.GetAttribute(ctx, path.Root("parent_prefix_id"), &parentID)
			diags.Append(plan.GetAttribute(ctx, path.Root("prefix_length"), &length)...)
			if diags.HasError() {
				return diags
			}
			result.full = fmt.Sprintf("/%d prefix", length)
			result.parent = describeParent("Prefix", parentID.ValueInt64())

			base.create = func(ctx context.Context, request netbox.WritablePrefixRequest) (*netbox.Prefix, *http.Response, error) {
				var conversion diag.Diagnostics
				fields := partialUpdate(&request, &conversion)
				if conversion.HasError() {
					return nil, nil, diagnosticsError(conversion)
				}
				delete(fields, "prefix")
				delete(fields, "vrf")
				requests := []netbox.CreateAvailablePrefixRequest{{PrefixLength: length, AdditionalProperties: fields}}
				return allocate(result, func() ([]netbox.Prefix, *http.Response, error) {
					return base.client.IpamAPI.IpamPrefixesAvailablePrefixesCreate(ctx, parentID.ValueInt64()).CreateAvailablePrefixRequest(requests).Execute()
				})
			}
			return diags
		},
		// The length to allocate is not refreshed: if the prefix is resized outside
		// Terraform, that must not make a plan allocate another one. Only an import
		// takes it from the prefix.
		afterRead: func(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
			var length types.Int64
			var prefix types.String
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("prefix_length"), &length)...)
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("prefix"), &prefix)...)
			if resp.Diagnostics.HasError() || !length.IsNull() {
				return
			}
			_, text, _ := strings.Cut(prefix.ValueString(), "/")
			if bits, err := strconv.ParseInt(text, 10, 64); err == nil {
				resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("prefix_length"), bits)...)
			}
		},
	}
}
