package compat_unit_tests

import (
	"context"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Provider 0.1 could not send conditions, but it stored whatever NetBox returned
// when a rule was imported or refreshed: compact JSON, and "" or false in quotes
// for rules without conditions. Refreshing any of these must work.
func TestEventRuleConditionsRead(t *testing.T) {
	object := map[string]any{"attr": "name", "value": "x"}
	const compact = `{"attr":"name","value":"x"}`
	tests := map[string]struct {
		remote any
		state  types.String
		want   types.String
	}{
		"0.1 state, unchanged":     {object, types.StringValue(compact), types.StringValue(compact)},
		"0.1 state, quoted empty":  {"", types.StringValue(`""`), types.StringNull()},
		"0.1 state, false":         {false, types.StringValue("false"), types.StringNull()},
		"0.1 state, null":          {nil, types.StringNull(), types.StringNull()},
		"0.1 state, not an object": {object, types.StringValue(`"text"`), types.StringValue(compact)},
		"formatted by the user":    {object, types.StringValue(`{ "value": "x", "attr": "name" }`), types.StringValue(`{ "value": "x", "attr": "name" }`)},
		"empty string configured":  {nil, types.StringValue(""), types.StringValue("")},
		"removed in NetBox":        {nil, types.StringValue(compact), types.StringNull()},
		"added in NetBox":          {object, types.StringNull(), types.StringValue(compact)},
		"empty object":             {map[string]any{}, types.StringNull(), types.StringValue("{}")},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			body := map[string]any{
				"id": 1, "url": "", "display": "a", "name": "a", "object_types": []string{"dcim.site"},
				"event_types": []string{"object_created"}, "action_type": map[string]any{"value": "webhook", "label": "Webhook"},
				"action_object_type": "extras.webhook", "action_object_id": 1, "conditions": tt.remote,
			}

			r := resources.NewEventRuleResource()
			state := readResource(t, r, body)
			if diags := state.SetAttribute(ctx, path.Root("conditions"), tt.state); diags.HasError() {
				t.Fatal(diags)
			}
			resp := resource.ReadResponse{State: state}
			r.Read(ctx, resource.ReadRequest{State: state}, &resp)
			var got types.String
			resp.Diagnostics.Append(resp.State.GetAttribute(ctx, path.Root("conditions"), &got)...)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			if !got.Equal(tt.want) {
				t.Errorf("resource: got %s, want %s", got, tt.want)
			}

			data := readDataSource(t, datasources.NewEventRuleDataSource(), body)
			if diags := data.GetAttribute(ctx, path.Root("conditions"), &got); diags.HasError() {
				t.Fatal(diags)
			}
			want := types.StringNull()
			if v, ok := tt.remote.(map[string]any); ok && len(v) == 0 {
				want = types.StringValue("{}")
			} else if ok {
				want = types.StringValue(compact)
			}
			if !got.Equal(want) {
				t.Errorf("data source: got %s, want %s", got, want)
			}
		})
	}
}
