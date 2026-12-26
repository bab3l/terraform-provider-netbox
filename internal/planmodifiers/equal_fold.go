package planmodifiers

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

type ignoreCaseModifier struct{}

// IgnoreCase returns a plan modifier for values NetBox compares without regard
// to case and stores in its own (such as MAC addresses). It keeps the state's
// value when the configured one differs only in case.
func IgnoreCase() planmodifier.String { return ignoreCaseModifier{} }

func (ignoreCaseModifier) Description(context.Context) string {
	return "Changes that only affect upper and lower case are ignored."
}

func (m ignoreCaseModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (ignoreCaseModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() || req.PlanValue.IsNull() || req.PlanValue.IsUnknown() {
		return
	}
	if strings.EqualFold(req.StateValue.ValueString(), req.PlanValue.ValueString()) {
		resp.PlanValue = req.StateValue
	}
}
