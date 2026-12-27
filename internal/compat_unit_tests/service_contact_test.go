package compat_unit_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// These tests drive netbox_service and netbox_contact through the provider's
// protocol server, as Terraform does, against a fake NetBox that reports a given
// version and answers with that version's recorded responses.

type attrs = map[string]any

// contactTitle is the title of every recorded contact.
const contactTitle = "Engineer"

// scriptedNetBox answers the requests the two resources make.
type scriptedNetBox struct {
	version  string
	response []byte     // for the service or contact itself
	sent     attrs      // body of the last create or update
	query    url.Values // of the last list request
}

func (f *scriptedNetBox) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	named := func(id int, name string) attrs {
		return attrs{"id": id, "url": "http://netbox.example/", "display": name, "name": name, "slug": name}
	}
	switch {
	case r.URL.Path == statusPath:
		reply(attrs{"netbox-version": f.version})
	case strings.HasPrefix(r.URL.Path, "/api/ipam/services/"), strings.HasPrefix(r.URL.Path, "/api/tenancy/contacts/"):
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			body, _ := io.ReadAll(r.Body)
			f.sent = nil
			_ = json.Unmarshal(body, &f.sent)
		}
		if r.Method == http.MethodGet && (strings.HasSuffix(r.URL.Path, "/services/") || strings.HasSuffix(r.URL.Path, "/contacts/")) {
			f.query = r.URL.Query()
			reply(attrs{"count": 1, "results": []json.RawMessage{f.response}})
			return
		}
		if r.Method == http.MethodPost {
			w.WriteHeader(http.StatusCreated)
		}
		_, _ = w.Write(f.response)
	case r.URL.Path == "/api/tenancy/contact-groups/":
		slug := r.URL.Query().Get("slug")
		reply(attrs{"count": 1, "results": []attrs{named(map[string]int{"one": 1, "two": 2}[slug], slug)}})
	case strings.HasPrefix(r.URL.Path, "/api/dcim/devices/"), strings.HasPrefix(r.URL.Path, "/api/virtualization/virtual-machines/"):
		reply(attrs{"count": 1, "results": []attrs{named(7, r.URL.Query().Get("name"))}})
	default:
		w.WriteHeader(http.StatusNotFound)
		reply(attrs{"detail": "unexpected request " + r.URL.String()})
	}
}

// protocolServer is the provider as Terraform talks to it.
type protocolServer struct {
	t      *testing.T
	server tfprotov6.ProviderServer
	schema *tfprotov6.Schema
	name   string
	data   *tfprotov6.Schema // the data source of the same name
}

func startProvider(t *testing.T, netboxServer *scriptedNetBox, resourceName string) *protocolServer {
	t.Helper()
	srv := httptest.NewServer(netboxServer)
	t.Cleanup(srv.Close)
	server := providerserver.NewProtocol6(provider.New("test")())()
	schemas, err := server.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	p := &protocolServer{t: t, server: server, schema: schemas.Provider, name: resourceName}
	configured, err := server.ConfigureProvider(context.Background(), &tfprotov6.ConfigureProviderRequest{
		Config: p.encode(attrs{"server_url": srv.URL, "api_token": "0123456789abcdef0123456789abcdef01234567"}),
	})
	p.noErrors(configured.Diagnostics, err)
	p.schema, p.data = schemas.ResourceSchemas[resourceName], schemas.DataSourceSchemas[resourceName]
	return p
}

func errorsIn(diags []*tfprotov6.Diagnostic) string {
	var messages []string
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			messages = append(messages, d.Summary+": "+d.Detail)
		}
	}
	return strings.Join(messages, "\n")
}

func (p *protocolServer) noErrors(diags []*tfprotov6.Diagnostic, err error) {
	p.t.Helper()
	if err != nil {
		p.t.Fatal(err)
	}
	if messages := errorsIn(diags); messages != "" {
		p.t.Fatal(messages)
	}
}

// encode turns attribute values into an object of the schema's type. Attributes
// left out are null.
func (p *protocolServer) encode(values attrs) *tfprotov6.DynamicValue {
	p.t.Helper()
	typ := p.schema.ValueType().(tftypes.Object)
	attributes := map[string]tftypes.Value{}
	for name, attributeType := range typ.AttributeTypes {
		attributes[name] = encodeValue(attributeType, values[name])
	}
	value, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, attributes))
	if err != nil {
		p.t.Fatal(err)
	}
	return &value
}

