package resources

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// partialUpdate returns the fields that the request of a full update (PUT)
// sends, to be sent in a partial update (PATCH) instead, as the
// AdditionalProperties of its request.
//
// When a PUT leaves a field out, NetBox keeps its value, unless the API declares
// a default for it: then it resets the field to that default. A resource whose
// object has such a field without having an attribute for it must therefore
// update with PATCH, or every update discards what was set outside Terraform.
//
// The reverse holds for the fields the resource does manage: it has to send null
// for a removed attribute, because PATCH never resets anything. The generated
// types of PATCH requests can't hold null for every field, hence the map.
func partialUpdate(request any, diags *diag.Diagnostics) map[string]interface{} {
	var fields map[string]interface{}
	body, err := json.Marshal(request)
	if err == nil {
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.UseNumber() // float64 can't hold every ID
		err = decoder.Decode(&fields)
	}
	if err != nil {
		diags.AddError("Error preparing update", fmt.Sprintf("Could not read the fields of %T: %s. Please report this issue to the provider developers.", request, err))
	}
	return fields
}
