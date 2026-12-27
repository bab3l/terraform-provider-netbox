package resources_unit_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/validators"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// testMACAddressAttributesReadOnly checks the attributes of interfaces and VM
// interfaces that only show the primary MAC address.
func testMACAddressAttributesReadOnly(t *testing.T, attributes map[string]schema.Attribute) {
	t.Helper()
	for _, name := range []string{"mac_address", "primary_mac_address"} {
		attribute, ok := attributes[name]
		if !ok || !attribute.IsComputed() || attribute.IsOptional() || attribute.IsRequired() {
			t.Errorf("%s must be read-only", name)
		}
	}
}

func TestMACAddressResourceSchema(t *testing.T) {
	t.Parallel()

	r := resources.NewMACAddressResource()
	resp := &fwresource.SchemaResponse{}
	r.Schema(context.Background(), fwresource.SchemaRequest{}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema returned errors: %v", resp.Diagnostics)
	}
	testutil.ValidateResourceSchema(t, resp.Schema.Attributes, testutil.SchemaValidation{
		Required: []string{"mac_address"},
		Optional: []string{"assigned_object_type", "assigned_object_id", "description", "comments", "tags", "custom_fields"},
		Computed: []string{"id"},
	})
	testutil.ValidateStringAttributeHasValidatorType(t, resp.Schema.Attributes["mac_address"], "mac_address",
		reflect.TypeOf(validators.MACAddressValidator{}))
}

func TestMACAddressResourceMetadata(t *testing.T) {
	t.Parallel()
	testutil.ValidateResourceMetadata(t, resources.NewMACAddressResource(), "netbox", "netbox_mac_address")
}

func TestMACAddressResourceConfigure(t *testing.T) {
	t.Parallel()
	testutil.ValidateResourceConfigure(t, resources.NewMACAddressResource())
}

func TestPrimaryMACAddressResources(t *testing.T) {
	t.Parallel()
	for typeName, newResource := range map[string]func() fwresource.Resource{
		"netbox_interface_primary_mac_address":    resources.NewInterfacePrimaryMACAddressResource,
		"netbox_vm_interface_primary_mac_address": resources.NewVMInterfacePrimaryMACAddressResource,
	} {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			resp := &fwresource.SchemaResponse{}
			newResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)
			testutil.ValidateResourceSchema(t, resp.Schema.Attributes, testutil.SchemaValidation{
				Required: []string{"interface", "primary_mac_address"},
				Computed: []string{"id"},
			})
			testutil.ValidateResourceMetadata(t, newResource(), "netbox", typeName)
			testutil.ValidateResourceConfigure(t, newResource())
		})
	}
}

// Before NetBox 4.2 there are no MAC address objects: both resources say so
// without sending a request.
func TestMACAddressResourcesRequireNetBox42(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		resource fwresource.Resource
		plan     map[string]tftypes.Value
	}{
		"mac_address": {resources.NewMACAddressResource(), map[string]tftypes.Value{
			"mac_address": tftypes.NewValue(tftypes.String, "00:11:22:33:44:55"),
		}},
		"interface": {resources.NewInterfacePrimaryMACAddressResource(), map[string]tftypes.Value{
			"interface":           tftypes.NewValue(tftypes.String, "1"),
			"primary_mac_address": tftypes.NewValue(tftypes.String, "2"),
		}},
		"vm_interface": {resources.NewVMInterfacePrimaryMACAddressResource(), map[string]tftypes.Value{
			"interface":           tftypes.NewValue(tftypes.String, "1"),
			"primary_mac_address": tftypes.NewValue(tftypes.String, "2"),
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := tc.resource.(fwresource.ResourceWithConfigure)
			client := netboxversiontest.NewClient(t, "4.1.11", nil)
			r.Configure(ctx, fwresource.ConfigureRequest{ProviderData: client}, &fwresource.ConfigureResponse{})
			sch := &fwresource.SchemaResponse{}
			r.Schema(ctx, fwresource.SchemaRequest{}, sch)

			objectType := sch.Schema.Type().TerraformType(ctx).(tftypes.Object)
			resp := &fwresource.CreateResponse{State: tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(objectType, nil)}}
			testutil.InitPrivate(&resp.Private)
			plan := tfsdk.Plan{Schema: sch.Schema, Raw: objectWith(objectType, tc.plan)}
			r.Create(ctx, fwresource.CreateRequest{Config: tfsdk.Config(plan), Plan: plan}, resp)

			if resp.Diagnostics.ErrorsCount() != 1 || resp.Diagnostics.Errors()[0].Summary() != "Requires NetBox 4.2 or later" {
				t.Errorf("diagnostics = %v, want only \"Requires NetBox 4.2 or later\"", resp.Diagnostics)
			}
		})
	}
}

