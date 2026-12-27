package compat_unit_tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/datasources"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/bab3l/terraform-provider-netbox/internal/testutil"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NetBox 4.5 replaced a front port's rear_port and rear_port_position with
// rear_ports. These tests run the front port resources against a fake NetBox
// that answers with the recorded responses of each release.

// frontPortServer is a NetBox with one device or device type, one rear port and
// one front port.
type frontPortServer struct {
	t        *testing.T
	series   string
	template bool
	port     map[string]any // the recorded front port
	rearPort string         // the ID of its rear port

	rearPositions int  // the number of positions of the rear port
	hideRearPort  bool // the token may not view rear ports

	requests []frontPortRequest // the writes
	failPut  bool
}

type frontPortRequest struct {
	method string
	body   map[string]any
}

func newFrontPortServer(t *testing.T, series string, template bool) *frontPortServer {
	t.Helper()
	s := &frontPortServer{t: t, series: series, template: template, port: map[string]any{}, rearPositions: 4}
	if err := json.Unmarshal(load(t, series, "front_port"), &s.port); err != nil {
		t.Fatal(err)
	}
	if template {
		// The mappings of a front port template have the same form.
		device := s.port["device"].(map[string]any)
		delete(s.port, "device")
		s.port["device_type"] = map[string]any{"id": device["id"], "url": device["url"], "display": "dt", "model": "dt", "slug": "dt"}
	}
	var rear netbox.RearPort
	if err := json.Unmarshal(load(t, series, "rear_port"), &rear); err != nil {
		t.Fatal(err)
	}
	s.rearPort = types.Int64Value(rear.Id).String()
	return s
}

func (s *frontPortServer) hasMappings() bool { return atLeast(s.series, 4, 5) }

// accepts applies the checks that NetBox makes against the mappings the port has
// before the request.
func (s *frontPortServer) accepts(body map[string]any) bool {
	current, _ := s.port["rear_ports"].([]any)
	positions, ok := body["positions"].(float64)
	if !ok {
		positions, _ = s.port["positions"].(float64)
	}
	if int(positions) < len(current) {
		return false
	}
	planned, _ := body["rear_ports"].([]any)
	for _, p := range planned {
		for _, c := range current {
			p, c := p.(map[string]any), c.(map[string]any)
			if p["rear_port"] == c["rear_port"] && p["rear_port_position"] == c["rear_port_position"] {
				return false
			}
		}
	}
	return true
}

