package compat_unit_tests

import (
	"encoding/json"
	"maps"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// Administrators can add values to these choice fields with NetBox's
// FIELD_CHOICES setting. go-netbox knows none of them, so check that such a value
// passes validation, reaches NetBox, comes back unchanged and causes no diff.
func TestCustomChoiceValues(t *testing.T) {
	const custom = "custom"
	reference := func(name string) map[string]any {
		return map[string]any{"id": 1, "url": "http://netbox/1/", "display": name, "name": name, "slug": name, "model": name, "cid": name}
	}
	const (
		sites        = "/api/dcim/sites/"
		devices      = "/api/dcim/devices/"
		deviceTypes  = "/api/dcim/device-types/"
		circuits     = "/api/circuits/circuits/"
		circuitTypes = "/api/circuits/circuit-types/"
	)

	for _, tc := range []struct {
		typeName   string
		attribute  string
		resource   func() resource.Resource
		dataSource func() datasource.DataSource
		// path is the resource's list in the API.
		path string
		// config is the configuration without the choice attribute.
		config attributes
		// object is NetBox's response without the choice field.
		object map[string]any
		// references are the lists of the other objects the provider looks up.
		references []string
		// notImported marks attributes that an import doesn't read.
		notImported bool
	}{
		{
			typeName: "netbox_site", attribute: "status", path: sites,
			resource: resources.NewSiteResource, dataSource: datasources.NewSiteDataSource,
			config: attributes{"name": "a", "slug": "a"},
			object: map[string]any{"name": "a", "slug": "a"},
		},
		{
			typeName: "netbox_location", attribute: "status", path: "/api/dcim/locations/",
			resource: resources.NewLocationResource, dataSource: datasources.NewLocationDataSource,
			config:     attributes{"name": "a", "slug": "a", "site": "1"},
			object:     map[string]any{"name": "a", "slug": "a", "site": reference("s")},
			references: []string{sites},
		},
		{
			typeName: "netbox_rack", attribute: "status", path: "/api/dcim/racks/",
			resource: resources.NewRackResource, dataSource: datasources.NewRackDataSource,
			config:     attributes{"name": "a", "site": "1"},
			object:     map[string]any{"name": "a", "site": reference("s")},
			references: []string{sites},
		},
		{
			typeName: "netbox_rack", attribute: "airflow", path: "/api/dcim/racks/",
			resource: resources.NewRackResource, dataSource: datasources.NewRackDataSource,
			config:     attributes{"name": "a", "site": "1"},
			object:     map[string]any{"name": "a", "site": reference("s"), "status": map[string]any{"value": "active", "label": "Active"}},
			references: []string{sites},
		},
		{
			typeName: "netbox_device_type", attribute: "airflow", path: deviceTypes,
			resource: resources.NewDeviceTypeResource, dataSource: datasources.NewDeviceTypeDataSource,
			config:     attributes{"model": "a", "slug": "a", "manufacturer": "1"},
			object:     map[string]any{"model": "a", "slug": "a", "manufacturer": reference("m"), "u_height": 1},
			references: []string{"/api/dcim/manufacturers/"},
		},
		{
			typeName: "netbox_device", attribute: "status", path: devices,
			resource: resources.NewDeviceResource, dataSource: datasources.NewDeviceDataSource,
			config:     attributes{"name": "a", "site": "1", "device_type": "1", "role": "1"},
			object:     map[string]any{"name": "a", "site": reference("s"), "device_type": reference("t"), "role": reference("r")},
			references: []string{sites, deviceTypes, "/api/dcim/device-roles/"},
		},
		{
			typeName: "netbox_device", attribute: "airflow", path: devices,
			resource: resources.NewDeviceResource, dataSource: datasources.NewDeviceDataSource,
			config:      attributes{"name": "a", "site": "1", "device_type": "1", "role": "1"},
			object:      map[string]any{"name": "a", "site": reference("s"), "device_type": reference("t"), "role": reference("r")},
			references:  []string{sites, deviceTypes, "/api/dcim/device-roles/"},
			notImported: true,
		},
		{
			typeName: "netbox_virtual_device_context", attribute: "status", path: "/api/dcim/virtual-device-contexts/",
			resource: resources.NewVirtualDeviceContextResource, dataSource: datasources.NewVirtualDeviceContextDataSource,
			config:     attributes{"name": "a", "device": "1"},
			object:     map[string]any{"name": "a", "device": reference("d")},
			references: []string{devices},
		},
		{
			typeName: "netbox_circuit", attribute: "status", path: circuits,
			resource: resources.NewCircuitResource, dataSource: datasources.NewCircuitDataSource,
			config:     attributes{"cid": "a", "circuit_provider": "1", "type": "1"},
			object:     map[string]any{"cid": "a", "provider": reference("p"), "type": reference("t")},
			references: []string{"/api/circuits/providers/", circuitTypes},
		},
		{
			typeName: "netbox_circuit_group_assignment", attribute: "priority", path: "/api/circuits/circuit-group-assignments/",
			resource: resources.NewCircuitGroupAssignmentResource, dataSource: datasources.NewCircuitGroupAssignmentDataSource,
			config:     attributes{"group_id": "1", "member_type": "circuits.circuit", "member_id": 1},
			object:     map[string]any{"group": reference("g"), "member_type": "circuits.circuit", "member_id": 1, "member": reference("c")},
			references: []string{"/api/circuits/circuit-groups/", circuits},
		},
		{
			typeName: "netbox_tunnel", attribute: "status", path: "/api/vpn/tunnels/",
			resource: resources.NewTunnelResource, dataSource: datasources.NewTunnelDataSource,
			config: attributes{"name": "a", "encapsulation": "gre"},
			object: map[string]any{"name": "a", "encapsulation": map[string]any{"value": "gre", "label": "GRE"}},
		},
		{
			typeName: "netbox_journal_entry", attribute: "kind", path: "/api/extras/journal-entries/",
			resource: resources.NewJournalEntryResource, dataSource: datasources.NewJournalEntryDataSource,
			config: attributes{"assigned_object_type": "dcim.site", "assigned_object_id": 1, "comments": "a"},
			object: map[string]any{"assigned_object_type": "dcim.site", "assigned_object_id": 1, "comments": "a"},
		},
	} {
		t.Run(tc.typeName+"."+tc.attribute, func(t *testing.T) {
			object := maps.Clone(tc.object)
			object["id"], object["url"], object["display"] = 1, "http://netbox/1/", "a"
			object[tc.attribute] = map[string]any{"value": custom, "label": "Custom"}
			body, err := json.Marshal(object)
			if err != nil {
				t.Fatal(err)
			}
			objects := map[string]string{tc.path: string(body), tc.path + "1/": string(body)}
			for _, list := range tc.references {
				referenced, err := json.Marshal(reference("x"))
				if err != nil {
					t.Fatal(err)
				}
				objects[list+"1/"] = string(referenced)
			}
			fake := newFakeNetBox(t, "4.7.8", objects)
			tf := newTerraform(t, tc.typeName, fake)

			config := maps.Clone(tc.config)
			config[tc.attribute] = custom
			if text := tf.validate(config); text != "" {
				t.Fatalf("the configuration is invalid: %s", text)
			}
			state, text := tf.apply(config, nil, tf.plan(config, nil))
			if text != "" {
				t.Fatal(text)
			}
			if got := fake.written[tc.attribute]; got != custom {
				t.Errorf("sent %s = %v, want %s", tc.attribute, got, custom)
			}
			state = tf.refresh(state)
			tf.expect("refreshed state", state, attributes{tc.attribute: custom})
			tf.expectNoChanges(state, tf.plan(config, state))

			if !tc.notImported {
				if got := attribute(t, readResource(t, tc.resource(), object), tc.attribute); got.ValueString() != custom {
					t.Errorf("imported %s = %s, want %s", tc.attribute, got, custom)
				}
			}
			if got := attribute(t, readDataSource(t, tc.dataSource(), object), tc.attribute); got.ValueString() != custom {
				t.Errorf("data source %s = %s, want %s", tc.attribute, got, custom)
			}
		})
	}
}
