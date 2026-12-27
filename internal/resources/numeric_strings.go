package resources

import (
	"math"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework-validators/helpers/validatordiag"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// These read quantities that are written as strings when a request is built.
// The validators of the attributes make the same checks, also during apply, for
// a value that is unknown until then. An invalid value that gets past them must
// not be left out of the request or be sent in part. The result is nil for an
// invalid value, which is reported, and for one that is null or unknown.

func wholeNumberAttribute(name string, value types.String, minimum, maximum int64, diags *diag.Diagnostics) *int64 {
	if !utils.IsSet(value) {
		return nil
	}
	n, err := utils.ParseWholeNumber(value.ValueString(), minimum, maximum)
	if err != nil {
		diags.Append(validatordiag.InvalidAttributeValueDiagnostic(path.Root(name), err.Error(), value.ValueString()))
		return nil
	}
	return &n
}

func int32Attribute(name string, value types.String, diags *diag.Diagnostics) *int32 {
	n := wholeNumberAttribute(name, value, 0, math.MaxInt32, diags)
	if n == nil {
		return nil
	}
	n32 := int32(*n) // #nosec G115 -- checked above
	return &n32
}

func decimalAttribute(name string, value types.String, diags *diag.Diagnostics) *float64 {
	if !utils.IsSet(value) {
		return nil
	}
	f, err := utils.ParseNonNegativeDecimal(value.ValueString())
	if err != nil {
		diags.Append(validatordiag.InvalidAttributeValueDiagnostic(path.Root(name), err.Error(), value.ValueString()))
		return nil
	}
	return &f
}