func (s *frontPortServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(status int, v any) {
		w.WriteHeader(status)
		if raw, ok := v.([]byte); ok {
			_, _ = w.Write(raw)
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	switch {
	case strings.Contains(r.URL.Path, "/front-port"):
		if r.Method == http.MethodGet {
			reply(http.StatusOK, s.port)
			return
		}
		data, err := io.ReadAll(r.Body)
		if err != nil {
			s.t.Error(err)
		}
		body := map[string]any{}
		if err := json.Unmarshal(data, &body); err != nil {
			s.t.Error(err)
		}
		s.requests = append(s.requests, frontPortRequest{r.Method, body})
		if r.Method == http.MethodPut && s.failPut {
			reply(http.StatusBadRequest, map[string]any{"rear_ports": "in use"})
			return
		}
		if s.hasMappings() && r.Method != http.MethodPost && !s.accepts(body) {
			reply(http.StatusBadRequest, map[string]any{"rear_ports": "conflicts with the current mappings"})
			return
		}
		// Like NetBox, keep what the request leaves out and ignore the fields
		// that the release doesn't have.
		for _, field := range []string{"rear_ports", "positions"} {
			if value, ok := body[field]; ok && s.hasMappings() {
				s.port[field] = value
			}
		}
		if value, ok := body["rear_port_position"]; ok && !s.hasMappings() {
			s.port["rear_port_position"] = value
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		reply(status, s.port)
	case strings.Contains(r.URL.Path, "/rear-port"):
		rear := map[string]any{}
		if err := json.Unmarshal(load(s.t, s.series, "rear_port"), &rear); err != nil {
			s.t.Error(err)
		}
		rear["positions"] = s.rearPositions
		if strings.HasSuffix(strings.TrimSuffix(r.URL.Path, "/"), "-templates") {
			reply(http.StatusOK, map[string]any{"count": 1, "results": []any{rear}})
			return
		}
		if s.hideRearPort {
			reply(http.StatusForbidden, map[string]any{"detail": "no permission"})
			return
		}
		reply(http.StatusOK, rear)
	case strings.Contains(r.URL.Path, "/devices/"):
		reply(http.StatusOK, load(s.t, s.series, "device"))
	case strings.Contains(r.URL.Path, "/device-types/"):
		reply(http.StatusOK, s.port["device_type"])
	default:
		s.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		w.WriteHeader(http.StatusNotFound)
	}
}

// frontPortHarness plans and applies one front port resource.
type frontPortHarness struct {
	t      *testing.T
	server *frontPortServer
	res    resource.ResourceWithModifyPlan
	schema schema.Schema
}

func newFrontPortHarness(t *testing.T, server *frontPortServer) *frontPortHarness {
	t.Helper()
	h := &frontPortHarness{t: t, server: server}
	r := resources.NewFrontPortResource()
	if server.template {
		r = resources.NewFrontPortTemplateResource()
	}
	h.res = r.(resource.ResourceWithModifyPlan)
	var configured resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(),
		resource.ConfigureRequest{ProviderData: netboxversiontest.NewClient(t, server.series, server)}, &configured)
	h.noError(configured.Diagnostics)
	var s resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &s)
	h.noError(s.Diagnostics)
	h.schema = s.Schema
	return h
}

func (h *frontPortHarness) noError(diags diag.Diagnostics) {
	h.t.Helper()
	if diags.HasError() {
		h.t.Fatalf("diagnostics: %v", diags)
	}
}

func (h *frontPortHarness) null() tftypes.Value {
	return tftypes.NewValue(h.schema.Type().TerraformType(context.Background()), nil)
}

// state returns a state with the given mapping attributes.
func (h *frontPortHarness) state(attrs map[string]attr.Value) tfsdk.State {
	h.t.Helper()
	state := tfsdk.State{Schema: h.schema, Raw: h.null()}
	set := func(name string, value any) {
		h.noError(state.SetAttribute(context.Background(), path.Root(name), value))
	}
	set("name", h.server.port["name"])
	set("type", "8p8c")
	if h.server.template {
		set("id", int64(1))
		set("device_type", "1")
	} else {
		set("id", "1")
		set("device", "1")
		set("mark_connected", false)
	}
	for name, value := range attrs {
		set(name, value)
	}
	return state
}

func (h *frontPortHarness) plan(prior *tfsdk.State, config map[string]attr.Value) (tfsdk.Plan, diag.Diagnostics) {
	h.t.Helper()
	raw := h.state(config).Raw
	req := resource.ModifyPlanRequest{
		Config: tfsdk.Config{Schema: h.schema, Raw: raw},
		Plan:   tfsdk.Plan{Schema: h.schema, Raw: raw},
		State:  tfsdk.State{Schema: h.schema, Raw: h.null()},
	}
	if prior != nil {
		req.State = *prior
	}
	resp := resource.ModifyPlanResponse{Plan: req.Plan}
	h.res.ModifyPlan(context.Background(), req, &resp)
	return resp.Plan, resp.Diagnostics
}

// apply plans and applies a configuration, and returns the new state.
func (h *frontPortHarness) apply(prior *tfsdk.State, config map[string]attr.Value) (tfsdk.State, diag.Diagnostics) {
	h.t.Helper()
	plan, diags := h.plan(prior, config)
	h.noError(diags)
	if prior == nil {
		resp := resource.CreateResponse{State: tfsdk.State{Schema: h.schema, Raw: h.null()}}
		testutil.InitPrivate(&resp.Private)
		h.res.Create(context.Background(), resource.CreateRequest{Config: tfsdk.Config(plan), Plan: plan}, &resp)
		return resp.State, resp.Diagnostics
	}
	resp := resource.UpdateResponse{State: *prior}
	testutil.InitPrivate(&resp.Private)
	h.res.Update(context.Background(), resource.UpdateRequest{Config: tfsdk.Config(plan), Plan: plan, State: *prior}, &resp)
	return resp.State, resp.Diagnostics
}

func (h *frontPortHarness) read(prior tfsdk.State) tfsdk.State {
	h.t.Helper()
	resp := resource.ReadResponse{State: prior}
	h.res.Read(context.Background(), resource.ReadRequest{State: prior}, &resp)
	h.noError(resp.Diagnostics)
	return resp.State
}

type attributeGetter interface {
	GetAttribute(ctx context.Context, path path.Path, target interface{}) diag.Diagnostics
}

// expect checks the four mapping attributes of a plan or state.
func (h *frontPortHarness) expect(got attributeGetter, want map[string]attr.Value) {
	h.t.Helper()
	var m resources.FrontPortMappingsModel
	h.noError(got.GetAttribute(context.Background(), path.Root("rear_port"), &m.RearPort))
	h.noError(got.GetAttribute(context.Background(), path.Root("rear_port_position"), &m.RearPortPosition))
	h.noError(got.GetAttribute(context.Background(), path.Root("positions"), &m.Positions))
	h.noError(got.GetAttribute(context.Background(), path.Root("rear_ports"), &m.RearPorts))
	for name, value := range map[string]attr.Value{
		"rear_port": m.RearPort, "rear_port_position": m.RearPortPosition, "positions": m.Positions, "rear_ports": m.RearPorts,
	} {
		if !value.Equal(want[name]) {
			h.t.Errorf("%s = %s, want %s", name, value, want[name])
		}
	}
}

func rearPorts(elements ...attr.Value) types.Set {
	return types.SetValueMust(utils.FrontPortMappingType, append([]attr.Value{}, elements...))
}

func rearPortMapping(position int32, rearPort string, rearPortPosition int32) attr.Value {
	return utils.FrontPortMappingValue(types.Int32Value(position), types.StringValue(rearPort), types.Int32Value(rearPortPosition))
}

func oneMapping(rearPort string, rearPortPosition int32) map[string]attr.Value {
	return map[string]attr.Value{
		"rear_port":          types.StringValue(rearPort),
		"rear_port_position": types.Int32Value(rearPortPosition),
		"positions":          types.Int32Value(1),
		"rear_ports":         rearPorts(rearPortMapping(1, rearPort, rearPortPosition)),
	}
}

func forFrontPortServers(t *testing.T, test func(t *testing.T, h *frontPortHarness)) {
	for _, series := range seriesDirs(t) {
		for name, template := range map[string]bool{"front_port": false, "front_port_template": true} {
			t.Run(series+"/"+name, func(t *testing.T) {
				test(t, newFrontPortHarness(t, newFrontPortServer(t, series, template)))
			})
		}
	}
}

// checkMappingRequest checks that a request sends one mapping of position 1 in
// the form of the release, and nothing of the other form.
func checkMappingRequest(h *frontPortHarness, request frontPortRequest, rearPortPosition float64) {
	h.t.Helper()
	var rearPort float64
	if err := json.Unmarshal([]byte(h.server.rearPort), &rearPort); err != nil {
		h.t.Fatal(err)
	}
	want := map[string]any{"rear_port": rearPort, "rear_port_position": rearPortPosition}
	if h.server.hasMappings() {
		want["position"] = 1.0
		want = map[string]any{"rear_ports": []any{want}}
	}
	for _, field := range []string{"rear_port", "rear_port_position", "rear_ports"} {
		got, sent := request.body[field]
		expected, wanted := want[field]
		if sent != wanted || !reflect.DeepEqual(got, expected) {
			h.t.Errorf("%s request has %s = %v (sent: %v), want %v", request.method, field, got, sent, expected)
		}
	}
}

// Both forms of the configuration send the same mapping, in the form the
// release understands, and give the same state.
func TestFrontPortMappingsCreateAndUpdate(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		rear := h.server.rearPort
		alias := map[string]attr.Value{"rear_port": types.StringValue(rear)}
		mappings := map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, rear, 1))}

		for _, config := range []map[string]attr.Value{alias, mappings} {
			h.server.requests = nil
			state, diags := h.apply(nil, config)
			h.noError(diags)
			h.expect(state, oneMapping(rear, 1))
			if len(h.server.requests) != 1 {
				t.Fatalf("requests: %v", h.server.requests)
			}
			checkMappingRequest(h, h.server.requests[0], 1)

			// NetBox 4.5 rejects a mapping that the port already has.
			state, diags = h.apply(&state, config)
			h.noError(diags)
			h.expect(state, oneMapping(rear, 1))
			if _, sent := h.server.requests[1].body["rear_ports"]; sent {
				t.Errorf("unchanged mappings were sent: %v", h.server.requests[1])
			}

			state, diags = h.apply(&state, map[string]attr.Value{
				"rear_port": types.StringValue(rear), "rear_port_position": types.Int32Value(3)})
			h.noError(diags)
			h.expect(state, oneMapping(rear, 3))
			if len(h.server.requests) != 3 {
				t.Fatalf("requests: %v", h.server.requests)
			}
			checkMappingRequest(h, h.server.requests[2], 3)
			_, diags = h.apply(&state, config)
			h.noError(diags)
		}
	})
}

