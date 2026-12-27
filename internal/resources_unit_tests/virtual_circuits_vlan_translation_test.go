package resources_unit_tests

import (
	"context"
	"net/http"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestVirtualCircuitAndVLANTranslationResources(t *testing.T) {
	t.Parallel()
	for typeName, tc := range map[string]struct {
		newResource func() fwresource.Resource
		schema      testutil.SchemaValidation
	}{
		"netbox_virtual_circuit_type": {resources.NewVirtualCircuitTypeResource, testutil.SchemaValidation{
			Required: []string{"name", "slug"},
			Optional: []string{"color", "description", "tags", "custom_fields"},
			Computed: []string{"id"},
		}},
		"netbox_virtual_circuit": {resources.NewVirtualCircuitResource, testutil.SchemaValidation{
			Required: []string{"cid", "provider_network", "type"},
			Optional: []string{"provider_account", "tenant", "description", "comments", "tags", "custom_fields"},
			Computed: []string{"id"}, OptionalComputed: []string{"status"},
		}},
		"netbox_virtual_circuit_termination": {resources.NewVirtualCircuitTerminationResource, testutil.SchemaValidation{
			Required: []string{"virtual_circuit", "interface"},
			Optional: []string{"description", "tags", "custom_fields"},
			Computed: []string{"id"}, OptionalComputed: []string{"role"},
		}},
		"netbox_vlan_translation_policy": {resources.NewVLANTranslationPolicyResource, testutil.SchemaValidation{
			Required: []string{"name"},
			Optional: []string{"description", "comments", "tags", "custom_fields"},
			Computed: []string{"id"},
		}},
		"netbox_vlan_translation_rule": {resources.NewVLANTranslationRuleResource, testutil.SchemaValidation{
			Required: []string{"policy", "local_vid", "remote_vid"},
			Optional: []string{"description", "tags", "custom_fields"},
			Computed: []string{"id"},
		}},
	} {
		t.Run(typeName, func(t *testing.T) {
			t.Parallel()
			resp := &fwresource.SchemaResponse{}
			tc.newResource().Schema(context.Background(), fwresource.SchemaRequest{}, resp)
			testutil.ValidateResourceSchema(t, resp.Schema.Attributes, tc.schema)
			testutil.ValidateResourceMetadata(t, tc.newResource(), "netbox", typeName)
			testutil.ValidateResourceConfigure(t, tc.newResource())
		})
	}
}

// What the server is too old for is an error in the plan, without a request.
// NetBox itself ignores attributes that it doesn't know.
func TestVirtualCircuitAndVLANTranslationRequirements(t *testing.T) {
	t.Parallel()
	circuit := map[string]any{"cid": "a", "provider_network": "1", "type": "1"}
	policy := map[string]any{"name": "a"}
	rule := map[string]any{"policy": "1", "local_vid": 1, "remote_vid": 2}
	device := map[string]any{"device": "1", "name": "a", "type": "virtual"}
	vm := map[string]any{"virtual_machine": "1", "name": "a"}
	tags := []tftypes.Value{tftypes.NewValue(tftypes.String, "a")}
	with := func(config map[string]any, name string, value any) map[string]any {
		result := map[string]any{name: value}
		for k, v := range config {
			result[k] = v
		}
		return result
	}
	for name, tc := range map[string]struct {
		version, typeName string
		config            map[string]any
		want              string
	}{
		"type on 4.1":              {"4.1.11", "netbox_virtual_circuit_type", map[string]any{"name": "a", "slug": "a"}, "4.2"},
		"circuit on 4.1":           {"4.1.11", "netbox_virtual_circuit", circuit, "4.2"},
		"termination on 4.1":       {"4.1.11", "netbox_virtual_circuit_termination", map[string]any{"virtual_circuit": "1", "interface": "1"}, "4.2"},
		"policy on 4.1":            {"4.1.11", "netbox_vlan_translation_policy", policy, "4.2"},
		"rule on 4.1":              {"4.1.11", "netbox_vlan_translation_rule", rule, "4.2"},
		"policy on 4.2":            {"4.2.9", "netbox_vlan_translation_policy", policy, ""},
		"policy comments on 4.4":   {"4.4.10", "netbox_vlan_translation_policy", with(policy, "comments", "b"), "4.5"},
		"unknown comments on 4.4":  {"4.4.10", "netbox_vlan_translation_policy", with(policy, "comments", tftypes.UnknownValue), "4.5"},
		"policy comments on 4.5":   {"4.5.10", "netbox_vlan_translation_policy", with(policy, "comments", "b"), ""},
		"policy tags on 4.6":       {"4.6.10", "netbox_vlan_translation_policy", with(policy, "tags", tags), "4.7"},
		"no policy tags on 4.6":    {"4.6.10", "netbox_vlan_translation_policy", with(policy, "tags", []tftypes.Value{}), ""},
		"rule tags on 4.6":         {"4.6.10", "netbox_vlan_translation_rule", with(rule, "tags", tags), "4.7"},
		"rule tags on 4.7":         {"4.7.8", "netbox_vlan_translation_rule", with(rule, "tags", tags), ""},
		"interface policy on 4.1":  {"4.1.11", "netbox_interface", with(device, "vlan_translation_policy", "1"), "4.2"},
		"interface on 4.1":         {"4.1.11", "netbox_interface", device, ""},
		"interface policy on 4.2":  {"4.2.9", "netbox_interface", with(device, "vlan_translation_policy", "1"), ""},
		"VM interface on 4.1":      {"4.1.11", "netbox_vm_interface", vm, ""},
		"VM interface policy, 4.1": {"4.1.11", "netbox_vm_interface", with(vm, "vlan_translation_policy", "1"), "4.2"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			server, schemas := newProviderServer(t, tc.version, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			}))
			sch := schemas[tc.typeName]
			none, err := tfprotov6.NewDynamicValue(sch.ValueType(), tftypes.NewValue(sch.ValueType(), nil))
			if err != nil {
				t.Fatal(err)
			}
			config := protoValue(t, sch, tc.config)
			resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
				TypeName: tc.typeName, PriorState: &none, ProposedNewState: config, Config: config})
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, d := range resp.Diagnostics {
				got = append(got, d.Summary)
			}
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("diagnostics = %q, want none", got)
			case tc.want != "" && (len(got) != 1 || got[0] != "Requires NetBox "+tc.want+" or later"):
				t.Errorf("diagnostics = %q, want only %q", got, "Requires NetBox "+tc.want+" or later")
			}
		})
	}
}