const unknownValue = "(unknown)"

func encodeValue(typ tftypes.Type, value any) tftypes.Value {
	var elementType tftypes.Type
	switch t := typ.(type) {
	case tftypes.Set:
		elementType = t.ElementType
	case tftypes.List:
		elementType = t.ElementType
	}
	if value == unknownValue {
		return tftypes.NewValue(typ, tftypes.UnknownValue)
	}
	elements, isCollection := value.([]any)
	if !isCollection {
		return tftypes.NewValue(typ, value)
	}
	encoded := make([]tftypes.Value, len(elements))
	for i, element := range elements {
		encoded[i] = encodeValue(elementType, element)
	}
	return tftypes.NewValue(typ, encoded)
}

// decode is the reverse of encode; it leaves nulls out.
func (p *protocolServer) decode(dynamic *tfprotov6.DynamicValue) attrs {
	p.t.Helper()
	value, err := dynamic.Unmarshal(p.schema.ValueType())
	if err != nil {
		p.t.Fatal(err)
	}
	var attributes map[string]tftypes.Value
	if err := value.As(&attributes); err != nil {
		p.t.Fatal(err)
	}
	out := attrs{}
	for name, attribute := range attributes {
		if decoded := decodeValue(p.t, attribute); decoded != nil {
			out[name] = decoded
		}
	}
	return out
}

func decodeValue(t *testing.T, value tftypes.Value) any {
	t.Helper()
	switch {
	case !value.IsKnown():
		return unknownValue
	case value.IsNull():
		return nil
	case value.Type().Is(tftypes.String):
		var s string
		if err := value.As(&s); err != nil {
			t.Fatal(err)
		}
		return s
	case value.Type().Is(tftypes.Number):
		var n big.Float
		if err := value.As(&n); err != nil {
			t.Fatal(err)
		}
		i, _ := n.Int64()
		return i
	default:
		var elements []tftypes.Value
		if err := value.As(&elements); err != nil {
			t.Fatal(err)
		}
		out := []any{}
		for _, element := range elements {
			out = append(out, decodeValue(t, element))
		}
		return out
	}
}

func (p *protocolServer) read(state attrs) attrs {
	p.t.Helper()
	resp, err := p.server.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{TypeName: p.name, CurrentState: p.encode(state)})
	if err != nil {
		p.t.Fatal(err)
	}
	p.noErrors(resp.Diagnostics, nil)
	return p.decode(resp.NewState)
}

// plan plans config on top of state (nil to create). It proposes a new state the
// way Terraform does: computed attributes that aren't configured keep their value.
func (p *protocolServer) plan(state, config attrs) (attrs, string) {
	p.t.Helper()
	proposed := attrs{}
	for _, attribute := range p.schema.Block.Attributes {
		if value, ok := config[attribute.Name]; ok {
			proposed[attribute.Name] = value
		} else if attribute.Computed {
			if value, ok := state[attribute.Name]; ok {
				proposed[attribute.Name] = value
			} else if state == nil {
				proposed[attribute.Name] = unknownValue
			}
		}
	}
	resp, err := p.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: p.name, PriorState: p.encodeState(state), ProposedNewState: p.encode(proposed), Config: p.encode(config),
	})
	if err != nil {
		p.t.Fatal(err)
	}
	if messages := errorsIn(resp.Diagnostics); messages != "" {
		return nil, messages
	}
	return p.decode(resp.PlannedState), ""
}

func (p *protocolServer) encodeState(state attrs) *tfprotov6.DynamicValue {
	p.t.Helper()
	if state != nil {
		return p.encode(state)
	}
	typ := p.schema.ValueType()
	value, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, nil))
	if err != nil {
		p.t.Fatal(err)
	}
	return &value
}

func (p *protocolServer) apply(state, config, planned attrs) (attrs, string) {
	p.t.Helper()
	resp, err := p.server.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: p.name, PriorState: p.encodeState(state), PlannedState: p.encode(planned), Config: p.encode(config),
	})
	if err != nil {
		p.t.Fatal(err)
	}
	if messages := errorsIn(resp.Diagnostics); messages != "" {
		return nil, messages
	}
	return p.decode(resp.NewState), ""
}

