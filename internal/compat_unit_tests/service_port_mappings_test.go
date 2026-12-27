package compat_unit_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// NetBox 4.7 replaced protocol and ports of services and service templates with
// port_mappings. These tests run both resources against a fake NetBox that
// stores ports the way each release does.

// portsServer is a NetBox with one service or service template.
type portsServer struct {
	*httptest.Server
	version  string
	mappings []string // since 4.7
	protocol string   // before 4.7
	ports    []int
	sent     map[string]any
}

func (s *portsServer) hasMappings() bool {
	return s.version == "" || strings.HasPrefix(s.version, "4.7")
}

func (s *portsServer) object() map[string]any {
	object := map[string]any{"id": 1, "url": "", "display": "x", "name": s.sent["name"], "parent_object_type": "dcim.device", "parent_object_id": 1, "parent": map[string]any{"id": 1, "name": "d"}}
	protocol, ports := s.protocol, s.ports
	if s.hasMappings() {
		object["port_mappings"] = s.mappings
		protocol, ports = "", []int{}
		for i, mapping := range s.mappings {
			var port int
			p, text, _ := strings.Cut(mapping, "/")
			_, _ = fmt.Sscan(text, &port)
			if i > 0 && p != protocol {
				object["protocol"], object["ports"] = nil, nil
				return object
			}
			protocol, ports = p, append(ports, port)
		}
		slices.Sort(ports)
	}
	object["protocol"] = map[string]any{"value": protocol, "label": strings.ToUpper(protocol)}
	object["ports"] = ports
	return object
}

// store returns an error message if NetBox would.
func (s *portsServer) store(body map[string]any) string {
	s.sent = body
	var ports []int
	list, _ := body["ports"].([]any)
	for _, port := range list {
		ports = append(ports, int(port.(float64)))
	}
	protocol, _ := body["protocol"].(string)
	if !s.hasMappings() {
		if protocol == "" || list == nil {
			return "protocol and ports are required"
		}
		s.protocol, s.ports = protocol, ports
		return ""
	}
	var fromPorts, mappings []string
	for _, port := range ports {
		fromPorts = append(fromPorts, fmt.Sprintf("%s/%d", protocol, port))
	}
	list, _ = body["port_mappings"].([]any)
	for _, mapping := range list {
		mappings = append(mappings, mapping.(string))
	}
	if mappings == nil {
		mappings = fromPorts
	} else if fromPorts != nil && !reflect.DeepEqual(slices.Sorted(slices.Values(mappings)), slices.Sorted(slices.Values(fromPorts))) {
		return "Specify either 'port_mappings' or the deprecated 'protocol'/'ports' fields, not both."
	}
	seen := map[string]bool{}
	for _, mapping := range mappings {
		if seen[mapping] {
			return "Duplicate port mapping: " + mapping
		}
		seen[mapping] = true
	}
	if len(mappings) == 0 {
		return "At least one port mapping is required."
	}
	s.mappings = mappings
	return ""
}

func newPortsServer(t *testing.T, version string) *portsServer {
	t.Helper()
	s := &portsServer{version: version}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == statusPath {
			_ = json.NewEncoder(w).Encode(map[string]any{"netbox-version": s.version})
			return
		}
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			body := map[string]any{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if problem := s.store(body); problem != "" {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"__all__": []string{problem}})
				return
			}
			if r.Method == http.MethodPost {
				w.WriteHeader(http.StatusCreated)
			}
		}
		_ = json.NewEncoder(w).Encode(s.object())
	}))
	t.Cleanup(s.Close)
	return s
}

// forServices runs a test for both resources on releases before and after the
// change. config adds what the resource requires.
func forServices(t *testing.T, test func(t *testing.T, tf *terraform, server *portsServer, config func(attributes) attributes)) {
	t.Helper()
	for typeName, required := range map[string]attributes{
		"netbox_service":          {"name": "x", "parent_object_type": "dcim.device", "parent_object_id": 1},
		"netbox_service_template": {"name": "x"},
	} {
		for _, version := range []string{"4.2.9", "4.6.10", "4.7.8"} {
			t.Run(typeName+"/"+version, func(t *testing.T) {
				server := newPortsServer(t, version)
				test(t, newTerraform(t, typeName, server.URL), server, func(ports attributes) attributes {
					config := maps.Clone(required)
					maps.Copy(config, ports)
					return config
				})
			})
		}
	}
}

func (tf *terraform) ports(ports ...int) any {
	elements := make([]tftypes.Value, len(ports))
	for i, port := range ports {
		elements[i] = tftypes.NewValue(tftypes.Number, port)
	}
	return elements
}

