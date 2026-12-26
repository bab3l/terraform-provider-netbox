package resources

import (
	"encoding/json"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// The PATCH sends exactly what the PUT would have: null for cleared fields,
// nothing for fields the resource doesn't manage, and numbers without rounding.
func TestPartialUpdate(t *testing.T) {
	t.Parallel()
	request := netbox.NewWritableJournalEntryRequest("dcim.site", 5, "text")
	request.CustomFields = map[string]interface{}{"big": int64(9007199254740993), "cleared": nil} // 2^53 + 1
	request.AdditionalProperties = map[string]interface{}{"kind": nil}

	var diags diag.Diagnostics
	patch := netbox.PatchedWritableJournalEntryRequest{AdditionalProperties: partialUpdate(request, &diags)}
	if diags.HasError() {
		t.Fatal(diags)
	}
	got, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"assigned_object_id":5,"assigned_object_type":"dcim.site","comments":"text","custom_fields":{"big":9007199254740993,"cleared":null},"kind":null}`
	if string(got) != want {
		t.Errorf("PATCH body = %s\nwant %s", got, want)
	}
}