// readData reads the data source of the same name.
func (p *protocolServer) readData(config attrs) (attrs, string) {
	p.t.Helper()
	d := &protocolServer{t: p.t, server: p.server, schema: p.data, name: p.name}
	resp, err := d.server.ReadDataSource(context.Background(), &tfprotov6.ReadDataSourceRequest{TypeName: d.name, Config: d.encode(config)})
	if err != nil {
		p.t.Fatal(err)
	}
	if messages := errorsIn(resp.Diagnostics); messages != "" {
		return nil, messages
	}
	return d.decode(resp.State), ""
}

// with returns a copy of base with changes; a nil value removes the attribute.
func with(base, changes attrs) attrs {
	out := attrs{}
	for _, m := range []attrs{base, changes} {
		for name, value := range m {
			if value == nil {
				delete(out, name)
			} else {
				out[name] = value
			}
		}
	}
	return out
}

func wantAttributes(t *testing.T, what string, got, want attrs) {
	t.Helper()
	for name, value := range want {
		if !reflect.DeepEqual(got[name], value) {
			t.Errorf("%s: %s = %#v, want %#v", what, name, got[name], value)
		}
	}
}

// recordedIn returns the series that have a recording of fixture.
func recordedIn(t *testing.T, fixture string, atLeastSeries int) []string {
	t.Helper()
	var series []string
	for _, s := range seriesDirs(t) {
		if _, err := os.Stat(filepath.Join("testdata", s, fixture+".json")); err == nil {
			series = append(series, s)
		}
	}
	if len(series) < atLeastSeries {
		t.Fatalf("%s is recorded for %v, want at least %d series", fixture, series, atLeastSeries)
	}
	return series
}

func TestRecordedServices(t *testing.T) {
	for fixture, objectType := range map[string]string{
		"service_device":          "dcim.device",
		"service_virtual_machine": "virtualization.virtualmachine",
		"service_fhrp_group":      "ipam.fhrpgroup",
	} {
		for _, series := range recordedIn(t, fixture, 4) {
			t.Run(series+"/"+fixture, func(t *testing.T) {
				recorded := load(t, series, fixture)
				var service netbox.Service
				if err := json.Unmarshal(recorded, &service); err != nil {
					t.Fatal(err)
				}
				parent := utils.ServiceParentFromAPI(&service)
				if parent == nil || parent.ObjectType != objectType || parent.ID == 0 ||
					(parent.Name == "") != (objectType == "ipam.fhrpgroup") { // nested FHRP groups have no name
					t.Fatalf("parent = %+v, want a %s", parent, objectType)
				}
				id, alias := fmt.Sprint(parent.ID), map[string]string{"dcim.device": "device", "virtualization.virtualmachine": "virtual_machine"}[objectType]
				p := startProvider(t, &scriptedNetBox{version: series + ".0", response: recorded}, "netbox_service")

				imported := p.read(attrs{"id": fmt.Sprint(service.GetId())})
				// protocol and ports say the same as port_mappings, which provider 0.1
				// doesn't have.
				base := with(imported, attrs{"parent_object_type": nil, "parent_object_id": nil, "device": nil, "virtual_machine": nil, "port_mappings": nil})
				newForm := attrs{"parent_object_type": objectType, "parent_object_id": parent.ID}
				config := with(base, with(newForm, attrs{"id": nil}))
				wantAttributes(t, "imported", imported, with(attrs{"device": nil, "virtual_machine": nil}, newForm))
				if planned, errs := p.plan(imported, config); errs != "" || !reflect.DeepEqual(planned, imported) {
					t.Errorf("the new form changes the imported state: %v %s", planned, errs)
				}
				if alias == "" {
					if imported["device"] != nil || imported["virtual_machine"] != nil {
						t.Errorf("an alias is set for %s: %v", objectType, imported)
					}
					return
				}
				wantAttributes(t, "imported", imported, attrs{alias: id})

				// A state written by provider 0.1 has only the alias.
				for _, written := range []string{id, parent.Name} {
					oldState := with(base, attrs{alias: written})
					oldConfig := with(oldState, attrs{"id": nil})
					if planned, errs := p.plan(oldState, oldConfig); errs != "" || !reflect.DeepEqual(planned, oldState) {
						t.Errorf("%s = %q: the 0.1 state changes without a refresh: %v %s", alias, written, planned, errs)
					}
					refreshed := p.read(oldState)
					wantAttributes(t, "refreshed", refreshed, with(newForm, attrs{alias: written}))
					for form, c := range map[string]attrs{"old": oldConfig, "new": config} {
						if planned, errs := p.plan(refreshed, c); errs != "" || !reflect.DeepEqual(planned, refreshed) {
							t.Errorf("%s = %q: the %s form changes the refreshed state: %v %s", alias, written, form, planned, errs)
						}
					}
					// Another change on a state that wasn't refreshed.
					changed, errs := p.plan(oldState, with(oldConfig, attrs{"description": "changed"}))
					if errs != "" || changed["parent_object_type"] != objectType || changed["parent_object_id"] != unknownValue {
						t.Errorf("changing an unrefreshed 0.1 state: %v %s", changed, errs)
					}
				}

				// The service moved to an object the alias can't name.
				moved := with(base, attrs{"parent_object_type": "ipam.fhrpgroup", "parent_object_id": int64(9)})
				planned, errs := p.plan(moved, with(base, attrs{"id": nil, alias: id}))
				if errs != "" || planned[alias] != id || planned["parent_object_type"] != objectType {
					t.Errorf("drift is not planned: %v %s", planned, errs)
				}
			})
		}
	}
}

