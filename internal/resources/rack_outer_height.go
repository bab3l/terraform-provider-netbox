package resources

import (
	"math"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	outerHeightManaged = newLaterAttribute("outer_height", netboxversion.RackOuterHeight)

	// NetBox copies it from the rack type whenever it saves a rack that has one.
	rackOuterHeightManaged = laterAttribute{managedAttribute{name: "outer_height", newlyRead: true, inheritedFrom: "rack_type"}, netboxversion.RackOuterHeight}
)

func outerHeightAttribute(a laterAttribute, description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: a.describe(description),
		Optional:            true,
		Computed:            true,
		Validators:          []validator.Int64{int64validator.Between(0, math.MaxInt16)},
		PlanModifiers:       []planmodifier.Int64{a.planModifier()},
	}
}

// writeOuterHeight writes the outer height to a request. The state is null for
// Create. The validator limits the value.
func writeOuterHeight(field *netbox.NullableInt32, plan, state types.Int64) {
	if !sendLater(plan, state) {
		return
	}
	if plan.IsNull() {
		field.Set(nil)
		return
	}
	height := int32(plan.ValueInt64()) //nolint:gosec // The validator limits it.
	field.Set(&height)
}

func outerHeightFromAPI(height netbox.NullableInt32) types.Int64 {
	if v := height.Get(); v != nil {
		return types.Int64Value(int64(*v))
	}
	return types.Int64Null()
}
