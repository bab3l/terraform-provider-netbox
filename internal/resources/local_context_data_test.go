package resources

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestLocalContextDataPlan(t *testing.T) {
	t.Parallel()
	var (
		null    = types.StringNull()
		unknown = types.StringUnknown()
		value   = types.StringValue(`{"a":1}`)
		spaced  = types.StringValue(`{ "a": 1 }`)
		other   = types.StringValue(`{"a":2}`)
	)
	tests := map[string]struct {
		managed             string // the recorded value, "" for none
		config, state, plan types.String
		want                types.String
		warning             bool
	}{
		"removed":                               {"true", null, value, value, null, false},
		"removed with another change":           {"true", null, value, unknown, null, false},
		"set outside Terraform":                 {"false", null, value, value, value, false},
		"set outside Terraform, other change":   {"false", null, value, unknown, value, false},
		"not recorded":                          {"", null, value, value, value, true},
		"not recorded, other change":            {"", null, value, unknown, value, true},
		"not recorded, configured":              {"", value, value, value, value, false},
		"no data":                               {"", null, null, null, null, false},
		"no data, other change":                 {"false", null, null, unknown, null, false},
		"changed":                               {"true", other, value, other, other, false},
		"formatted differently":                 {"true", spaced, value, spaced, value, false},
		"configured, but not known until apply": {"true", unknown, value, unknown, unknown, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			req := planmodifier.StringRequest{Path: path.Root("local_context_data"), ConfigValue: tt.config, StateValue: tt.state, PlanValue: tt.plan}
			req.State.Raw = tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{}) // The object exists.
			// Its type is internal to the framework.
			reflect.ValueOf(&req.Private).Elem().Set(reflect.New(reflect.TypeOf(req.Private).Elem()))
			if tt.managed != "" {
				if diags := req.Private.SetKey(ctx, localContextDataManaged.key(), []byte(tt.managed)); diags.HasError() {
					t.Fatal(diags)
				}
			}
			resp := planmodifier.StringResponse{PlanValue: req.PlanValue}
			for _, modifier := range localContextDataAttribute("device").PlanModifiers {
				modifier.PlanModifyString(ctx, req, &resp)
				req.PlanValue = resp.PlanValue
			}
			if !resp.PlanValue.Equal(tt.want) {
				t.Errorf("planned %s, want %s", resp.PlanValue, tt.want)
			}
			if resp.Diagnostics.HasError() || (resp.Diagnostics.WarningsCount() == 1) != tt.warning {
				t.Errorf("diagnostics: %v, want a warning: %t", resp.Diagnostics, tt.warning)
			}
		})
	}
}

type fakePrivateState map[string]string

func (s fakePrivateState) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	if value, ok := s[key]; ok {
		return []byte(value), nil
	}
	return nil, nil
}

func (s fakePrivateState) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	s[key] = string(value)
	return nil
}

func TestManagedAttributeRecordRead(t *testing.T) {
	t.Parallel()
	null, value := types.StringNull(), types.StringValue("a")
	read, newlyRead := managedAttribute{name: "a"}, managedAttribute{name: "a", newlyRead: true}
	for _, tt := range []struct {
		attribute      managedAttribute
		prior, current types.String
		before, want   string
	}{
		{read, value, value, "true", "true"},
		{read, value, null, "true", "false"},
		{read, value, null, "false", "false"},
		{read, value, value, "", ""},
		{read, null, value, "", ""},
		// Read must not touch the private state of every resource after an upgrade.
		{read, null, null, "", ""},
		{newlyRead, null, null, "", ""},
		{newlyRead, null, value, "", "false"},
		{newlyRead, value, value, "", "true"},
		{newlyRead, null, value, "true", "true"},
		{newlyRead, value, value, "false", "false"},
	} {
		private := fakePrivateState{}
		if tt.before != "" {
			private[tt.attribute.key()] = tt.before
		}
		var diags diag.Diagnostics
		tt.attribute.recordRead(context.Background(), tt.prior, tt.current, private, &diags)
		if got := private[tt.attribute.key()]; got != tt.want || diags.HasError() {
			t.Errorf("%+v from %s to %s with %q recorded: got %q, want %q (%v)", tt.attribute, tt.prior, tt.current, tt.before, got, tt.want, diags)
		}
	}
}
