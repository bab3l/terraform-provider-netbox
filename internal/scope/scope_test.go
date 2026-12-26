package scope

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/netboxversion/netboxversiontest"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// str returns null for "-", unknown for "?", and the string otherwise.
func str(s string) types.String {
	switch s {
	case "-":
		return types.StringNull()
	case "?":
		return types.StringUnknown()
	}
	return types.StringValue(s)
}

// num is str for a number.
func num(t *testing.T, s string) types.Int64 {
	t.Helper()
	switch v := str(s); {
	case v.IsNull():
		return types.Int64Null()
	case v.IsUnknown():
		return types.Int64Unknown()
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return types.Int64Value(n)
}

// model parses "site scope_type scope_id", each as str does.
func model(t *testing.T, s string) Model {
	t.Helper()
	f := strings.Fields(s)
	if len(f) != 3 {
		t.Fatalf("want three fields: %q", s)
	}
	return Model{Site: str(f[0]), ScopeType: str(f[1]), ScopeID: num(t, f[2])}
}

func TestModifyPlan(t *testing.T) {
	t.Parallel()
	const none = "- - -"
	tests := map[string]struct {
		config string
		prior  string // "" when the resource is being created
		plan   string // what the framework planned; "" for config over prior
		want   string
	}{
		"create without scope":         {config: none, plan: "? ? ?", want: none},
		"create with site":             {config: "dc1 - -", plan: "dc1 ? ?", want: "dc1 dcim.site ?"},
		"create with unknown site":     {config: "? - -", plan: "? ? ?", want: "? ? ?"},
		"create with site scope":       {config: "- dcim.site 5", plan: "? dcim.site 5", want: "5 dcim.site 5"},
		"create with unknown scope ID": {config: "- dcim.site ?", plan: "? dcim.site ?", want: "? dcim.site ?"},
		"create with unknown type":     {config: "- ? 5", plan: "? ? 5", want: "? ? 5"},
		"create with region scope":     {config: "- dcim.region ?", plan: "? dcim.region ?", want: "- dcim.region ?"},

		"site unchanged":             {config: "dc1 - -", prior: "dc1 dcim.site 5", want: "dc1 dcim.site 5"},
		"site unchanged, other diff": {config: "dc1 - -", prior: "dc1 dcim.site 5", plan: "dc1 ? ?", want: "dc1 dcim.site 5"},
		"site changed":               {config: "dc2 - -", prior: "dc1 dcim.site 5", want: "dc2 dcim.site ?"},
		"site removed":               {config: none, prior: "dc1 dcim.site 5", want: none},
		"rescoped outside Terraform": {config: "dc1 - -", prior: "- dcim.region 7", want: "dc1 dcim.site ?"},

		"0.1 state, not refreshed":             {config: "dc1 - -", prior: "dc1 - -", want: "dc1 - -"},
		"0.1 state, not refreshed, other diff": {config: "dc1 - -", prior: "dc1 - -", plan: "dc1 ? ?", want: "dc1 ? ?"},

		"switch from site":           {config: "- dcim.site 5", prior: "dc1 dcim.site 5", want: "dc1 dcim.site 5"},
		"switch from another site":   {config: "- dcim.site 6", prior: "dc1 dcim.site 5", want: "6 dcim.site 6"},
		"scope changed to a region":  {config: "- dcim.region 5", prior: "dc1 dcim.site 5", want: "- dcim.region 5"},
		"scope removed":              {config: none, prior: "- dcim.region 7", want: none},
		"scope added outside config": {config: none, prior: "9 dcim.site 9", want: none},
	}

	attributes := ResourceAttributes("thing")
	sch := schema.Schema{Attributes: attributes}
	objectType := sch.Type().TerraformType(context.Background())
	raw := func(m Model) tftypes.Value {
		values := map[string]tftypes.Value{}
		for name, v := range map[string]attr.Value{attrSite: m.Site, attrType: m.ScopeType, attrID: m.ScopeID} {
			tv, err := v.ToTerraformValue(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			values[name] = tv
		}
		return tftypes.NewValue(objectType, values)
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			config := model(t, tt.config)
			prior := tftypes.NewValue(objectType, nil)
			plan := config
			if tt.prior != "" {
				p := model(t, tt.prior)
				prior = raw(p)
				if plan.Site.IsNull() {
					plan.Site = p.Site
				}
				if plan.ScopeType.IsNull() {
					plan.ScopeType = p.ScopeType
				}
				if plan.ScopeID.IsNull() {
					plan.ScopeID = p.ScopeID
				}
			}
			if tt.plan != "" {
				plan = model(t, tt.plan)
			}
			req := resource.ModifyPlanRequest{
				Config: tfsdk.Config{Raw: raw(config), Schema: sch},
				Plan:   tfsdk.Plan{Raw: raw(plan), Schema: sch},
				State:  tfsdk.State{Raw: prior, Schema: sch},
			}
			resp := &resource.ModifyPlanResponse{Plan: tfsdk.Plan{Raw: raw(plan), Schema: sch}}
			ModifyPlan(context.Background(), req, resp)
			if resp.Diagnostics.HasError() {
				t.Fatal(resp.Diagnostics)
			}
			var got Model
			if diags := resp.Plan.Get(context.Background(), &got); diags.HasError() {
				t.Fatal(diags)
			}
			if want := model(t, tt.want); got != want {
				t.Errorf("planned %v, want %v", got, want)
			}
		})
	}

	t.Run("destroy", func(t *testing.T) {
		t.Parallel()
		resp := &resource.ModifyPlanResponse{}
		ModifyPlan(context.Background(), resource.ModifyPlanRequest{Plan: tfsdk.Plan{Raw: tftypes.NewValue(objectType, nil), Schema: sch}}, resp)
		if resp.Diagnostics.HasError() {
			t.Fatal(resp.Diagnostics)
		}
	})
}

