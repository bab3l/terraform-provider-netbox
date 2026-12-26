package resources

import (
	"encoding/json"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// The PATCH sends exactly what the PUT would have: null for cleared fields,
// nothing for fields the resource doesn't manage, and IDs without rounding.
func TestPartialUpdate(t *testing.T) {
	t.Parallel()
	request := netbox.NewWritableWirelessLANRequest("ssid")
	request.SetTenantNil()
	request.SetVlan(9007199254740993) // 2^53 + 1
	request.SetDescription("")
	request.AdditionalProperties = map[string]interface{}{"auth_type": nil}

	var diags diag.Diagnostics
	patch := netbox.PatchedWritableWirelessLANRequest{AdditionalProperties: partialUpdate(request, &diags)}
	if diags.HasError() {
		t.Fatal(diags)
	}
	got, err := json.Marshal(patch)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"auth_type":null,"description":"","ssid":"ssid","tenant":null,"vlan":9007199254740993}`
	if string(got) != want {
		t.Errorf("PATCH body = %s\nwant %s", got, want)
	}
}