// objectWith returns an object with the given attributes; the others are null.
func objectWith(objectType tftypes.Object, values map[string]tftypes.Value) tftypes.Value {
	all := make(map[string]tftypes.Value, len(objectType.AttributeTypes))
	for name, attributeType := range objectType.AttributeTypes {
		if v, ok := values[name]; ok {
			all[name] = v
		} else {
			all[name] = tftypes.NewValue(attributeType, nil)
		}
	}
	return tftypes.NewValue(objectType, all)
}

// interfaceMigration describes an interface resource in a 0.1 state, and the
// NetBox response to reading it after the upgrade to 4.2.
type interfaceMigration struct {
	objectType, path string
	state, config    map[string]any
	response         map[string]any
}

const migratedMAC = "00:11:22:33:44:55"

func interfaceMigrations() map[string]interfaceMigration {
	primary := map[string]any{"id": 77, "url": "http://nb/api/dcim/mac-addresses/77/", "display": migratedMAC, "mac_address": migratedMAC}
	return map[string]interfaceMigration{
		"netbox_interface": {
			objectType: "dcim.interface",
			path:       "/api/dcim/interfaces/5/",
			state: map[string]any{"id": "5", "device": "3", "name": "eth0", "type": "1000base-t", "enabled": true,
				"mgmt_only": false, "mark_connected": false, "mac_address": migratedMAC},
			config: map[string]any{"device": "3", "name": "eth0", "type": "1000base-t"},
			response: map[string]any{"id": 5, "url": "http://nb/api/dcim/interfaces/5/", "display": "eth0", "name": "eth0",
				"device":  map[string]any{"id": 3, "url": "http://nb/api/dcim/devices/3/", "display": "d", "name": "d"},
				"type":    map[string]any{"value": "1000base-t", "label": "1000BASE-T (1GE)"},
				"enabled": true, "mac_address": migratedMAC, "primary_mac_address": primary, "mac_addresses": []any{primary}},
		},
		"netbox_vm_interface": {
			objectType: "virtualization.vminterface",
			path:       "/api/virtualization/interfaces/5/",
			state: map[string]any{"id": "5", "virtual_machine": "3", "name": "eth0", "enabled": true,
				"mac_address": migratedMAC},
			config: map[string]any{"virtual_machine": "3", "name": "eth0"},
			response: map[string]any{"id": 5, "url": "http://nb/api/virtualization/interfaces/5/", "display": "eth0", "name": "eth0",
				"virtual_machine": map[string]any{"id": 3, "url": "http://nb/api/virtualization/virtual-machines/3/", "display": "v", "name": "v"},
				"enabled":         true, "mac_address": migratedMAC, "primary_mac_address": primary, "mac_addresses": []any{primary}},
		},
	}
}

// newProviderServer returns the provider as Terraform talks to it, configured
// for a NetBox that answers with handler, and the types of its resources.
func newProviderServer(t *testing.T, version string, handler http.Handler) (tfprotov6.ProviderServer, map[string]*tfprotov6.Schema) {
	t.Helper()
	ctx := context.Background()
	netBox := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/status/" {
			_, _ = fmt.Fprintf(w, `{"netbox-version": %q}`, version)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(netBox.Close)

	server := providerserver.NewProtocol6(provider.New("test")())()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	config := protoValue(t, schemas.Provider, map[string]any{"server_url": netBox.URL, "api_token": "test"})
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: config})
	if err != nil {
		t.Fatal(err)
	}
	failOnErrors(t, configured.Diagnostics)
	return server, schemas.ResourceSchemas
}