func TestServiceDataSourceByParent(t *testing.T) {
	for fixture, tc := range map[string]struct{ objectType, filter, alias string }{
		"service_device":          {"dcim.device", "device_id", "device"},
		"service_virtual_machine": {"virtualization.virtualmachine", "virtual_machine_id", "virtual_machine"},
		"service_fhrp_group":      {"ipam.fhrpgroup", "fhrpgroup_id", ""},
	} {
		for _, series := range recordedIn(t, fixture, 4) {
			t.Run(series+"/"+fixture, func(t *testing.T) {
				recorded := load(t, series, fixture)
				var service netbox.Service
				if err := json.Unmarshal(recorded, &service); err != nil {
					t.Fatal(err)
				}
				id := utils.ServiceParentFromAPI(&service).ID
				fake := &scriptedNetBox{version: series + ".0", response: recorded}
				p := startProvider(t, fake, "netbox_service")
				got, errs := p.readData(attrs{"name": service.GetName(), "parent_object_type": tc.objectType, "parent_object_id": id})
				if errs != "" {
					t.Fatal(errs)
				}
				if fake.query.Get(tc.filter) != fmt.Sprint(id) {
					t.Errorf("query = %v, want %s=%d", fake.query, tc.filter, id)
				}
				want := attrs{"parent_object_type": tc.objectType, "parent_object_id": id, "device": nil, "virtual_machine": nil}
				if tc.alias != "" {
					want[tc.alias] = fmt.Sprint(id)
				}
				wantAttributes(t, "data source", got, want)
			})
		}
	}

	fake := &scriptedNetBox{version: "4.2.9"}
	_, errs := startProvider(t, fake, "netbox_service").readData(attrs{"name": "x", "parent_object_type": "ipam.fhrpgroup", "parent_object_id": int64(1)})
	if !strings.Contains(errs, "Requires NetBox 4.3 or later") || fake.query != nil {
		t.Errorf("FHRP group on 4.2: error %q, query %v", errs, fake.query)
	}
}

