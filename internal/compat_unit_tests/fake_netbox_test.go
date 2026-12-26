package compat_unit_tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// fakeNetBox answers the provider's requests with recorded responses.
type fakeNetBox struct {
	server *httptest.Server
	mu     sync.Mutex
	// objects holds response bodies by path. Lists wrap the single object stored
	// under the list's path.
	objects map[string]string
	// written is the body of the last POST or PUT.
	written map[string]interface{}
}

func newFakeNetBox(t *testing.T, version string, objects map[string]string) *fakeNetBox {
	t.Helper()
	fake := &fakeNetBox{objects: objects}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == statusPath {
			_, _ = io.WriteString(w, `{"netbox-version": "`+version+`"}`)
			return
		}
		object, ok := fake.objects[r.URL.Path]
		switch {
		case !ok:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		case r.Method == http.MethodPost || r.Method == http.MethodPut:
			fake.written = nil
			if err := json.NewDecoder(r.Body).Decode(&fake.written); err != nil {
				t.Errorf("%s %s: %v", r.Method, r.URL, err)
			}
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
			}
		case r.URL.RawQuery != "":
			object = `{"count": 1, "results": [` + object + `]}`
		}
		_, _ = io.WriteString(w, object)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

// terraform drives one resource type of the provider the way Terraform does.
type terraform struct {
	t        *testing.T
	server   tfprotov6.ProviderServer
	typeName string
	schema   *tfprotov6.Schema
}

// attributes maps attribute names to Go values; missing ones are null.
type attributes map[string]interface{}

// statusPath is where the provider asks for the NetBox version.
const statusPath = "/api/status/"

// unknown is a value that isn't known until apply.
const unknown = tftypes.UnknownValue

func newTerraform(t *testing.T, typeName string, fake *fakeNetBox) *terraform {
	t.Helper()
	ctx := context.Background()
	server := providerserver.NewProtocol6(provider.New("test")())()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	tf := &terraform{t: t, server: server, typeName: typeName, schema: schemas.ResourceSchemas[typeName]}
	config := tf.value(schemas.Provider, attributes{
		"server_url": fake.server.URL,
		"api_token":  "0123456789abcdef0123456789abcdef01234567",
	})
	resp, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: tf.encode(schemas.Provider, config)})
	tf.check(err, resp.Diagnostics)
	return tf
}

func (tf *terraform) value(schema *tfprotov6.Schema, set attributes) map[string]tftypes.Value {
	tf.t.Helper()
	values := map[string]tftypes.Value{}
	for _, attribute := range schema.Block.Attributes {
		values[attribute.Name] = tftypes.NewValue(attribute.ValueType(), set[attribute.Name])
	}
	for name := range set {
		if _, ok := values[name]; !ok {
			tf.t.Fatalf("%s has no attribute %s", tf.typeName, name)
		}
	}
	return values
}

func (tf *terraform) encode(schema *tfprotov6.Schema, values map[string]tftypes.Value) *tfprotov6.DynamicValue {
	tf.t.Helper()
	typ := schema.ValueType()
	var value tftypes.Value
	if values == nil {
		value = tftypes.NewValue(typ, nil)
	} else {
		value = tftypes.NewValue(typ, values)
	}
	encoded, err := tfprotov6.NewDynamicValue(typ, value)
	if err != nil {
		tf.t.Fatal(err)
	}
	return &encoded
}

func (tf *terraform) decode(encoded *tfprotov6.DynamicValue) map[string]tftypes.Value {
	tf.t.Helper()
	value, err := encoded.Unmarshal(tf.schema.ValueType())
	if err != nil {
		tf.t.Fatal(err)
	}
	var values map[string]tftypes.Value
	if err := value.As(&values); err != nil {
		tf.t.Fatal(err)
	}
	return values
}

func (tf *terraform) check(err error, diagnostics []*tfprotov6.Diagnostic) {
	tf.t.Helper()
	if err != nil {
		tf.t.Fatal(err)
	}
	if text := errorText(diagnostics); text != "" {
		tf.t.Fatalf("unexpected error: %s", text)
	}
}

func errorText(diagnostics []*tfprotov6.Diagnostic) string {
	var text []string
	for _, d := range diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			text = append(text, d.Summary+": "+d.Detail)
		}
	}
	return strings.Join(text, "\n")
}

