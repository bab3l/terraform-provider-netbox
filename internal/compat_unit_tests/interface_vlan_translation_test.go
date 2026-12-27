package compat_unit_tests

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// An interface can have a VLAN translation policy that provider 0.2.0 doesn't
// know about. The provider must show it without ever changing it, and clear only
// a policy that Terraform set.
func TestInterfaceVLANTranslationPolicy(t *testing.T) {
	const same = "description-a"
	type apply struct {
		policy      any
		description string
		planned     any
		sent        any
	}
	for name, applies := range map[string][]apply{
		"never configured":       {{nil, same, "1", "no update"}, {nil, "other", "1", 1.0}, {nil, same, "1", 1.0}},
		"configured as it is":    {{"1", same, "1", "no update"}},
		"set and removed":        {{"2", same, "2", 2.0}, {nil, same, nil, nil}},
		"cleared":                {{"", same, "", nil}, {"", same, "", "no update"}},
		"configured, then other": {{"2", same, "2", 2.0}, {"3", same, "3", 3.0}},
	} {
		for _, typeName := range []string{"netbox_interface", "netbox_vm_interface"} {
			t.Run(typeName+"/"+name, func(t *testing.T) {
				fake := newSampleNetBox(t, map[string]any{"mode": tagged})
				d := &managedAttributeObject{attribute: "vlan_translation_policy", terraform: newTerraform(t, typeName, fake.server.URL), fake: fake}
				state, text := d.tryImport()
				if text != "" {
					t.Fatal(text)
				}
				// The state of 0.2.0 doesn't have the attribute.
				d.state = state
				d.state[d.attribute] = tftypes.NewValue(tftypes.String, nil)
				d.refresh()
				d.expect("refreshed state", d.state, attributes{d.attribute: "1"})
				for i, step := range applies {
					planned, sent := d.apply(step.policy, step.description)
					if want := tftypes.NewValue(tftypes.String, step.planned); !planned.Equal(want) {
						t.Errorf("apply %d: planned %s, want %s", i+1, planned, want)
					}
					if sent != step.sent {
						t.Errorf("apply %d: sent %v, want %v", i+1, sent, step.sent)
					}
				}
			})
		}
	}
}