// siteHandler answers the lookup of site "dc1" with ID 5, and finds no other.
func siteHandler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/dcim/sites/" {
			t.Errorf("unexpected request: %s", r.URL)
		}
		w.Header().Set("Content-Type", "application/json")
		result := `{"count":0,"results":[]}`
		for _, values := range r.URL.Query() {
			if values[0] == "dc1" {
				result = `{"count":1,"results":[{"id":5,"url":"http://netbox.example/api/dcim/sites/5/","display":"dc1","name":"dc1","slug":"dc1"}]}`
			}
		}
		_, _ = fmt.Fprint(w, result)
	})
}

func TestApply(t *testing.T) {
	noScope := strings.Join([]string{"null", "null"}, " ")
	t.Parallel()
	tests := map[string]struct {
		version, planned string
		want             string // scope_type and scope_id in the request
		wantErr          string // summary of the expected error
	}{
		"no scope":               {version: "4.2", planned: "- - -", want: noScope},
		"scope":                  {version: "4.2", planned: "- dcim.region 7", want: `"dcim.region" 7`},
		"scope on 4.7":           {version: "4.7", planned: "- dcim.region 7", want: `"dcim.region" 7`},
		"scope, unknown version": {version: "", planned: "- dcim.region 7", want: `"dcim.region" 7`},
		"site unchanged":         {version: "4.2", planned: "old dcim.site 5", want: `"dcim.site" 5`},
		"site to look up":        {version: "4.2", planned: "dc1 dcim.site ?", want: `"dcim.site" 5`},
		"site to look up, 0.1":   {version: "4.7", planned: "dc1 ? ?", want: `"dcim.site" 5`},
		"site not found":         {version: "4.2", planned: "dc2 dcim.site ?", wantErr: "Site lookup failed"},
		"site before 4.2":        {version: "4.1", planned: "dc1 dcim.site ?", wantErr: "Requires NetBox 4.2 or later"},
		"scope before 4.2":       {version: "4.1", planned: "- dcim.region 7", wantErr: "Requires NetBox 4.2 or later"},
		"type only":              {version: "4.2", planned: "- dcim.region -", wantErr: "Incomplete Scope"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := netboxversiontest.NewClient(t, tt.version, siteHandler(t))
			for _, req := range []request{&netbox.WritablePrefixRequest{}, &netbox.WritableClusterRequest{}} {
				m := model(t, tt.planned)
				var diags diag.Diagnostics
				m.ApplyScope(context.Background(), client, req, &diags)
				if tt.wantErr != "" {
					if !diags.HasError() || diags.Errors()[0].Summary() != tt.wantErr {
						t.Errorf("diagnostics %v, want error %q", diags, tt.wantErr)
					}
					continue
				}
				if diags.HasError() {
					t.Fatal(diags)
				}
				body, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				var fields map[string]json.RawMessage
				if err := json.Unmarshal(body, &fields); err != nil {
					t.Fatal(err)
				}
				if got := string(fields["scope_type"]) + " " + string(fields["scope_id"]); got != tt.want {
					t.Errorf("%T sends %s, want %s", req, got, tt.want)
				}
				if _, sent := fields["site"]; sent {
					t.Errorf("%T sends site, which NetBox 4.2 removed", req)
				}
			}
		})
	}
}