func protoValue(t *testing.T, s *tfprotov6.Schema, values map[string]any) *tfprotov6.DynamicValue {
	t.Helper()
	objectType := s.ValueType().(tftypes.Object)
	set := map[string]tftypes.Value{}
	for name, v := range values {
		set[name] = tftypes.NewValue(objectType.AttributeTypes[name], v)
	}
	value, err := tfprotov6.NewDynamicValue(objectType, objectWith(objectType, set))
	if err != nil {
		t.Fatal(err)
	}
	return &value
}

func failOnErrors(t *testing.T, diagnostics []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s", d.Summary, d.Detail)
		}
	}
}

func protoAttribute(t *testing.T, s *tfprotov6.Schema, value *tfprotov6.DynamicValue, name string) string {
	t.Helper()
	v, err := value.Unmarshal(s.ValueType())
	if err != nil {
		t.Fatal(err)
	}
	attributes := map[string]tftypes.Value{}
	if err := v.As(&attributes); err != nil {
		t.Fatal(err)
	}
	if !attributes[name].IsKnown() {
		return "(unknown)"
	}
	var text *string
	if err := attributes[name].As(&text); err != nil {
		t.Fatal(err)
	}
	if text == nil {
		return "(null)"
	}
	return *text
}

// State written by provider 0.1 has mac_address and no primary_mac_address. It
// refreshes, and a configuration without mac_address then plans no change.
func TestInterfaceStateFrom01(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for typeName, tc := range interfaceMigrations() {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			server, schemas := newProviderServer(t, "4.2.9", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != tc.path {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				_ = json.NewEncoder(w).Encode(tc.response)
			}))
			rawState, err := json.Marshal(tc.state)
			if err != nil {
				t.Fatal(err)
			}
			upgraded, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
				TypeName: typeName, RawState: &tfprotov6.RawState{JSON: rawState}})
			if err != nil {
				t.Fatal(err)
			}
			failOnErrors(t, upgraded.Diagnostics)

			read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: upgraded.UpgradedState})
			if err != nil {
				t.Fatal(err)
			}
			failOnErrors(t, read.Diagnostics)
			sch := schemas[typeName]
			if got := protoAttribute(t, sch, read.NewState, "mac_address"); got != migratedMAC {
				t.Errorf("mac_address = %s, want %s", got, migratedMAC)
			}
			if got := protoAttribute(t, sch, read.NewState, "primary_mac_address"); got != "77" {
				t.Errorf("primary_mac_address = %s, want 77", got)
			}

			// Terraform proposes the state's values for the read-only attributes.
			planned, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
				TypeName: typeName, PriorState: read.NewState, ProposedNewState: read.NewState, Config: protoValue(t, sch, tc.config)})
			if err != nil {
				t.Fatal(err)
			}
			failOnErrors(t, planned.Diagnostics)
			before, err := read.NewState.Unmarshal(sch.ValueType())
			if err != nil {
				t.Fatal(err)
			}
			after, err := planned.PlannedState.Unmarshal(sch.ValueType())
			if err != nil {
				t.Fatal(err)
			}
			if !before.Equal(after) {
				t.Errorf("planned a change:\nbefore: %s\nafter:  %s", before, after)
			}
		})
	}
}

// A 0.1 configuration gets an error with the configuration to write instead.
func TestInterfaceMACAddressConfigError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	server, schemas := newProviderServer(t, "4.2.9", http.NotFoundHandler())
	for typeName, tc := range interfaceMigrations() {
		for name, mac := range map[string]any{"known": migratedMAC, "unknown": tftypes.UnknownValue, "null": nil} {
			t.Run(typeName+"/"+name, func(t *testing.T) {
				t.Parallel()
				config := map[string]any{"mac_address": mac}
				for k, v := range tc.config {
					config[k] = v
				}
				resp, err := server.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
					TypeName: typeName, Config: protoValue(t, schemas[typeName], config)})
				if err != nil {
					t.Fatal(err)
				}
				var detail string
				for _, d := range resp.Diagnostics {
					if strings.HasPrefix(d.Summary, "mac_address can no longer be set on "+typeName) {
						detail = d.Detail
					}
				}
				if mac == nil {
					if len(resp.Diagnostics) != 0 {
						t.Errorf("mac_address = null is an error: %v", resp.Diagnostics)
					}
					return
				}
				want := []string{
					`resource "netbox_mac_address" "example"`,
					fmt.Sprintf("assigned_object_type = %q", tc.objectType),
					"assigned_object_id   = " + typeName + ".example.id",
					fmt.Sprintf(`resource "%s_primary_mac_address" "example"`, typeName),
				}
				if name == "known" {
					want = append(want, fmt.Sprintf("mac_address          = %q", migratedMAC))
				}
				for _, w := range want {
					if !strings.Contains(detail, w) {
						t.Errorf("the error doesn't contain %q:\n%s", w, detail)
					}
				}
			})
		}
	}
}