func TestServiceRequests(t *testing.T) {
	const deviceType, vmType, fhrpType = "dcim.device", "virtualization.virtualmachine", "ipam.fhrpgroup"
	base := attrs{"name": "https", "protocol": "tcp", "ports": []any{int64(443)}}
	for _, tc := range []struct {
		name    string
		config  attrs
		planned attrs
		type_   string
		id      float64
		old     attrs // legacy fields sent before 4.3; nil means an error
	}{
		{"device", attrs{"device": "web"}, attrs{"parent_object_type": deviceType, "parent_object_id": unknownValue}, deviceType, 7, attrs{"device": 7.0, "virtual_machine": nil}},
		{"vm", attrs{"virtual_machine": "web"}, attrs{"parent_object_type": vmType, "parent_object_id": unknownValue}, vmType, 7, attrs{"device": nil, "virtual_machine": 7.0}},
		{"parent device", attrs{"parent_object_type": deviceType, "parent_object_id": int64(5)}, attrs{"device": "5"}, deviceType, 5, attrs{"device": 5.0, "virtual_machine": nil}},
		{"parent vm", attrs{"parent_object_type": vmType, "parent_object_id": int64(5)}, attrs{"virtual_machine": "5"}, vmType, 5, attrs{"device": nil, "virtual_machine": 5.0}},
		{"parent fhrp", attrs{"parent_object_type": fhrpType, "parent_object_id": int64(5)}, nil, fhrpType, 5, nil},
	} {
		for _, version := range []string{"4.2.9", "4.3.0", "4.7.8"} {
			t.Run(tc.name+"/"+version, func(t *testing.T) {
				fake := &scriptedNetBox{version: version, response: []byte(fmt.Sprintf(
					`{"id":1,"url":"","display":"https","name":"https","protocol":{"value":"tcp","label":"TCP"},"ports":[443],"parent_object_type":%q,"parent_object_id":%v,"parent":{"id":%v,"name":"web"}}`,
					tc.type_, tc.id, tc.id))}
				p := startProvider(t, fake, "netbox_service")
				config := with(base, tc.config)
				old := version == "4.2.9"
				planned, errs := p.plan(nil, config)
				if old && tc.old == nil {
					if !strings.Contains(errs, "Requires NetBox 4.3 or later") {
						t.Errorf("plan error = %q", errs)
					}
					// The type may only become known during apply.
					planned, errs = p.plan(nil, with(config, attrs{"parent_object_type": unknownValue}))
					if errs != "" {
						t.Fatal(errs)
					}
					if _, errs = p.apply(nil, config, with(planned, tc.config)); !strings.Contains(errs, "Requires NetBox 4.3 or later") {
						t.Errorf("apply error = %q", errs)
					}
					if fake.sent != nil {
						t.Errorf("sent %v", fake.sent)
					}
					return
				}
				if errs != "" {
					t.Fatal(errs)
				}
				wantAttributes(t, "planned", planned, tc.planned)

				state, errs := p.apply(nil, config, planned)
				if errs != "" {
					t.Fatal(errs)
				}
				checkSent := func() {
					t.Helper()
					want := attrs{"parent_object_type": tc.type_, "parent_object_id": tc.id}
					if old {
						want = tc.old
					}
					wantAttributes(t, "sent", fake.sent, want)
					for _, field := range []string{"device", "virtual_machine"} {
						if _, sent := fake.sent[field]; sent != old {
							t.Errorf("%s sent = %v to NetBox %s", field, sent, version)
						}
					}
				}
				checkSent()
				for name, value := range planned {
					if value != unknownValue && !reflect.DeepEqual(state[name], value) {
						t.Errorf("%s: planned %v, got %v", name, value, state[name])
					}
				}

				renamed := with(config, attrs{"name": "renamed"})
				planned, errs = p.plan(state, renamed)
				if errs != "" {
					t.Fatal(errs)
				}
				wantAttributes(t, "planned update", planned, attrs{"parent_object_type": tc.type_, "parent_object_id": int64(tc.id),
					"device": state["device"], "virtual_machine": state["virtual_machine"]})
				if _, errs = p.apply(state, renamed, planned); errs != "" {
					t.Fatal(errs)
				}
				checkSent()
			})
		}
	}
}

// With two forms still unknown, nothing about the parent can be planned.
func TestServiceParentUnknown(t *testing.T) {
	p := startProvider(t, &scriptedNetBox{version: "4.7.8"}, "netbox_service")
	base := attrs{"name": "https", "protocol": "tcp", "ports": []any{int64(443)}}
	for name, tc := range map[string]struct{ config, want attrs }{
		"either alias":   {attrs{"device": unknownValue, "virtual_machine": unknownValue}, attrs{"parent_object_type": unknownValue, "parent_object_id": unknownValue}},
		"one alias":      {attrs{"device": unknownValue}, attrs{"virtual_machine": nil, "parent_object_type": "dcim.device", "parent_object_id": unknownValue}},
		"parent type":    {attrs{"parent_object_type": unknownValue, "parent_object_id": int64(1)}, attrs{"device": unknownValue, "virtual_machine": unknownValue}},
		"parent ID only": {attrs{"parent_object_type": "dcim.device", "parent_object_id": unknownValue}, attrs{"device": unknownValue, "virtual_machine": nil}},
	} {
		planned, errs := p.plan(nil, with(base, tc.config))
		if errs != "" {
			t.Errorf("%s: %s", name, errs)
		}
		wantAttributes(t, name, planned, tc.want)
	}
}

