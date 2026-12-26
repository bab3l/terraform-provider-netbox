package planmodifiers

import (
	"context"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// IgnoreJSONFormatting plans no change when the configuration and the state hold
// the same JSON with another key order, whitespace or escaping.
func IgnoreJSONFormatting() planmodifier.String {
	return ignoreJSONFormatting{}
}

type ignoreJSONFormatting struct{}

func (ignoreJSONFormatting) Description(context.Context) string {
	return "Ignores differences in JSON formatting."
}

func (m ignoreJSONFormatting) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (ignoreJSONFormatting) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if utils.IsSet(req.ConfigValue) && utils.IsSet(req.StateValue) && utils.JSONEqual(req.ConfigValue.ValueString(), req.StateValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
