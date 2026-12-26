package netboxlookup

import (
	"context"
	"fmt"
	"net/http"

	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// ResolveID returns the ID of the object a reference (ID, slug or name) names,
// for comparing references at plan time. Unlike GenericLookupID it reports an
// object that doesn't exist, such as one the same apply will create, as
// found == false rather than as an error. Other failures are errors.
func ResolveID[TFull interface{ GetId() int32 }, TBrief any](
	ctx context.Context,
	value string,
	config LookupConfig[TFull, TBrief],
) (id int32, found bool, diags diag.Diagnostics) {
	fail := func(err error) (int32, bool, diag.Diagnostics) {
		diags.AddError(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("Error looking up %s %q: %s", config.ResourceName, value, err),
		)
		return 0, false, diags
	}

	// Parsed the way GenericLookup does, so plan and apply agree.
	if _, err := fmt.Sscanf(value, "%d", &id); err == nil {
		object, resp, err := config.RetrieveByID(ctx, id)
		defer utils.CloseResponseBody(resp)
		if resp != nil && resp.StatusCode == http.StatusNotFound {
			return 0, false, diags
		}
		if err != nil {
			return fail(err)
		}
		return object.GetId(), true, diags
	}

	objects, resp, err := config.ListBySlug(ctx, value)
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return fail(err)
	}
	switch len(objects) {
	case 0:
		return 0, false, diags
	case 1:
		return objects[0].GetId(), true, diags
	default:
		diags.Append(ambiguousLookup(config.ResourceName, value, len(objects))...)
		return 0, false, diags
	}
}

// NamesID reports whether a reference (ID, slug or name) names the object with
// the given ID. A name that several objects share names each of them.
func NamesID[TFull interface{ GetId() int32 }, TBrief any](
	ctx context.Context,
	value string,
	id int32,
	config LookupConfig[TFull, TBrief],
) (bool, diag.Diagnostics) {
	var valueID int32
	if _, err := fmt.Sscanf(value, "%d", &valueID); err == nil {
		return valueID == id, nil
	}

	objects, resp, err := config.ListBySlug(ctx, value)
	defer utils.CloseResponseBody(resp)
	if err != nil {
		return false, diag.Diagnostics{diag.NewErrorDiagnostic(
			config.ResourceName+" lookup failed",
			fmt.Sprintf("Error looking up %s %q: %s", config.ResourceName, value, err),
		)}
	}
	for _, object := range objects {
		if object.GetId() == id {
			return true, nil
		}
	}
	return false, nil
}