func (tf *terraform) mappings(mappings ...string) any {
	elements := make([]tftypes.Value, len(mappings))
	for i, mapping := range mappings {
		elements[i] = tftypes.NewValue(tftypes.String, mapping)
	}
	return elements
}

// planError returns the error of a plan to create the resource.
func (tf *terraform) planError(config attributes) string {
	tf.t.Helper()
	encoded := tf.encode(tf.schema, tf.value(tf.schema, config))
	resp, err := tf.server.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName: tf.typeName, Config: encoded, PriorState: tf.encode(tf.schema, nil), ProposedNewState: encoded,
	})
	if err != nil {
		tf.t.Fatal(err)
	}
	return errorText(resp.Diagnostics)
}

func TestServicePortForms(t *testing.T) {
	forServices(t, func(t *testing.T, tf *terraform, server *portsServer, config func(attributes) attributes) {
		old := config(attributes{"protocol": "tcp", "ports": tf.ports(443, 80)})
		both := attributes{"protocol": "tcp", "ports": tf.ports(443, 80), "port_mappings": tf.mappings("tcp/80", "tcp/443")}

		planned := tf.plan(old, nil)
		tf.expect("plan", planned, both)
		state, text := tf.apply(old, nil, planned)
		if text != "" {
			t.Fatal(text)
		}
		tf.expect("state", state, both)
		// NetBox 4.7 sorts the ports. The state keeps their order.
		state = tf.refresh(state)
		tf.expect("refreshed", state, both)
		tf.expectNoChanges(state, tf.plan(old, state))

		// Moving to the new form changes nothing.
		config1 := config(attributes{"port_mappings": tf.mappings("tcp/443", "tcp/80")})
		tf.expectNoChanges(state, tf.plan(config1, state))

		// The state of provider 0.2.0 has no port mappings. Without a refresh that
		// is no change either.
		before := maps.Clone(state)
		before["port_mappings"] = tf.value(tf.schema, nil)["port_mappings"]
		tf.expectNoChanges(before, tf.plan(old, before))
		renamed := maps.Clone(old)
		renamed["name"] = "x2"
		updated, text := tf.apply(renamed, before, tf.plan(renamed, before))
		if text != "" {
			t.Fatal(text)
		}
		tf.expect("updated", updated, both)

		// New ports in the new form, and back.
		config2 := config(attributes{"port_mappings": tf.mappings("udp/53")})
		planned = tf.plan(config2, state)
		tf.expect("plan", planned, attributes{"protocol": "udp", "ports": tf.ports(53)})
		state, text = tf.apply(config2, state, planned)
		if text != "" {
			t.Fatal(text)
		}
		if server.sent["protocol"] != "udp" {
			t.Errorf("sent %v", server.sent)
		}
		state, text = tf.apply(old, state, tf.plan(old, state))
		if text != "" {
			t.Fatal(text)
		}
		tf.expect("state", state, both)
	})
}

func TestServiceSeveralProtocols(t *testing.T) {
	forServices(t, func(t *testing.T, tf *terraform, server *portsServer, config func(attributes) attributes) {
		dns := config(attributes{"port_mappings": tf.mappings("tcp/53", "udp/53")})
		if !server.hasMappings() {
			const want = "Requires NetBox 4.7 or later"
			if text := tf.planError(dns); !strings.Contains(text, want) {
				t.Errorf("plan error: %s", text)
			}
			// The mappings may be known only when the plan is applied.
			planned := tf.plan(config(attributes{"port_mappings": unknown}), nil)
			planned["port_mappings"] = tf.value(tf.schema, dns)["port_mappings"]
			if _, text := tf.apply(dns, nil, planned); !strings.Contains(text, want) {
				t.Errorf("apply error: %s", text)
			}
			if server.sent != nil {
				t.Errorf("sent %v", server.sent)
			}
			return
		}
		planned := tf.plan(dns, nil)
		tf.expect("plan", planned, attributes{"protocol": nil, "ports": nil})
		state, text := tf.apply(dns, nil, planned)
		if text != "" {
			t.Fatal(text)
		}
		for _, field := range []string{"protocol", "ports"} {
			if value, ok := server.sent[field]; ok {
				t.Errorf("sent %s = %v", field, value)
			}
		}
		tf.expectNoChanges(state, tf.plan(dns, state))

		// Somebody added a protocol outside Terraform to a service in the old form.
		old := config(attributes{"protocol": "tcp", "ports": tf.ports(53)})
		planned = tf.plan(old, state)
		tf.expect("plan", planned, attributes{"protocol": "tcp", "ports": tf.ports(53), "port_mappings": tf.mappings("tcp/53")})
		if state, text = tf.apply(old, state, planned); text != "" {
			t.Fatal(text)
		}
		tf.expect("state", state, attributes{"port_mappings": tf.mappings("tcp/53")})
	})
}

