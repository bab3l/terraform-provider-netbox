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

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestMissingObject reads every resource when NetBox doesn't have the object:
// after an import with a wrong ID, and with a state that has no identity. Read
// must remove the resource without an error, so that Terraform can say that the
// object doesn't exist, or plan to create it again.
func TestMissingObject(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == statusPath {
			_, _ = io.WriteString(w, `{"netbox-version": "4.7.8"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"detail": "Not found."}`)
	}))
	t.Cleanup(server.Close)

	for _, typeName := range slices.Sorted(maps.Keys(providerSchemas(t).ResourceSchemas)) {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			tf := newTerraform(t, typeName, server.URL)
			ctx := context.Background()

			read := func(what string, state *tfprotov6.DynamicValue, private []byte) {
				resp, err := tf.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: state, Private: private})
				if err != nil {
					t.Fatal(err)
				}
				if text := errorText(resp.Diagnostics); text != "" {
					t.Errorf("%s: %s", what, text)
					return
				}
				value, err := resp.NewState.Unmarshal(tf.schema.ValueType())
				if err != nil {
					t.Fatal(err)
				}
				if !value.IsNull() {
					t.Errorf("%s: the resource is still in the state", what)
				}
			}

			id := "1"
			if typeName == "netbox_site_asn_assignment" {
				id = "1:1"
			}
			state := tf.value(tf.schema, nil)
			state["id"] = tftypes.NewValue(tftypes.String, id)
			for _, a := range tf.schema.Block.Attributes {
				if a.Name == "id" && a.Type.Is(tftypes.Number) {
					state["id"] = tftypes.NewValue(tftypes.Number, 1)
				}
			}
			read("refresh", tf.encode(tf.schema, state), nil)
			if typeName == "netbox_site_asn_assignment" {
				return // Its import looks for the site, and reports a missing one.
			}

			imported, err := tf.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: typeName, ID: "1"})
			if err != nil {
				t.Fatal(err)
			}
			if text := errorText(imported.Diagnostics); text != "" {
				// Some look for the object themselves.
				if strings.Contains(text, "provider developer") {
					t.Error(text)
				}
				return
			}
			read("import", imported.ImportedResources[0].State, imported.ImportedResources[0].Private)
		})
	}
}
