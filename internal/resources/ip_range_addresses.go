package resources

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var _ resource.ResourceWithValidateConfig = &IPRangeResource{}

func hasPrefixLength(address types.String) bool {
	return strings.Contains(address.ValueString(), "/")
}

// ValidateConfig checks that both addresses have the same prefix length, which
// NetBox requires. An address without one has the longest.
func (r *IPRangeResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var start, end types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("start_address"), &start)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("end_address"), &end)...)
	if resp.Diagnostics.HasError() || !utils.IsSet(start) || !utils.IsSet(end) {
		return
	}
	startPrefix, startErr := addressPrefix(start.ValueString())
	endPrefix, endErr := addressPrefix(end.ValueString())
	if startErr != nil || endErr != nil || startPrefix.Addr().Is4() != endPrefix.Addr().Is4() {
		return // The validators report the first, NetBox the second.
	}
	if startPrefix.Bits() != endPrefix.Bits() {
		resp.Diagnostics.AddAttributeError(path.Root("end_address"), "Different prefix lengths",
			fmt.Sprintf("start_address %s and end_address %s must have the same prefix length. An address without one counts as /%d.",
				start.ValueString(), end.ValueString(), startPrefix.Addr().BitLen()))
	}
}

func addressPrefix(value string) (netip.Prefix, error) {
	if strings.Contains(value, "/") {
		return netip.ParsePrefix(value)
	}
	address, err := netip.ParseAddr(value)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(address, address.BitLen()), nil
}