// State written by 0.1 releases has only the alias. A port that has its mapping
// plans no change. A port that those releases created on NetBox 4.5 or later
// lacks it: refresh must show that, and apply add it.
func TestFrontPortMappingsStateFrom01(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		rear := h.server.rearPort
		config := map[string]attr.Value{"rear_port": types.StringValue(rear)}
		old := h.state(map[string]attr.Value{"rear_port": types.StringValue(rear), "rear_port_position": types.Int32Value(1)})

		state := h.read(old)
		h.expect(state, oneMapping(rear, 1))
		plan, diags := h.plan(&state, config)
		h.noError(diags)
		h.expect(plan, oneMapping(rear, 1))

		if !h.server.hasMappings() {
			return
		}
		h.server.port["rear_ports"] = []any{}
		state = h.read(old)
		h.expect(state, map[string]attr.Value{
			"rear_port": types.StringNull(), "rear_port_position": types.Int32Null(), "positions": types.Int32Value(1), "rear_ports": rearPorts(),
		})
		plan, diags = h.plan(&state, config)
		h.noError(diags)
		h.expect(plan, oneMapping(rear, 1))
		state, diags = h.apply(&state, config)
		h.noError(diags)
		h.expect(state, oneMapping(rear, 1))
		if len(h.server.requests) != 1 || h.server.requests[0].method != http.MethodPut {
			t.Fatalf("requests: %v", h.server.requests)
		}
		checkMappingRequest(h, h.server.requests[0], 1)
	})
}