func TestRecordedContacts(t *testing.T) {
	for _, series := range recordedIn(t, "contact", 4) {
		t.Run(series, func(t *testing.T) {
			recorded := load(t, series, "contact")
			var contact netbox.Contact
			if err := json.Unmarshal(recorded, &contact); err != nil {
				t.Fatal(err)
			}
			if got := contact.GetTitle(); got != contactTitle {
				t.Errorf("title = %q", got)
			}
			groups := utils.ContactGroupsFromAPI(&contact)
			if len(groups) != 1 || groups[0].ID == 0 || groups[0].Slug == "" || groups[0].Name == "" {
				t.Fatalf("groups = %+v, want one", groups)
			}
			p := startProvider(t, &scriptedNetBox{version: series + ".0", response: recorded}, "netbox_contact")
			imported := p.read(attrs{"id": fmt.Sprint(contact.GetId())})
			id := fmt.Sprint(groups[0].ID)
			wantAttributes(t, "imported", imported, attrs{"group": id, "groups": []any{id}, "title": contactTitle})

			data, errs := p.readData(attrs{"id": fmt.Sprint(contact.GetId())})
			if errs != "" {
				t.Fatal(errs)
			}
			wantAttributes(t, "data source", data, attrs{"group": groups[0].Name, "groups": []any{id}, "title": contactTitle})

			base := with(imported, attrs{"group": nil, "groups": nil})
			for _, written := range []string{id, groups[0].Slug, groups[0].Name} {
				// A state written by provider 0.1 has only group.
				oldState := with(base, attrs{"group": written})
				oldConfig := with(oldState, attrs{"id": nil})
				if planned, errs := p.plan(oldState, oldConfig); errs != "" || !reflect.DeepEqual(planned, oldState) {
					t.Errorf("group = %q: the 0.1 state changes without a refresh: %v %s", written, planned, errs)
				}
				refreshed := p.read(oldState)
				wantAttributes(t, "refreshed", refreshed, attrs{"group": written, "groups": []any{written}})
				for form, config := range map[string]attrs{
					"old": oldConfig,
					"new": with(base, attrs{"id": nil, "groups": []any{written}}),
				} {
					if planned, errs := p.plan(refreshed, config); errs != "" || !reflect.DeepEqual(planned, refreshed) {
						t.Errorf("group = %q: the %s form changes the refreshed state: %v %s", written, form, planned, errs)
					}
				}
			}

			planned, errs := p.plan(imported, with(base, attrs{"id": nil}))
			if errs != "" || planned["group"] != nil || planned["groups"] != nil {
				t.Errorf("removing the group is not planned: %v %s", planned, errs)
			}
		})
	}

	for _, series := range recordedIn(t, "contact_two_groups", 3) {
		t.Run(series+"/two groups", func(t *testing.T) {
			recorded := load(t, series, "contact_two_groups")
			var contact netbox.Contact
			if err := json.Unmarshal(recorded, &contact); err != nil {
				t.Fatal(err)
			}
			p := startProvider(t, &scriptedNetBox{version: series + ".0", response: recorded}, "netbox_contact")
			slug := contact.GetGroups()[0].GetSlug()
			// The contact joined a second group while the config names one.
			state := p.read(attrs{"id": fmt.Sprint(contact.GetId()), "group": slug})
			if groups, _ := state["groups"].([]any); len(groups) != 2 || state["group"] != nil {
				t.Fatalf("state = %v, want two groups and no group", state)
			}
			planned, errs := p.plan(state, with(state, attrs{"id": nil, "groups": nil, "group": slug}))
			if errs != "" {
				t.Fatal(errs)
			}
			wantAttributes(t, "planned", planned, attrs{"group": slug, "groups": []any{slug}})
		})
	}
}

