package resources_unit_tests

import (
	"context"
	"encoding/json"
	"io"
	"math/big"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func parseNumber(t *testing.T, s string) *big.Float {
	t.Helper()
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// TestCustomFieldStateUpgradeFrom011 sends state written by provider 0.1.1
// through the provider server, as Terraform does.
func TestCustomFieldStateUpgradeFrom011(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	data, err := os.ReadFile("testdata/custom_field_state_v0.1.1.json")
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Resources []struct {
			Name      string
			Instances []struct {
				SchemaVersion int64 `json:"schema_version"`
				Attributes    json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}

	schemaResp := &fwresource.SchemaResponse{}
	resources.NewCustomFieldResource().Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	stateType := schemaResp.Schema.Type().TerraformType(ctx)

	want := map[string]map[string]string{
		"limits": {"validation_minimum": "10", "validation_maximum": "9007199254740993"},
		"plain":  {},
	}
	if len(state.Resources) != len(want) {
		t.Fatalf("the state has %d resources, want %d", len(state.Resources), len(want))
	}
	server := providerserver.NewProtocol6(provider.New("test")())()
	for _, res := range state.Resources {
		instance := res.Instances[0]
		if instance.SchemaVersion != 0 {
			t.Fatalf("%s: recorded with schema version %d, want 0", res.Name, instance.SchemaVersion)
		}
		resp, err := server.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
			TypeName: "netbox_custom_field",
			Version:  instance.SchemaVersion,
			RawState: &tfprotov6.RawState{JSON: instance.Attributes},
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range resp.Diagnostics {
			t.Fatalf("%s: %s: %s", res.Name, d.Summary, d.Detail)
		}
		upgraded, err := resp.UpgradedState.Unmarshal(stateType)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]tftypes.Value
		if err := upgraded.As(&got); err != nil {
			t.Fatal(err)
		}

		// Every attribute keeps the value it had.
		var before map[string]any
		if err := json.Unmarshal(instance.Attributes, &before); err != nil {
			t.Fatal(err)
		}
		for name, old := range before {
			value, ok := got[name]
			if !ok {
				t.Errorf("%s: %s is gone", res.Name, name)
				continue
			}
			switch old := old.(type) {
			case nil:
				if !value.IsNull() {
					t.Errorf("%s: %s = %s, was null", res.Name, name, value)
				}
			case string:
				if !value.Equal(tftypes.NewValue(tftypes.String, old)) {
					t.Errorf("%s: %s = %s, was %q", res.Name, name, value, old)
				}
			case bool:
				if !value.Equal(tftypes.NewValue(tftypes.Bool, old)) {
					t.Errorf("%s: %s = %s, was %v", res.Name, name, value, old)
				}
			case float64:
				number := new(big.Float).SetFloat64(old)
				if exact := want[res.Name][name]; exact != "" {
					number = parseNumber(t, exact)
				}
				if !value.Equal(tftypes.NewValue(tftypes.Number, number)) {
					t.Errorf("%s: %s = %s, was %s", res.Name, name, value, number)
				}
			case []any:
				var elements []tftypes.Value
				if err := value.As(&elements); err != nil || len(elements) != len(old) {
					t.Errorf("%s: %s = %s, was %v (%v)", res.Name, name, value, old, err)
				}
			}
		}
	}
}

// customFieldPlan returns a plan for a decimal custom field with the given
// limits; an empty string is null.
func customFieldPlan(t *testing.T, minimum, maximum string) tfsdk.Plan {
	t.Helper()
	ctx := context.Background()
	schemaResp := &fwresource.SchemaResponse{}
	resources.NewCustomFieldResource().Schema(ctx, fwresource.SchemaRequest{}, schemaResp)
	plan := tfsdk.Plan{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	number := func(s string) types.Number {
		if s == "" {
			return types.NumberNull()
		}
		return types.NumberValue(parseNumber(t, s))
	}
	diags := plan.Set(ctx, &resources.CustomFieldResourceModel{
		ID:                types.StringValue("7"),
		ObjectTypes:       types.SetValueMust(types.StringType, nil),
		Type:              types.StringValue("decimal"),
		Name:              types.StringValue("limits"),
		ValidationMinimum: number(minimum),
		ValidationMaximum: number(maximum),
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	return plan
}

func TestCustomFieldLimitsByNetBoxVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	for _, tc := range []struct {
		name, version    string
		minimum, maximum string
		wantMin, wantMax string // JSON sent
		wantErrors       []string
	}{
		{name: "whole numbers", version: "4.2.9", minimum: "10", maximum: "10.0", wantMin: "10", wantMax: "10"},
		{name: "whole numbers", version: "4.3", minimum: "-1", maximum: "1e2", wantMin: "-1", wantMax: "100"},
		{name: "integers above 2^53", version: "4.2", minimum: "-9007199254740993", maximum: "9223372036854775807", wantMin: "-9007199254740993", wantMax: "9223372036854775807"},
		{name: "cleared", version: "4.2", wantMin: "null", wantMax: "null"},
		{name: "one fractional", version: "4.3.7", minimum: "1", maximum: "1.5", wantErrors: []string{"validation_maximum"}},
		{name: "both fractional", version: "4.2.9", minimum: "0.1", maximum: "1.5", wantErrors: []string{"validation_minimum", "validation_maximum"}},
		{name: "fractional", version: "4.4.0", minimum: "0.1", maximum: "99.9999", wantMin: "0.1", wantMax: "99.9999"},
		{name: "fractional", version: "4.7.8", minimum: "-0.5", maximum: "10", wantMin: "-0.5", wantMax: "10"},
		{name: "fractional, unknown version", version: "", minimum: "0.5", wantMin: "0.5", wantMax: "null"},
	} {
		t.Run(tc.name+" on "+tc.version, func(t *testing.T) {
			t.Parallel()
			var sent map[string]json.RawMessage
			client := netboxversiontest.NewClient(t, tc.version, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Error(err)
				}
				if err := json.Unmarshal(body, &sent); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = io.WriteString(w, `{"id": 7, "url": "", "display": "limits", "object_types": [], "type": {"value": "decimal", "label": "Decimal"},
					"name": "limits", "data_type": "decimal", "created": null, "last_updated": null,
					"validation_minimum": `+string(sent["validation_minimum"])+`, "validation_maximum": `+string(sent["validation_maximum"])+`}`)
			}))
			r := resources.NewCustomFieldResource()
			configureResp := &fwresource.ConfigureResponse{}
			r.(fwresource.ResourceWithConfigure).Configure(ctx, fwresource.ConfigureRequest{ProviderData: client}, configureResp)
			plan := customFieldPlan(t, tc.minimum, tc.maximum)

			planResp := &fwresource.ModifyPlanResponse{Plan: plan}
			r.(fwresource.ResourceWithModifyPlan).ModifyPlan(ctx, fwresource.ModifyPlanRequest{Config: tfsdk.Config(plan), Plan: plan}, planResp)
			updateResp := &fwresource.UpdateResponse{State: tfsdk.State(plan)}
			testutil.InitPrivate(&updateResp.Private)
			r.Update(ctx, fwresource.UpdateRequest{Config: tfsdk.Config(plan), Plan: plan, State: tfsdk.State(plan)}, updateResp)

			if len(tc.wantErrors) > 0 {
				if sent != nil {
					t.Error("the request was sent")
				}
				for step, diags := range map[string]interface{ ErrorsCount() int }{"plan": planResp.Diagnostics, "apply": updateResp.Diagnostics} {
					if diags.ErrorsCount() != len(tc.wantErrors) {
						t.Errorf("%s: got %v, want errors for %v", step, diags, tc.wantErrors)
					}
				}
				for i, d := range planResp.Diagnostics.Errors() {
					if !strings.Contains(d.Summary()+d.Detail(), "4.4") {
						t.Errorf("the error doesn't name NetBox 4.4: %s: %s", d.Summary(), d.Detail())
					}
					withPath, ok := d.(interface{ Path() path.Path })
					if !ok || i < len(tc.wantErrors) && !withPath.Path().Equal(path.Root(tc.wantErrors[i])) {
						t.Errorf("error %d isn't on %s: %v", i, tc.wantErrors[i], d)
					}
				}
				return
			}

			if planResp.Diagnostics.HasError() || updateResp.Diagnostics.HasError() {
				t.Fatalf("plan: %v, apply: %v", planResp.Diagnostics, updateResp.Diagnostics)
			}
			if got := string(sent["validation_minimum"]); got != tc.wantMin {
				t.Errorf("sent validation_minimum %s, want %s", got, tc.wantMin)
			}
			if got := string(sent["validation_maximum"]); got != tc.wantMax {
				t.Errorf("sent validation_maximum %s, want %s", got, tc.wantMax)
			}
			var before, after resources.CustomFieldResourceModel
			plan.Get(ctx, &before)
			updateResp.State.Get(ctx, &after)
			if !after.ValidationMinimum.Equal(before.ValidationMinimum) || !after.ValidationMaximum.Equal(before.ValidationMaximum) {
				t.Errorf("state %s to %s differs from the plan %s to %s", after.ValidationMinimum, after.ValidationMaximum, before.ValidationMinimum, before.ValidationMaximum)
			}
		})
	}
}
