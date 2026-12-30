package compat_unit_tests

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

const siteASNAssignment = "netbox_site_asn_assignment"

// partOfAnother are resources that manage one relation of an object that
// another resource manages.
var partOfAnother = []string{
	"netbox_device_primary_ip", "netbox_interface_primary_mac_address", "netbox_vm_interface_primary_mac_address",
	siteASNAssignment, "netbox_virtual_machine_primary_ip",
}

// notSimulated reports whether these tests skip a resource: the simulated NetBox
// has no plugins. The packages of the plugins and the acceptance tests cover them.
func notSimulated(typeName string) bool {
	return strings.HasPrefix(typeName, "netbox_custom_object") || slices.Contains(partOfAnother, typeName)
}

func providerSchemas(t *testing.T) *tfprotov6.GetProviderSchemaResponse {
	t.Helper()
	schemas, err := providerserver.NewProtocol6(provider.New("test")())().GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	return schemas
}

func hasAttribute(schema *tfprotov6.Schema, name string) bool {
	return slices.ContainsFunc(schema.Block.Attributes, func(a *tfprotov6.SchemaAttribute) bool { return a.Name == name })
}

// hasOwner reports whether the object that was read last can have an owner.
func (f *sampleNetBox) hasOwner(t *testing.T) bool {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	typ := responseType(t, f.read)
	_, ok := fieldType(typ, "owner")
	return ok
}

// Every resource for an object that can have an owner has the attribute.
// TestOptionalAttributes tests that it works.
func TestOwner_resources(t *testing.T) {
	t.Parallel()
	schemas := providerSchemas(t).ResourceSchemas
	for _, typeName := range slices.Sorted(maps.Keys(schemas)) {
		if notSimulated(typeName) {
			continue
		}
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			fake := newSampleNetBox(t, optionalAttributes[typeName].object)
			tf := newTerraform(t, typeName, fake.server.URL)
			if _, text := tf.tryImport(); text != "" {
				t.Fatal(text)
			}
			if got, want := hasAttribute(tf.schema, "owner"), fake.hasOwner(t); got != want {
				t.Errorf("has owner = %v, want %v", got, want)
			}
		})
	}
}

// Every data source for one object that can have an owner shows it.
func TestOwner_dataSources(t *testing.T) {
	t.Parallel()
	schemas := providerSchemas(t).DataSourceSchemas
	for _, typeName := range slices.Sorted(maps.Keys(schemas)) {
		if !hasAttribute(schemas[typeName], "id") || notSimulated(typeName) {
			continue // It returns a list of IDs.
		}
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			object := optionalAttributes[typeName].object
			if typeName == "netbox_custom_field_choice_set" {
				object = map[string]any{"extra_choices": [][]string{{"a", "A"}}}
			}
			fake := newSampleNetBox(t, object)
			tf := newTerraform(t, typeName, fake.server.URL)
			tf.schema = schemas[typeName]
			config := tf.value(tf.schema, nil)
			for _, a := range tf.schema.Block.Attributes {
				if a.Name == "id" {
					config["id"] = tftypes.NewValue(tftypes.Number, 1)
					if a.Type.Is(tftypes.String) {
						config["id"] = tftypes.NewValue(tftypes.String, "1")
					}
				}
			}
			resp, err := tf.server.ReadDataSource(context.Background(), &tfprotov6.ReadDataSourceRequest{TypeName: typeName, Config: tf.encode(tf.schema, config)})
			tf.check(err, resp.Diagnostics)
			if !fake.hasOwner(t) {
				if hasAttribute(tf.schema, "owner") {
					t.Error("has owner, but NetBox has none")
				}
				return
			}
			state := tf.decode(resp.State)
			for name, want := range map[string]string{"owner": "name-a", "owner_id": "1"} {
				if !state[name].Equal(tftypes.NewValue(tftypes.String, want)) {
					t.Errorf("%s = %s, want %q", name, state[name], want)
				}
			}
		})
	}
}

// NetBox ignores fields it doesn't know, so the plan has to refuse an owner on an
// older release.
func TestOwner_olderRelease(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != statusPath {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"netbox-version": "4.4.10"}`)
	}))
	t.Cleanup(server.Close)

	schemas := providerSchemas(t).ResourceSchemas
	for _, typeName := range slices.Sorted(maps.Keys(schemas)) {
		if !hasAttribute(schemas[typeName], "owner") || notSimulated(typeName) {
			continue
		}
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			tf := newTerraform(t, typeName, server.URL)
			plan := func(owner any) string {
				values := attributes{"owner": owner}
				for _, a := range tf.schema.Block.Attributes {
					if a.Required {
						values[a.Name] = unknown
					}
				}
				config := tf.value(tf.schema, values)
				resp, err := tf.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
					TypeName: typeName, Config: tf.encode(tf.schema, config),
					PriorState: tf.encode(tf.schema, nil), ProposedNewState: tf.encode(tf.schema, config),
				})
				if err != nil {
					t.Fatal(err)
				}
				return errorText(resp.Diagnostics)
			}
			// NetBox 4.6 or 4.7 added some of the objects themselves.
			without := plan(nil)
			if with := plan("1"); !strings.Contains(with, "Requires NetBox 4.5 or later: owner needs") && without == "" {
				t.Errorf("planning an owner gives %q", with)
			}
			if strings.Contains(without, "owner") {
				t.Errorf("planning no owner gives %q", without)
			}
		})
	}
}