func TestFrontPortMappingsImport(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		resp := resource.ImportStateResponse{State: tfsdk.State{Schema: h.schema, Raw: h.null()}}
		h.res.(resource.ResourceWithImportState).ImportState(context.Background(), resource.ImportStateRequest{ID: "1"}, &resp)
		h.noError(resp.Diagnostics)
		h.expect(h.read(resp.State), oneMapping(h.server.rearPort, 1))
	})
}

// What NetBox before 4.5 can't store is an error at plan time.
func TestFrontPortMappingsRequireNetBox45(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		for name, config := range map[string]map[string]attr.Value{
			"two mappings":   {"rear_ports": rearPorts(rearPortMapping(1, "1", 1), rearPortMapping(2, "1", 2))},
			"other position": {"rear_ports": rearPorts(rearPortMapping(2, "1", 1))},
			"no mapping":     {"rear_ports": rearPorts()},
			"positions":      {"rear_ports": rearPorts(rearPortMapping(1, "1", 1)), "positions": types.Int32Value(2)},
		} {
			_, diags := h.plan(nil, config)
			if h.server.hasMappings() {
				if diags.HasError() {
					t.Errorf("%s: %v", name, diags)
				}
			} else if len(diags) != 1 || diags[0].Summary() != "Requires NetBox 4.5 or later" {
				t.Errorf("%s: diagnostics = %v", name, diags)
			}
		}
	})
}