// NetBox before 4.7 stores a port twice and no ports at all.
func TestServiceOddPorts(t *testing.T) {
	forServices(t, func(t *testing.T, tf *terraform, server *portsServer, config func(attributes) attributes) {
		for want, tc := range map[string]struct {
			ports    []int
			mappings []string
		}{
			"Duplicate port mapping: tcp/80":         {[]int{80, 80}, []string{"tcp/80"}},
			"At least one port mapping is required.": {[]int{}, []string{}},
		} {
			odd := config(attributes{"protocol": "tcp", "ports": tf.ports(tc.ports...)})
			state, text := tf.apply(odd, nil, tf.plan(odd, nil))
			if server.hasMappings() {
				if !strings.Contains(text, want) {
					t.Errorf("error %q, want %q", text, want)
				}
				continue
			}
			if text != "" {
				t.Fatal(text)
			}
			tf.expect("state", state, attributes{"ports": tf.ports(tc.ports...), "port_mappings": tf.mappings(tc.mappings...)})
			state = tf.refresh(state)
			tf.expectNoChanges(state, tf.plan(odd, state))
		}
	})
}

// A template's protocol is optional.
func TestServiceTemplateDefaultProtocol(t *testing.T) {
	for _, version := range []string{"4.2.9", "4.7.8"} {
		server := newPortsServer(t, version)
		tf := newTerraform(t, "netbox_service_template", server.URL)
		config := attributes{"name": "x", "ports": tf.ports(80)}
		planned := tf.plan(config, nil)
		tf.expect("plan", planned, attributes{"protocol": "tcp", "port_mappings": tf.mappings("tcp/80")})
		if _, text := tf.apply(config, nil, planned); text != "" {
			t.Error(text)
		}
	}
}

func TestServicePortValidation(t *testing.T) {
	server := newPortsServer(t, "4.7.8")
	for _, typeName := range []string{"netbox_service", "netbox_service_template"} {
		tf := newTerraform(t, typeName, server.URL)
		for name, tc := range map[string]struct {
			config  attributes
			problem string
		}{
			"no ports":         {attributes{}, "No attribute specified when one (and only one) of"},
			"both forms":       {attributes{"protocol": "tcp", "ports": tf.ports(80), "port_mappings": tf.mappings("tcp/80")}, "cannot be specified when"},
			"with a protocol":  {attributes{"protocol": "tcp", "port_mappings": tf.mappings("tcp/80")}, "cannot be specified when"},
			"none":             {attributes{"port_mappings": tf.mappings()}, "at least 1"},
			"unknown protocol": {attributes{"port_mappings": tf.mappings("icmp/1")}, "Invalid Port Mapping"},
			"upper case":       {attributes{"port_mappings": tf.mappings("TCP/80")}, "Invalid Port Mapping"},
			"leading zero":     {attributes{"port_mappings": tf.mappings("tcp/080")}, "Invalid Port Mapping"},
			"port too high":    {attributes{"port_mappings": tf.mappings("tcp/65536")}, "Invalid Port Mapping"},
			"no port":          {attributes{"port_mappings": tf.mappings("tcp")}, "Invalid Port Mapping"},
			"range":            {attributes{"port_mappings": tf.mappings("tcp/80-90")}, "Invalid Port Mapping"},
			"valid":            {attributes{"port_mappings": tf.mappings("tcp/1", "udp/65535", "sctp/80")}, ""},
			"unknown":          {attributes{"port_mappings": unknown}, ""},
		} {
			tc.config["name"] = "x"
			if typeName == "netbox_service" {
				tc.config["parent_object_type"], tc.config["parent_object_id"] = "dcim.device", 1
			}
			text := tf.validate(tc.config)
			if tc.problem == "" && text != "" || !strings.Contains(text, tc.problem) {
				t.Errorf("%s, %s: %q, want %q", typeName, name, text, tc.problem)
			}
		}
		if typeName == "netbox_service" {
			if text := tf.validate(attributes{"name": "x", "parent_object_type": "dcim.device", "parent_object_id": 1, "ports": tf.ports(80)}); !strings.Contains(text, "protocol") {
				t.Errorf("a service without a protocol: %q", text)
			}
		}
	}
}
