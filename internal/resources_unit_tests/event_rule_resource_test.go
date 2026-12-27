package resources_unit_tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// eventRuleResource returns the resource connected to a NetBox release, and a
// function that builds a value of its schema: null, except for attributes.
func eventRuleResource(t *testing.T, version string, handler http.Handler) (*resources.EventRuleResource, fwresource.SchemaResponse, func(map[string]tftypes.Value) tftypes.Value) {
	t.Helper()
	ctx := context.Background()
	r := resources.NewEventRuleResource().(*resources.EventRuleResource)
	r.Configure(ctx, fwresource.ConfigureRequest{ProviderData: netboxversiontest.NewClient(t, version, handler)}, &fwresource.ConfigureResponse{})

	var schema fwresource.SchemaResponse
	r.Schema(ctx, fwresource.SchemaRequest{}, &schema)
	object := schema.Schema.Type().TerraformType(ctx).(tftypes.Object)
	return r, schema, func(attributes map[string]tftypes.Value) tftypes.Value {
		values := make(map[string]tftypes.Value, len(object.AttributeTypes))
		for name, typ := range object.AttributeTypes {
			values[name] = tftypes.NewValue(typ, nil)
		}
		for name, value := range attributes {
			values[name] = value
		}
		return tftypes.NewValue(object, values)
	}
}

func TestEventRuleMissingActionObject(t *testing.T) {
	t.Parallel()

	str := func(v any) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	withID := map[string]tftypes.Value{"name": str("a"), "action_object_id": str("7")}
	withoutID := map[string]tftypes.Value{"name": str("a")}
	renamed := map[string]tftypes.Value{"name": str("b")}
	unknownID := map[string]tftypes.Value{"name": str("a"), "action_object_id": str(tftypes.UnknownValue)}

	tests := map[string]struct {
		version     string
		state, plan map[string]tftypes.Value // nil: no resource
		wantError   bool
	}{
		"4.4 create without":           {"4.4", nil, withoutID, false},
		"4.4 remove":                   {"4.4", withID, withoutID, false},
		"4.5 create without":           {"4.5", nil, withoutID, true},
		"4.5 remove":                   {"4.5", withID, withoutID, true},
		"4.5 update rule without":      {"4.5", withoutID, renamed, true},
		"4.5 unchanged rule without":   {"4.5", withoutID, withoutID, false},
		"4.5 create with":              {"4.5", nil, withID, false},
		"4.5 create, ID not known yet": {"4.5", nil, unknownID, false},
		"4.5 destroy":                  {"4.5", withoutID, nil, false},
		"unknown version":              {"", nil, withoutID, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, schema, object := eventRuleResource(t, tt.version, nil)
			value := func(attributes map[string]tftypes.Value) tftypes.Value {
				if attributes == nil {
					return tftypes.NewValue(schema.Schema.Type().TerraformType(context.Background()), nil)
				}
				return object(attributes)
			}
			plan := tfsdk.Plan{Schema: schema.Schema, Raw: value(tt.plan)}
			resp := fwresource.ModifyPlanResponse{Plan: plan}
			r.ModifyPlan(context.Background(), fwresource.ModifyPlanRequest{
				Config: tfsdk.Config(plan),
				State:  tfsdk.State{Schema: schema.Schema, Raw: value(tt.state)},
				Plan:   plan,
			}, &resp)
			if got := resp.Diagnostics.HasError(); got != tt.wantError {
				t.Errorf("error = %v, want %v: %v", got, tt.wantError, resp.Diagnostics)
			}
		})
	}
}

// The request leaves out action_object_id instead of sending null, which NetBox
// 4.5 and later reject.
func TestEventRuleNeverSendsNullActionObject(t *testing.T) {
	t.Parallel()

	requests := 0
	r, schema, object := eventRuleResource(t, "4.4", http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		requests++
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Error(err)
		}
		var sent map[string]any
		if err := json.Unmarshal(body, &sent); err != nil {
			t.Error(err)
		}
		if value, ok := sent["action_object_id"]; ok {
			t.Errorf("%s sent action_object_id = %v", req.Method, value)
		}
		w.Header().Set("Content-Type", "application/json")
		if req.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = io.Copy(w, strings.NewReader(`{"id": 1, "url": "", "display": "a", "name": "a", "object_types": ["dcim.site"],
			"event_types": ["object_created"], "action_type": {"value": "webhook", "label": "Webhook"},
			"action_object_type": "extras.webhook", "action_object_id": null}`))
	}))

	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	set := func(v string) tftypes.Value {
		return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, []tftypes.Value{str(v)})
	}
	raw := object(map[string]tftypes.Value{
		"id": str("1"), "name": str("a"), "object_types": set("dcim.site"), "event_types": set("object_created"),
		"action_type": str("webhook"), "action_object_type": str("extras.webhook"),
	})
	plan := tfsdk.Plan{Schema: schema.Schema, Raw: raw}
	state := tfsdk.State{Schema: schema.Schema, Raw: raw}

	created := fwresource.CreateResponse{State: state}
	testutil.InitPrivate(&created.Private)
	r.Create(context.Background(), fwresource.CreateRequest{Config: tfsdk.Config(plan), Plan: plan}, &created)
	updated := fwresource.UpdateResponse{State: state}
	testutil.InitPrivate(&updated.Private)
	r.Update(context.Background(), fwresource.UpdateRequest{Config: tfsdk.Config(plan), Plan: plan, State: state}, &updated)
	if created.Diagnostics.HasError() || updated.Diagnostics.HasError() {
		t.Fatalf("create: %v, update: %v", created.Diagnostics, updated.Diagnostics)
	}
	if requests != 2 {
		t.Errorf("got %d requests, want 2", requests)
	}
}