// NetBox lets a port get more mappings than positions, and then rejects requests
// that leave the number of positions as it is.
func TestFrontPortMappingsRepairTooFewPositions(t *testing.T) {
	h := newestFrontPortHarness(t, false)
	rear := h.server.rearPort
	first := h.server.port["rear_ports"].([]any)[0].(map[string]any)
	h.server.port["rear_ports"] = []any{first, map[string]any{"position": 2.0, "rear_port": first["rear_port"], "rear_port_position": 2.0}}
	state := h.read(h.state(nil))
	state, diags := h.apply(&state, map[string]attr.Value{"rear_port": types.StringValue(rear)})
	h.noError(diags)
	h.expect(state, oneMapping(rear, 1))
}

// A port can drop to fewer positions than it has mappings.
func TestFrontPortMappingsShrink(t *testing.T) {
	h := newestFrontPortHarness(t, false)
	rear := h.server.rearPort
	two := map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, rear, 1), rearPortMapping(2, rear, 2))}
	state, diags := h.apply(nil, two)
	h.noError(diags)
	h.server.requests = nil
	_, diags = h.apply(&state, map[string]attr.Value{"positions": types.Int32Value(1), "rear_ports": rearPorts(rearPortMapping(1, rear, 3))})
	h.noError(diags)
	if len(h.server.requests) != 2 || h.server.requests[0].method != http.MethodPatch {
		t.Errorf("requests: %v", h.server.requests)
	}
}

func newestFrontPortHarness(t *testing.T, template bool) *frontPortHarness {
	t.Helper()
	series := seriesDirs(t)
	return newFrontPortHarness(t, newFrontPortServer(t, series[len(series)-1], template))
}

// Mappings that reuse a rear port position of the port need the old mappings
// removed first. If the update then fails, they are put back.
func TestFrontPortMappingsReplaceOverlapping(t *testing.T) {
	for name, template := range map[string]bool{"front_port": false, "front_port_template": true} {
		t.Run(name, func(t *testing.T) {
			h := newestFrontPortHarness(t, template)
			rear := h.server.rearPort
			before := h.server.port["rear_ports"]
			state := h.read(h.state(nil))
			config := map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, rear, 2), rearPortMapping(2, rear, 1))}

			h.server.failPut = true
			_, diags := h.apply(&state, config)
			if !diags.HasError() {
				t.Error("no error for the failed update")
			}
			if got := h.server.port["rear_ports"]; !reflect.DeepEqual(got, before) {
				t.Errorf("mappings after the failed update = %v, want %v", got, before)
			}

			h.server.failPut, h.server.requests = false, nil
			state, diags = h.apply(&state, config)
			h.noError(diags)
			h.expect(state, map[string]attr.Value{
				"rear_port": types.StringNull(), "rear_port_position": types.Int32Null(), "positions": types.Int32Value(2), "rear_ports": config["rear_ports"],
			})
			var methods []string
			for _, r := range h.server.requests {
				methods = append(methods, r.method)
			}
			if !slices.Equal(methods, []string{http.MethodPatch, http.MethodPut}) {
				t.Fatalf("requests: %v", h.server.requests)
			}
			if cleared, ok := h.server.requests[0].body["rear_ports"].([]any); !ok || len(cleared) != 0 {
				t.Errorf("the first request should only remove the mappings: %v", h.server.requests[0])
			}
		})
	}
}

