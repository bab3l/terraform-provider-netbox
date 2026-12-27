package resources

import (
	"context"
	"net/http"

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

// NewAvailableIPAddressResource returns the resource that allocates the next
// free IP address of a prefix or an IP range.
func NewAvailableIPAddressResource() resource.Resource {
	base := &IPAddressResource{}
	return &allocatedResource{
		base:     base,
		typeName: "available_ip_address",
		description: "Allocates the next free IP address of a prefix or an IP range, and manages it like `netbox_ip_address`. " +
			"NetBox picks the address once, when the resource is created. It stays the same until the resource is replaced or destroyed, even if a lower address becomes free. " +
			"Changing `prefix_id` or `ip_range_id` replaces the resource and allocates another address.",
		allocated: map[string]schema.Attribute{
			"address": allocatedString("The allocated IP address with the prefix length of the prefix or the IP range (e.g., 192.168.1.1/24)."),
			"vrf":     allocatedString("ID of the VRF the IP address is in. NetBox takes it from the prefix or the IP range."),
		},
		allocation: map[string]schema.Attribute{
			"prefix_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the prefix to allocate from. Exactly one of `prefix_id` and `ip_range_id` is required. Changing it allocates a new address.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.ExactlyOneOf(path.MatchRoot("ip_range_id"))},
				PlanModifiers:       []planmodifier.Int64{replaceIfReallocated()},
			},
			"ip_range_id": schema.Int64Attribute{
				MarkdownDescription: "ID of the IP range to allocate from. NetBox gives the address the prefix length of the start address of the range, which is /32 or /128 for a `netbox_ip_range` whose addresses have none. Exactly one of `prefix_id` and `ip_range_id` is required. Changing it allocates a new address.",
				Optional:            true,
				PlanModifiers:       []planmodifier.Int64{replaceIfReallocated()},
			},
		},
		parents: []string{"prefix_id", "ip_range_id"},
		prepareCreate: func(ctx context.Context, plan tfsdk.Plan, result *allocationResult) diag.Diagnostics {
			var prefixID, rangeID types.Int64
			diags := plan.GetAttribute(ctx, path.Root("prefix_id"), &prefixID)
			diags.Append(plan.GetAttribute(ctx, path.Root("ip_range_id"), &rangeID)...)
			// The validator skips the check while one of them is unknown.
			if !diags.HasError() && prefixID.IsNull() == rangeID.IsNull() {
				diags.AddError("Invalid Attribute Combination", "Exactly one of prefix_id and ip_range_id must have a value.")
			}
			if diags.HasError() {
				return diags
			}
			result.full = "IP address"
			result.parent = describeParent("Prefix", prefixID.ValueInt64())
			if prefixID.IsNull() {
				result.parent = describeParent("IP range", rangeID.ValueInt64())
			}

			base.create = func(ctx context.Context, request netbox.WritableIPAddressRequest) (*netbox.IPAddress, *http.Response, error) {
				// NetBox accepts every field of an IP address here, although its API
				// schema, and so go-netbox, declares only prefix_length.
				var conversion diag.Diagnostics
				fields := partialUpdate(&request, &conversion)
				if conversion.HasError() {
					return nil, nil, diagnosticsError(conversion)
				}
				delete(fields, "address")
				delete(fields, "vrf")
				requests := []netbox.AvailableIPRequestRequest{{AdditionalProperties: fields}}
				return allocate(result, func() ([]netbox.IPAddress, *http.Response, error) {
					if prefixID.IsNull() {
						return base.client.IpamAPI.IpamIpRangesAvailableIpsCreate(ctx, rangeID.ValueInt64()).AvailableIPRequestRequest(requests).Execute()
					}
					return base.client.IpamAPI.IpamPrefixesAvailableIpsCreate(ctx, prefixID.ValueInt64()).AvailableIPRequestRequest(requests).Execute()
				})
			}
			return diags
		},
	}
}