func TestContactRequests(t *testing.T) {
	const one, two = `{"id":1,"url":"","display":"one","name":"One","slug":"one"}`, `{"id":2,"url":"","display":"two","name":"Two","slug":"two"}`
	for _, tc := range []struct {
		name     string
		config   attrs
		planned  attrs
		response string
		sent     []any
		old      any // group sent before 4.3
		tooMany  bool
	}{
		{"none", attrs{}, attrs{"group": nil, "groups": nil}, "", []any{}, nil, false},
		{"empty", attrs{"groups": []any{}}, attrs{"group": nil}, "", []any{}, nil, false},
		{"group", attrs{"group": "one"}, attrs{"groups": []any{"one"}}, one, []any{1.0}, 1.0, false},
		{"groups", attrs{"groups": []any{"one"}}, attrs{"group": "one"}, one, []any{1.0}, 1.0, false},
		{"two groups", attrs{"groups": []any{"one", "two"}}, attrs{"group": nil}, one + "," + two, []any{1.0, 2.0}, nil, true},
	} {
		for _, version := range []string{"4.2.9", "4.3.0", "4.7.8"} {
			t.Run(tc.name+"/"+version, func(t *testing.T) {
				old := version == "4.2.9"
				groups := `"groups":[` + tc.response + `]`
				if old {
					groups = `"group":` + tc.response
					if tc.response == "" {
						groups += "null"
					}
				}
				fake := &scriptedNetBox{version: version, response: []byte(`{"id":1,"url":"","display":"x","name":"x",` + groups + `}`)}
				p := startProvider(t, fake, "netbox_contact")
				config := with(attrs{"name": "x"}, tc.config)
				planned, errs := p.plan(nil, config)
				if old && tc.tooMany {
					if !strings.Contains(errs, "Requires NetBox 4.3 or later") {
						t.Errorf("plan error = %q", errs)
					}
					// The groups may only become known during apply.
					planned, errs = p.plan(nil, with(config, attrs{"groups": []any{"one", unknownValue}}))
					if errs != "" {
						t.Fatal(errs)
					}
					if _, errs = p.apply(nil, config, with(planned, tc.config)); !strings.Contains(errs, "Requires NetBox 4.3 or later") {
						t.Errorf("apply error = %q", errs)
					}
					if fake.sent != nil {
						t.Errorf("sent %v", fake.sent)
					}
					return
				}
				if errs != "" {
					t.Fatal(errs)
				}
				wantAttributes(t, "planned", planned, tc.planned)
				state, errs := p.apply(nil, config, planned)
				if errs != "" {
					t.Fatal(errs)
				}
				wantAttributes(t, "state", state, with(tc.planned, tc.config))

				checkSent := func() {
					t.Helper()
					field, other, want := "groups", "group", any(tc.sent)
					if old {
						field, other, want = "group", "groups", tc.old
					}
					got, sent := fake.sent[field]
					if !sent || !reflect.DeepEqual(got, want) {
						t.Errorf("%s = %v (sent: %v), want %v", field, got, sent, want)
					}
					if _, sent := fake.sent[other]; sent {
						t.Errorf("%s sent to NetBox %s", other, version)
					}
				}
				checkSent()

				titled := with(config, attrs{"title": contactTitle})
				planned, errs = p.plan(state, titled)
				if errs != "" {
					t.Fatal(errs)
				}
				wantAttributes(t, "planned update", planned, with(tc.planned, tc.config))
				fake.response = []byte(strings.Replace(string(fake.response), `"name"`, `"title":"Engineer","name"`, 1))
				state, errs = p.apply(state, titled, planned)
				if errs != "" {
					t.Fatal(errs)
				}
				checkSent()
				if fake.sent["title"] != contactTitle {
					t.Errorf("title sent = %v", fake.sent["title"])
				}

				// Removing the title sends an empty one: NetBox keeps a field
				// that a request leaves out.
				planned, errs = p.plan(state, config)
				if errs != "" {
					t.Fatal(errs)
				}
				fake.response = []byte(strings.Replace(string(fake.response), contactTitle, "", 1))
				state, errs = p.apply(state, config, planned)
				if errs != "" {
					t.Fatal(errs)
				}
				if title, sent := fake.sent["title"]; !sent || title != "" {
					t.Errorf("removed title sent = %v (sent: %v), want an empty string", title, sent)
				}
				wantAttributes(t, "title removed", state, attrs{"title": nil})
			})
		}
	}
}

func TestContactGroupsUnknown(t *testing.T) {
	p := startProvider(t, &scriptedNetBox{version: "4.7.8"}, "netbox_contact")
	for name, tc := range map[string]struct{ config, want attrs }{
		"group":   {attrs{"group": unknownValue}, attrs{"groups": unknownValue}},
		"groups":  {attrs{"groups": unknownValue}, attrs{"group": unknownValue}},
		"element": {attrs{"groups": []any{unknownValue}}, attrs{"group": unknownValue}},
		"both":    {attrs{"group": unknownValue, "groups": unknownValue}, attrs{"group": unknownValue, "groups": unknownValue}},
	} {
		planned, errs := p.plan(nil, with(attrs{"name": "x"}, tc.config))
		if errs != "" {
			t.Errorf("%s: %s", name, errs)
		}
		wantAttributes(t, name, planned, tc.want)
	}
}