func TestFrontPortMappingsPlan(t *testing.T) {
	unknownRear := utils.FrontPortMappingValue(types.Int32Value(1), types.StringUnknown(), types.Int32Value(3))
	unknownPosition := utils.FrontPortMappingValue(types.Int32Unknown(), types.StringValue("1"), types.Int32Value(3))
	for name, tc := range map[string]struct {
		config, want map[string]attr.Value
		err          string
	}{
		"alias to a new rear port": {
			config: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_port_position": types.Int32Value(3)},
			want: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_port_position": types.Int32Value(3),
				"positions": types.Int32Unknown(), "rear_ports": rearPorts(unknownRear)},
		},
		"mapping to a new rear port": {
			config: map[string]attr.Value{"rear_ports": rearPorts(unknownRear)},
			want: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_port_position": types.Int32Value(3),
				"positions": types.Int32Value(1), "rear_ports": rearPorts(unknownRear)},
		},
		"unknown position": {
			config: map[string]attr.Value{"rear_ports": rearPorts(unknownPosition)},
			want: map[string]attr.Value{"rear_port": types.StringValue("1"), "rear_port_position": types.Int32Value(3),
				"positions": types.Int32Unknown(), "rear_ports": rearPorts(unknownPosition)},
		},
		"unknown mappings": {
			config: map[string]attr.Value{"rear_ports": types.SetUnknown(utils.FrontPortMappingType)},
			want: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_port_position": types.Int32Unknown(),
				"positions": types.Int32Unknown(), "rear_ports": types.SetUnknown(utils.FrontPortMappingType)},
		},
		"unknown mapping": {
			config: map[string]attr.Value{"rear_ports": rearPorts(types.ObjectUnknown(utils.FrontPortMappingType.AttrTypes))},
			want: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_port_position": types.Int32Unknown(),
				"positions": types.Int32Unknown(), "rear_ports": rearPorts(types.ObjectUnknown(utils.FrontPortMappingType.AttrTypes))},
		},
		"both forms": {
			config: map[string]attr.Value{"rear_port": types.StringUnknown(), "rear_ports": rearPorts(unknownRear)},
			err:    "Invalid Attribute Combination",
		},
		"mappings with the alias position": {
			config: map[string]attr.Value{"rear_port_position": types.Int32Value(1), "rear_ports": rearPorts(unknownRear)},
			err:    "Invalid Attribute Combination",
		},
		"alias with positions": {
			config: map[string]attr.Value{"rear_port": types.StringUnknown(), "positions": types.Int32Value(1)},
			err:    "Invalid Attribute Combination",
		},
		"position mapped twice": {
			config: map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, "1", 1), rearPortMapping(1, "1", 2))},
			err:    "Duplicate front port position",
		},
		"too few positions": {
			config: map[string]attr.Value{"positions": types.Int32Value(2), "rear_ports": rearPorts(rearPortMapping(3, "1", 1))},
			err:    "Too few front port positions",
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newestFrontPortHarness(t, false)
			plan, diags := h.plan(nil, tc.config)
			if tc.err != "" {
				if len(diags) != 1 || diags[0].Summary() != tc.err {
					t.Errorf("diagnostics = %v, want %q", diags, tc.err)
				}
				return
			}
			h.noError(diags)
			h.expect(plan, tc.want)
		})
	}
}

// The aliases don't change the number of positions, which NetBox may hold for a
// port managed since before NetBox 4.5.
func TestFrontPortMappingsAliasKeepsPositions(t *testing.T) {
	h := newestFrontPortHarness(t, false)
	h.server.port["positions"] = 4.0
	state := h.read(h.state(map[string]attr.Value{"rear_port": types.StringValue(h.server.rearPort)}))
	want := oneMapping(h.server.rearPort, 1)
	want["positions"] = types.Int32Value(4)
	h.expect(state, want)
	plan, diags := h.plan(&state, map[string]attr.Value{"rear_port": types.StringValue(h.server.rearPort)})
	h.noError(diags)
	h.expect(plan, want)
}

// A template keeps referring to its rear port template by name, although NetBox
// 4.5 and later return only the ID.
func TestFrontPortTemplateMappingsByName(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		if !h.server.template {
			return
		}
		byName := map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, "Rear1", 1))}
		state, diags := h.apply(nil, byName)
		h.noError(diags)
		h.expect(state, oneMapping("Rear1", 1))
		checkMappingRequest(h, h.server.requests[0], 1)
		h.expect(h.read(state), oneMapping("Rear1", 1))
		// State that names another rear port template.
		other := h.state(map[string]attr.Value{"rear_port": types.StringValue("rear2")})
		h.expect(h.read(other), oneMapping(h.server.rearPort, 1))
	})
}