// validate returns the configuration's validation errors.
func (tf *terraform) validate(config attributes) string {
	tf.t.Helper()
	resp, err := tf.server.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
		TypeName: tf.typeName,
		Config:   tf.encode(tf.schema, tf.value(tf.schema, config)),
	})
	if err != nil {
		tf.t.Fatal(err)
	}
	return errorText(resp.Diagnostics)
}

// loadState reads a state file entry, which may lack attributes added since.
func (tf *terraform) loadState(state attributes) map[string]tftypes.Value {
	tf.t.Helper()
	raw, err := json.Marshal(state)
	if err != nil {
		tf.t.Fatal(err)
	}
	resp, err := tf.server.UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{
		TypeName: tf.typeName,
		Version:  tf.schema.Version,
		RawState: &tfprotov6.RawState{JSON: raw},
	})
	tf.check(err, resp.Diagnostics)
	return tf.decode(resp.UpgradedState)
}

func (tf *terraform) refresh(state map[string]tftypes.Value) map[string]tftypes.Value {
	tf.t.Helper()
	resp, err := tf.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName:     tf.typeName,
		CurrentState: tf.encode(tf.schema, state),
	})
	tf.check(err, resp.Diagnostics)
	return tf.decode(resp.NewState)
}

// plan plans config against state, which is nil for a new resource.
func (tf *terraform) plan(config attributes, state map[string]tftypes.Value) map[string]tftypes.Value {
	tf.t.Helper()
	configValues := tf.value(tf.schema, config)
	// What Terraform proposes: the configuration, with the prior values of
	// computed attributes it leaves out.
	proposed := map[string]tftypes.Value{}
	for _, attribute := range tf.schema.Block.Attributes {
		proposed[attribute.Name] = configValues[attribute.Name]
		if attribute.Computed && configValues[attribute.Name].IsNull() && state != nil {
			proposed[attribute.Name] = state[attribute.Name]
		}
	}
	resp, err := tf.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         tf.typeName,
		Config:           tf.encode(tf.schema, configValues),
		PriorState:       tf.encode(tf.schema, state),
		ProposedNewState: tf.encode(tf.schema, proposed),
	})
	tf.check(err, resp.Diagnostics)
	if len(resp.RequiresReplace) > 0 {
		tf.t.Errorf("the plan replaces the resource because of %v", resp.RequiresReplace)
	}
	return tf.decode(resp.PlannedState)
}

// apply applies a plan and returns the new state and any error. It fails the
// test if the result contradicts the plan, as Terraform does.
func (tf *terraform) apply(config attributes, state, planned map[string]tftypes.Value) (map[string]tftypes.Value, string) {
	tf.t.Helper()
	resp, err := tf.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName:     tf.typeName,
		Config:       tf.encode(tf.schema, tf.value(tf.schema, config)),
		PriorState:   tf.encode(tf.schema, state),
		PlannedState: tf.encode(tf.schema, planned),
	})
	if err != nil {
		tf.t.Fatal(err)
	}
	if text := errorText(resp.Diagnostics); text != "" {
		return nil, text
	}
	result := tf.decode(resp.NewState)
	for name, value := range planned {
		if value.IsKnown() && !value.Equal(result[name]) {
			tf.t.Errorf("inconsistent result after apply: %s was %s, but now %s", name, value, result[name])
		}
	}
	return result, ""
}

// expect checks some attributes of a state or plan; nil means null.
func (tf *terraform) expect(what string, got map[string]tftypes.Value, want attributes) {
	tf.t.Helper()
	for name, wanted := range tf.value(tf.schema, want) {
		if _, checked := want[name]; checked && !got[name].Equal(wanted) {
			tf.t.Errorf("%s: %s = %s, want %s", what, name, got[name], wanted)
		}
	}
}

// expectNoChanges checks that a plan leaves the state as it is.
func (tf *terraform) expectNoChanges(state, planned map[string]tftypes.Value) {
	tf.t.Helper()
	for name, value := range planned {
		if !value.Equal(state[name]) {
			tf.t.Errorf("the plan changes %s from %s to %s", name, state[name], value)
		}
	}
}
