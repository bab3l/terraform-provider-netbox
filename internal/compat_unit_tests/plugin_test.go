package compat_unit_tests

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

// Without its plugin, every object seems to be gone. The state must keep them.
func TestPluginRemoved(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ plugins, readError, planError string }{
		"missing": {`{}`, "NetBox plugin not installed", "NetBox plugin not installed"},
		"too old": {`{"netbox_custom_objects": "0.9.2"}`, "NetBox plugin too old", "NetBox plugin too old"},
		"current": {`{"netbox_custom_objects": "1.1.0b1"}`, "", ""},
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

func expectError(t *testing.T, action, got, want string) {
	t.Helper()
	if want == "" && got != "" || !strings.Contains(got, want) {
		t.Errorf("%s: error %q, want %q", action, got, want)
	}
}