// The data sources give both forms on every release.
func TestFrontPortDataSourceMappings(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		ctx := context.Background()
		d, rearPortName := datasources.NewFrontPortDataSource(), "rear_port_name"
		if h.server.template {
			d, rearPortName = datasources.NewFrontPortTemplateDataSource(), "rear_port"
		}
		var configured datasource.ConfigureResponse
		d.(datasource.DataSourceWithConfigure).Configure(ctx,
			datasource.ConfigureRequest{ProviderData: netboxversiontest.NewClient(t, h.server.series, h.server)}, &configured)
		h.noError(configured.Diagnostics)
		var s datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &s)

		read := func() tfsdk.State {
			state := tfsdk.State{Schema: s.Schema, Raw: tftypes.NewValue(s.Schema.Type().TerraformType(ctx), nil)}
			h.noError(state.SetAttribute(ctx, path.Root("id"), int64(1)))
			resp := datasource.ReadResponse{State: state}
			d.Read(ctx, datasource.ReadRequest{Config: tfsdk.Config{Schema: s.Schema, Raw: state.Raw}}, &resp)
			h.noError(resp.Diagnostics)
			return resp.State
		}
		check := func(state tfsdk.State, id types.Int64, name types.String, position, positions types.Int32, set types.Set) {
			t.Helper()
			var gotID types.Int64
			var gotName types.String
			var gotPosition, gotPositions types.Int32
			var gotSet types.Set
			h.noError(state.GetAttribute(ctx, path.Root("rear_port_id"), &gotID))
			h.noError(state.GetAttribute(ctx, path.Root(rearPortName), &gotName))
			h.noError(state.GetAttribute(ctx, path.Root("rear_port_position"), &gotPosition))
			h.noError(state.GetAttribute(ctx, path.Root("positions"), &gotPositions))
			h.noError(state.GetAttribute(ctx, path.Root("rear_ports"), &gotSet))
			if !gotID.Equal(id) || !gotName.Equal(name) || !gotPosition.Equal(position) || !gotPositions.Equal(positions) || !gotSet.Equal(set) {
				t.Errorf("got %s %s %s %s %s", gotID, gotName, gotPosition, gotPositions, gotSet)
			}
		}

		id, err := utils.ParseID(h.server.rearPort)
		if err != nil {
			t.Fatal(err)
		}
		check(read(), types.Int64Value(id), types.StringValue("rear1"), types.Int32Value(1), types.Int32Value(1), rearPorts(rearPortMapping(1, h.server.rearPort, 1)))
		if h.server.hasMappings() {
			h.server.port["rear_ports"] = []any{}
			check(read(), types.Int64Null(), types.StringNull(), types.Int32Null(), types.Int32Value(1), rearPorts())
		}
	})
}

// NetBox 4.5 and later accept a mapping to a rear port position that doesn't
// exist, so the provider must not send it. Earlier releases reject it.
func TestFrontPortMappingsRearPortPositionDoesNotExist(t *testing.T) {
	forFrontPortServers(t, func(t *testing.T, h *frontPortHarness) {
		if !h.server.hasMappings() {
			return
		}
		rear := h.server.rearPort
		position := func(n int32) map[string]attr.Value {
			return map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, rear, n))}
		}
		invalid := func(diags diag.Diagnostics) {
			t.Helper()
			if !diags.HasError() || !strings.Contains(diags.Errors()[0].Summary(), "Rear port position doesn't exist") {
				t.Errorf("diagnostics: %v, want an error about the position", diags)
			}
			if len(h.server.requests) > 0 {
				t.Errorf("requests: %v, want none", h.server.requests)
			}
		}
		_, diags := h.apply(nil, position(5))
		invalid(diags)

		state, diags := h.apply(nil, position(4))
		h.noError(diags)
		h.server.requests = nil
		_, diags = h.apply(&state, position(5))
		invalid(diags)

		// A mapping that NetBox has already doesn't block other changes.
		h.server.rearPositions = 2
		state, diags = h.apply(&state, position(4))
		h.noError(diags)
		h.expect(state, oneMapping(rear, 4))
	})
}

// Without permission to view rear ports, the mapping can still be set.
func TestFrontPortMappingsRearPortHidden(t *testing.T) {
	server := newFrontPortServer(t, "4.7", false)
	server.hideRearPort = true
	h := newFrontPortHarness(t, server)
	state, diags := h.apply(nil, map[string]attr.Value{"rear_ports": rearPorts(rearPortMapping(1, server.rearPort, 3))})
	h.noError(diags)
	h.expect(state, oneMapping(server.rearPort, 3))
	if diags.WarningsCount() != 1 {
		t.Errorf("diagnostics: %v, want a warning", diags)
	}
}
