package compat_unit_tests

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// managedAttributeObject is an object in the state, with the provider's private
// state, that has an attribute whose value may come from outside Terraform.
type managedAttributeObject struct {
	*terraform
	attribute string
	fake      *sampleNetBox
	state     map[string]tftypes.Value
	private   []byte
}

func (d *managedAttributeObject) refresh() {
	d.t.Helper()
	resp, err := d.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: d.typeName, CurrentState: d.encode(d.schema, d.state), Private: d.private,
	})
	d.check(err, resp.Diagnostics)
	d.state, d.private = d.decode(resp.NewState), resp.Private
}

// apply plans and applies a configuration that is the state apart from the
// attribute and description. It returns the planned value, and the value in the
// request: "none" without one, and "no update" if nothing changed.
func (d *managedAttributeObject) apply(value any, description string) (tftypes.Value, any) {
	d.t.Helper()
	config := map[string]tftypes.Value{}
	proposed := map[string]tftypes.Value{}
	for _, a := range d.schema.Block.Attributes {
		config[a.Name] = d.state[a.Name]
		if !a.Optional && !a.Required {
			config[a.Name] = tftypes.NewValue(a.ValueType(), nil)
		}
		switch a.Name {
		case d.attribute:
			config[a.Name] = tftypes.NewValue(tftypes.String, value)
		case "description":
			config[a.Name] = tftypes.NewValue(tftypes.String, description)
		}
		proposed[a.Name] = config[a.Name]
		if a.Computed && config[a.Name].IsNull() {
			proposed[a.Name] = d.state[a.Name]
		}
	}
	ctx := context.Background()
	plan, err := d.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: d.typeName, Config: d.encode(d.schema, config), PriorState: d.encode(d.schema, d.state),
		ProposedNewState: d.encode(d.schema, proposed), PriorPrivate: d.private,
	})
	d.check(err, plan.Diagnostics)
	planned := d.decode(plan.PlannedState)
	if tftypes.NewValue(d.schema.ValueType(), planned).Equal(tftypes.NewValue(d.schema.ValueType(), d.state)) {
		return planned[d.attribute], "no update"
	}
	resp, err := d.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: d.typeName, Config: d.encode(d.schema, config), PriorState: d.encode(d.schema, d.state),
		PlannedState: plan.PlannedState, PlannedPrivate: plan.PlannedPrivate,
	})
	d.check(err, resp.Diagnostics)
	d.state, d.private = d.decode(resp.NewState), resp.Private
	if !planned[d.attribute].Equal(d.state[d.attribute]) {
		d.t.Errorf("%s was planned as %s and became %s", d.attribute, planned[d.attribute], d.state[d.attribute])
	}
	written := d.fake.lastWritten()
	if sent, ok := written[d.attribute]; ok {
		return planned[d.attribute], sent
	}
	return planned[d.attribute], "none"
}

// NetBox gives a new device the airflow of its type. The provider must show an
// airflow that isn't configured without ever clearing it.
func TestDeviceAirflow(t *testing.T) {
	const inNetBox = "airflow-a"
	start := func(t *testing.T) *managedAttributeObject {
		fake := newSampleNetBox(t, nil)
		d := &managedAttributeObject{attribute: "airflow", terraform: newTerraform(t, "netbox_device", fake.server.URL), fake: fake}
		state, text := d.tryImport()
		if text != "" {
			t.Fatal(text)
		}
		d.state = state
		return d
	}
	// from020 is a device last applied with v0.2.0: no private state, and only
	// a configured airflow in the state.
	from020 := func(t *testing.T, airflow any) *managedAttributeObject {
		d := start(t)
		d.state["airflow"] = tftypes.NewValue(tftypes.String, airflow)
		d.refresh()
		return d
	}
	imported := func(t *testing.T) *managedAttributeObject {
		d := from020(t, nil)
		d.refresh() // Once more, now that the state has the airflow.
		return d
	}
	const same = "description-a"

	type apply struct {
		airflow     any
		description string
		planned     any
		sent        any
	}
	for name, tt := range map[string]struct {
		device  func(t *testing.T) *managedAttributeObject
		applies []apply
	}{
		"never configured, from 0.2.0 or imported": {imported, []apply{
			{nil, same, inNetBox, "no update"},
			{nil, "other", inNetBox, inNetBox},
			{nil, same, inNetBox, inNetBox},
		}},
		"configured as imported": {imported, []apply{{inNetBox, same, inNetBox, "no update"}}},
		"removed after 0.2.0": {
			func(t *testing.T) *managedAttributeObject { return from020(t, inNetBox) },
			[]apply{{nil, same, nil, ""}},
		},
		"changed outside Terraform": {
			func(t *testing.T) *managedAttributeObject { return from020(t, "passive") },
			[]apply{{"passive", same, "passive", "passive"}},
		},
		"set and removed": {imported, []apply{
			{"passive", same, "passive", "passive"},
			{nil, same, nil, ""},
		}},
		"empty string": {imported, []apply{{"", same, "", ""}, {"", "other", "", ""}}},
	} {
		t.Run(name, func(t *testing.T) {
			d := tt.device(t)
			d.expect("refreshed state", d.state, attributes{"airflow": inNetBox})
			for i, step := range tt.applies {
				planned, sent := d.apply(step.airflow, step.description)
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
