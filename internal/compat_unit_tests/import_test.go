package compat_unit_tests

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const (
	customFields = "custom_fields"

	secretValue = "a secret, which Read doesn't take from NetBox"
	replaced    = "another attribute replaces it, which is imported"
	allocation  = "NetBox doesn't store what the object was allocated from"
)

// importGaps are the attributes that are null after an import although the
// object has a value for them.
var importGaps = map[string]map[string]string{
	"netbox_available_ip_address":     {"prefix_id": allocation, "ip_range_id": allocation},
	"netbox_available_prefix":         {"parent_prefix_id": allocation, "prefix_length": allocation, "site": replaced},
	"netbox_circuit_group_assignment": {"circuit_id": replaced},
	"netbox_circuit_termination":      {"site": replaced, "provider_network": replaced},
	"netbox_cluster":                  {"site": replaced},
	"netbox_fhrp_group":               {"auth_key": secretValue},
	"netbox_ike_policy":               {"preshared_key": secretValue},
	"netbox_prefix":                   {"site": replaced},
	"netbox_service":                  {"protocol": replaced, "ports": replaced, "device": replaced, "virtual_machine": replaced},
	"netbox_service_template":         {"protocol": replaced, "ports": replaced},
	"netbox_webhook":                  {"secret": secretValue},
	"netbox_wireless_lan":             {"auth_psk": secretValue},
}

// TestImport imports an object with a value in every field, by ID and by
// identity. Every attribute must then have a value.
//
// Custom fields are an exception: the identity says which ones to import.
func TestImport(t *testing.T) {
	t.Parallel()
	schemas := providerSchemas(t).ResourceSchemas
	identities, err := newTerraform(t, "netbox_site", "http://localhost").server.GetResourceIdentitySchemas(context.Background(), &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, typeName := range slices.Sorted(maps.Keys(schemas)) {
		if slices.Contains(partOfAnother, typeName) {
			continue
		}
		t.Run(typeName+" by ID", func(t *testing.T) {
			t.Parallel()
			testImport(t, typeName, schemas[typeName], &tfprotov6.ImportResourceStateRequest{TypeName: typeName, ID: "1"})
		})
		identity := identities.IdentitySchemas[typeName]
		if identity == nil {
			continue
		}
		t.Run(typeName+" by identity", func(t *testing.T) {
			t.Parallel()
			typ := identity.ValueType()
			value, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, map[string]tftypes.Value{
				"id":         tftypes.NewValue(tftypes.String, "1"),
				customFields: tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, nil),
			}))
			if err != nil {
				t.Fatal(err)
			}
			testImport(t, typeName, schemas[typeName], &tfprotov6.ImportResourceStateRequest{TypeName: typeName, Identity: &tfprotov6.ResourceIdentityData{IdentityData: &value}})
		})
	}
}

func testImport(t *testing.T, typeName string, schema *tfprotov6.Schema, req *tfprotov6.ImportResourceStateRequest) {
	t.Helper()
	ctx := context.Background()
	object := map[string]any{}
	maps.Copy(object, optionalAttributes[typeName].object)
	if hasAttribute(schema, "tags") {
		object["tags"] = []map[string]any{{"id": 1, "url": "http://localhost/", "display": "A", "name": "A", "slug": "tag-a"}}
		if typeName == "netbox_config_context" {
			object["tags"] = []string{"tag-a"}
		}
	}
	tf := newTerraform(t, typeName, newSampleNetBox(t, object).server.URL)

	imported, err := tf.server.ImportResourceState(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if text := errorText(imported.Diagnostics); text != "" {
		t.Fatal(text)
	}
	resource := imported.ImportedResources[0]
	read, err := tf.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: resource.State, Private: resource.Private, CurrentIdentity: resource.Identity})
	if err != nil {
		t.Fatal(err)
	}
	if text := errorText(read.Diagnostics); text != "" {
		t.Fatal(text)
	}
	for name, value := range tf.decode(read.NewState) {
		reason := importGaps[typeName][name]
		switch {
		case name == customFields:
		case value.IsNull() && reason == "":
			t.Errorf("%s isn't imported", name)
		case !value.IsNull() && reason != "":
			t.Errorf("%s is imported now, so remove its exception (%s)", name, reason)
		}
	}
	if typeName == "netbox_tunnel_termination" {
		if got := tf.decode(read.NewState)["outside_ip"]; !got.Equal(tftypes.NewValue(tftypes.String, "1")) {
			t.Errorf("outside_ip = %s, want the ID, which is all that a configuration can have", got)
		}
	}
}