func TestRead(t *testing.T) {
	t.Parallel()
	const site5 = `"scope_type":"dcim.site","scope_id":5,"scope":{"id":5,"name":"DC 1","slug":"dc1"}`
	tests := map[string]struct {
		response, current, want string
	}{
		"no scope":            {`"scope_type":null,"scope_id":null,"scope":null`, "dc1 dcim.site 5", "- - -"},
		"site by slug":        {site5, "dc1 ? ?", "dc1 dcim.site 5"},
		"site by ID":          {site5, "5 dcim.site 5", "5 dcim.site 5"},
		"site not configured": {site5, "- - -", "5 dcim.site 5"},
		"site unknown":        {site5, "? dcim.site 5", "5 dcim.site 5"},
		"another site":        {site5, "dc2 dcim.site 6", "5 dcim.site 5"},
		"region":              {`"scope_type":"dcim.region","scope_id":7,"scope":{"id":7,"name":"EU","slug":"eu"}`, "dc1 dcim.site 5", "- dcim.region 7"},
		"site without object": {`"scope_type":"dcim.site","scope_id":5,"scope":null`, "- - -", "5 dcim.site 5"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var prefix netbox.Prefix
			if err := json.Unmarshal([]byte("{"+tt.response+"}"), &prefix); err != nil {
				t.Fatal(err)
			}
			m := model(t, tt.current)
			m.ReadScope(&prefix)
			if want := model(t, tt.want); m != want {
				t.Errorf("read %v, want %v", m, want)
			}
		})
	}
}

// pair parses "scope_type scope_id", each as str does.
func pair(t *testing.T, s string) Pair {
	t.Helper()
	m := model(t, "- "+s)
	return Pair{ScopeType: m.ScopeType, ScopeID: m.ScopeID}
}

func TestPairApplyScope(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		version, plan, prior string
		want                 string // the request's scope fields; "" for an error
	}{
		"never configured": {"4.2", "- -", "- -", `{"ssid":"x"}`},
		"configured":       {"4.2", "dcim.site 5", "- -", `{"scope_id":5,"scope_type":"dcim.site","ssid":"x"}`},
		"changed":          {"4.7", "dcim.region 6", "dcim.site 5", `{"scope_id":6,"scope_type":"dcim.region","ssid":"x"}`},
		"removed":          {"4.7", "- -", "dcim.site 5", `{"scope_id":null,"scope_type":null,"ssid":"x"}`},
		"incomplete":       {"4.7", "dcim.site -", "- -", ""},
		"NetBox 4.1":       {"4.1", "dcim.site 5", "- -", ""},
		"unused on 4.1":    {"4.1", "- -", "- -", `{"ssid":"x"}`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client := netboxversiontest.NewClient(t, tt.version, http.NotFoundHandler())
			req := netbox.NewWritableWirelessLANRequest("x")
			plan := pair(t, tt.plan)
			var diags diag.Diagnostics
			plan.ApplyScope(client, pair(t, tt.prior), req, &diags)
			if diags.HasError() != (tt.want == "") {
				t.Fatalf("diagnostics: %v", diags)
			}
			if tt.want == "" {
				return
			}
			got, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("request = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPairReadScope(t *testing.T) {
	t.Parallel()
	scoped, unscoped := &netbox.WirelessLAN{}, &netbox.WirelessLAN{}
	scoped.SetScopeType("dcim.site")
	scoped.SetScopeId(5)
	tests := map[string]struct {
		state     string
		object    *netbox.WirelessLAN
		importing bool
		want      string
	}{
		"not configured": {"- -", scoped, false, "- -"},
		"import":         {"- -", scoped, true, "dcim.site 5"},
		"drift":          {"dcim.region 6", scoped, false, "dcim.site 5"},
		"scope removed":  {"dcim.site 5", unscoped, false, "- -"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got := pair(t, tt.state)
			got.ReadScope(tt.object, tt.importing)
			if want := pair(t, tt.want); got != want {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}
