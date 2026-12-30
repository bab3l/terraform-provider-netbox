package compat_unit_tests

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Without its plugin, every object seems to be gone. The state must keep them.
func TestPluginRemoved(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ plugins, readError, planError string }{
		"missing": {`{}`, "NetBox plugin not installed", "NetBox plugin not installed"},
		"too old": {`{"netbox_custom_objects": "0.9.2"}`, "NetBox plugin too old", "NetBox plugin too old"},
		"current": {`{"netbox_custom_objects": "1.1.0b1"}`, "", ""},
		"unknown": {`null`, "", ""},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == statusPath {
				_, _ = io.WriteString(w, `{"netbox-version": "4.7.8", "plugins": `+tt.plugins+`}`)
				return
			}
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"detail": "Not found."}`)
		}))
		t.Cleanup(server.Close)

		for typeName, required := range map[string]attributes{
			"netbox_custom_object":                 {"id": "1", "type": "a"},
			"netbox_custom_object_type":            {"id": "1", "name": "a", "slug": "a"},
			"netbox_custom_object_type_field":      {"id": "1", "custom_object_type": "1", "name": "a", "type": "text"},
			"netbox_custom_object_type_constraint": {"id": "1", "custom_object_type": "1", "name": "a"},
		} {
			t.Run(name+"/"+typeName, func(t *testing.T) {
				t.Parallel()
				tf := newTerraform(t, typeName, server.URL)
				state := tf.encode(tf.schema, tf.value(tf.schema, required))
				ctx := context.Background()

				read, err := tf.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: state})
				if err != nil {
					t.Fatal(err)
				}
				expectError(t, "read", errorText(read.Diagnostics), tt.readError)

				null := tf.encode(tf.schema, nil)
				destroy, err := tf.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: typeName, PriorState: state, PlannedState: null, Config: null})
				if err != nil {
					t.Fatal(err)
				}
				expectError(t, "destroy", errorText(destroy.Diagnostics), tt.readError)

				delete(required, "id")
				config := tf.encode(tf.schema, tf.value(tf.schema, required))
				plan, err := tf.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{TypeName: typeName, PriorState: null, Config: config, ProposedNewState: config})
				if err != nil {
					t.Fatal(err)
				}
				expectError(t, "plan", errorText(plan.Diagnostics), tt.planError)
			})
		}
	}
}

// customObjectRequired has what an existing object of each type needs.
func customObjectRequired() map[string]attributes {
	return map[string]attributes{
		"netbox_custom_object":                 {"id": "1", "type": "a", "fields": map[string]any{"a": "b"}},
		"netbox_custom_object_type":            {"id": "1", "name": "a", "slug": "a"},
		"netbox_custom_object_type_field":      {"id": "1", "custom_object_type": "1", "name": "a", "type": "text"},
		"netbox_custom_object_type_constraint": {"id": "1", "custom_object_type": "1", "name": "a"},
	}
}

// An error of NetBox is reported, and never taken for a missing object.
func TestPluginErrors(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == statusPath {
			_, _ = io.WriteString(w, `{"netbox-version": "4.7.8", "plugins": {"netbox_custom_objects": "1.0.1"}}`)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"detail": "No permission."}`)
	}))
	t.Cleanup(server.Close)
	ctx := context.Background()

	for typeName, required := range customObjectRequired() {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			tf := newTerraform(t, typeName, server.URL)
			delete(required, "fields") // Reading doesn't get that far.
			state, null := tf.encode(tf.schema, tf.value(tf.schema, required)), tf.encode(tf.schema, nil)
			read, err := tf.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: state})
			if err != nil {
				t.Fatal(err)
			}
			expectError(t, "read", errorText(read.Diagnostics), "No permission")
			for action, change := range map[string][2]*tfprotov6.DynamicValue{"create": {null, state}, "update": {state, state}, "destroy": {state, null}} {
				apply, err := tf.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{TypeName: typeName, PriorState: change[0], PlannedState: change[1], Config: change[1]})
				if err != nil {
					t.Fatal(err)
				}
				expectError(t, action, errorText(apply.Diagnostics), "No permission")
			}
			for _, id := range []string{"x", "a/x", "/1", ""} {
				imported, err := tf.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: typeName, ID: id})
				if err != nil {
					t.Fatal(err)
				}
				expectError(t, "import "+id, errorText(imported.Diagnostics), "Invalid import ID")
			}
		})
	}

	schemas := providerSchemas(t).DataSourceSchemas
	for typeName, config := range map[string]attributes{
		"netbox_custom_object":                 {"id": "1", "type": "a"},
		"netbox_custom_objects":                {"type": "1"},
		"netbox_custom_object_links":           {"object_type": "dcim.site", "object_id": "1"},
		"netbox_custom_object_type":            {"slug": "a"},
		"netbox_custom_object_type_field":      {"id": "1"},
		"netbox_custom_object_type_constraint": {"custom_object_type": "a", "name": "a"},
	} {
		t.Run("data "+typeName, func(t *testing.T) {
			t.Parallel()
			tf := newTerraform(t, "netbox_custom_object_type", server.URL)
			values := tf.value(schemas[typeName], config)
			for _, block := range schemas[typeName].Block.BlockTypes {
				values[block.TypeName] = tftypes.NewValue(block.ValueType(), []tftypes.Value{})
			}
			read, err := tf.server.ReadDataSource(ctx, &tfprotov6.ReadDataSourceRequest{TypeName: typeName, Config: tf.encode(schemas[typeName], values)})
			if err != nil {
				t.Fatal(err)
			}
			expectError(t, "read", errorText(read.Diagnostics), "No permission")
		})
	}
}

func expectError(t *testing.T, action, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s: error %q, want %q", action, got, want)
	}
}