// NetBox 4.7 clears the primary MAC address if an interface request contains
// "mac_address": null, so requests must leave out both MAC address fields.
func TestInterfaceRequestsOmitMACAddress(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for typeName, tc := range interfaceMigrations() {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var body map[string]any
			server, schemas := newProviderServer(t, "4.7.8", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPut {
					data, _ := io.ReadAll(r.Body)
					mu.Lock()
					defer mu.Unlock()
					if err := json.Unmarshal(data, &body); err != nil {
						t.Error(err)
					}
				}
				_ = json.NewEncoder(w).Encode(tc.response)
			}))
			sch := schemas[typeName]
			prior := map[string]any{"primary_mac_address": "77"}
			for k, v := range tc.state {
				prior[k] = v
			}
			// An update plans the read-only attributes as unknown.
			planned := map[string]any{"primary_mac_address": tftypes.UnknownValue}
			for k, v := range tc.state {
				planned[k] = v
			}
			planned["mac_address"] = tftypes.UnknownValue
			resp, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
				TypeName: typeName, PriorState: protoValue(t, sch, prior), PlannedState: protoValue(t, sch, planned), Config: protoValue(t, sch, tc.config)})
			if err != nil {
				t.Fatal(err)
			}
			failOnErrors(t, resp.Diagnostics)
			mu.Lock()
			defer mu.Unlock()
			if body == nil {
				t.Fatal("no update was sent")
			}
			for _, field := range []string{"mac_address", "primary_mac_address"} {
				if value, sent := body[field]; sent {
					t.Errorf("the update sends %s = %v", field, value)
				}
			}
		})
	}
}

// Deleting the assignment clears the primary MAC address, unless another one
// has replaced it in the meantime or the interface is gone.
func TestPrimaryMACAddressDelete(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		managed   string
		missing   bool
		wantPatch bool
	}{
		"still primary":     {managed: "77", wantPatch: true},
		"another primary":   {managed: "78"},
		"interface deleted": {managed: "77", missing: true},
	} {
		for typeName, iface := range interfaceMigrations() {
			t.Run(typeName+"/"+name, func(t *testing.T) {
				t.Parallel()
				var patches atomic.Int32
				server, schemas := newProviderServer(t, "4.2.9", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if tc.missing {
						http.NotFound(w, r)
						return
					}
					if r.Method == http.MethodPatch {
						patches.Add(1)
						if body, _ := io.ReadAll(r.Body); strings.TrimSpace(string(body)) != `{"primary_mac_address":null}` {
							t.Errorf("sent %s", body)
						}
					}
					_ = json.NewEncoder(w).Encode(iface.response)
				}))
				primaryType := typeName + "_primary_mac_address"
				sch := schemas[primaryType]
				gone, err := tfprotov6.NewDynamicValue(sch.ValueType(), tftypes.NewValue(sch.ValueType(), nil))
				if err != nil {
					t.Fatal(err)
				}
				resp, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
					TypeName:     primaryType,
					PriorState:   protoValue(t, sch, map[string]any{"id": "5", "interface": "5", "primary_mac_address": tc.managed}),
					PlannedState: &gone, Config: &gone,
				})
				if err != nil {
					t.Fatal(err)
				}
				failOnErrors(t, resp.Diagnostics)
				if got := patches.Load() == 1; got != tc.wantPatch {
					t.Errorf("sent %d updates, want an update: %t", patches.Load(), tc.wantPatch)
				}
			})
		}
	}
}
