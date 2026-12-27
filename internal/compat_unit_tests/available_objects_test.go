package compat_unit_tests

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bab3l/terraform-provider-netbox/internal/resources"
	"github.com/hashicorp/terraform-plugin-framework/resource"
)

// NetBox picks the value, so the request to allocate must not mention it, and
// must have everything else in one request.
func TestAvailableObjectRequests(t *testing.T) {
	tests := map[string]struct {
		config   attributes
		objects  map[string]string
		path     string
		response string
		want     string
		state    attributes
	}{
		"netbox_available_ip_address": {
			config:   attributes{"prefix_id": 3, "status": "reserved", "description": "x", "dns_name": "a.example.com"},
			path:     "/api/ipam/prefixes/3/available-ips/",
			response: `{"id": 9, "url": "", "display": "", "address": "10.0.0.1/24", "vrf": {"id": 4, "url": "", "display": "", "name": "v"}, "status": {"value": "reserved", "label": ""}, "description": "x", "dns_name": "a.example.com", "nat_outside": []}`,
			want:     `{"status": "reserved", "description": "x", "dns_name": "a.example.com"}`,
			state:    attributes{"id": "9", "address": "10.0.0.1/24", "vrf": "4", "prefix_id": 3, "ip_range_id": nil},
		},
		"netbox_available_prefix": {
			config:   attributes{"parent_prefix_id": 3, "prefix_length": 28, "status": "active", "is_pool": true, "mark_utilized": false},
			path:     "/api/ipam/prefixes/3/available-prefixes/",
			response: `{"id": 9, "url": "", "display": "", "prefix": "10.0.0.16/28", "status": {"value": "active", "label": ""}, "is_pool": true, "mark_utilized": false, "family": {"value": 4, "label": "IPv4"}, "children": 0, "_depth": 0}`,
			want: `{"prefix_length": 28, "status": "active", "is_pool": true, "mark_utilized": false, "description": "", "comments": "",
				"tenant": null, "vlan": null, "role": null, "scope_type": null, "scope_id": null}`,
			state: attributes{"id": "9", "prefix": "10.0.0.16/28", "vrf": nil, "prefix_length": 28},
		},
		"netbox_available_vlan": {
			config:   attributes{"group": "3", "name": "a", "status": "active"},
			objects:  map[string]string{"/api/ipam/vlan-groups/3/": `{"id": 3, "url": "", "display": "", "name": "g", "slug": "g"}`},
			path:     "/api/ipam/vlan-groups/3/available-vlans/",
			response: `{"id": 9, "url": "", "display": "", "vid": 12, "name": "a", "group": {"id": 3, "url": "", "display": "", "name": "g", "slug": "g"}, "status": {"value": "active", "label": ""}}`,
			want:     `{"name": "a", "status": "active", "description": "", "comments": "", "site": null, "tenant": null, "role": null}`,
			state:    attributes{"id": "9", "vid": 12, "group": "3"},
		},
	}
	for typeName, tc := range tests {
		t.Run(typeName, func(t *testing.T) {
			var sent []map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.URL.Path == statusPath:
					_, _ = io.WriteString(w, `{"netbox-version": "4.7.8"}`)
				case r.URL.Path == tc.path && r.Method == http.MethodPost && sent == nil:
					if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
						t.Error(err)
					}
					w.WriteHeader(http.StatusCreated)
					_, _ = io.WriteString(w, "["+tc.response+"]")
				case tc.objects[r.URL.Path] != "":
					_, _ = io.WriteString(w, tc.objects[r.URL.Path])
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer server.Close()
			tf := newTerraform(t, typeName, server.URL)
			state, text := tf.apply(tc.config, nil, tf.plan(tc.config, nil))
			if text != "" {
				t.Fatal(text)
			}
			var want map[string]any
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatal(err)
			}
			if len(sent) != 1 || !reflect.DeepEqual(sent[0], want) {
				t.Errorf("sent %v, want [%v]", sent, want)
			}
			tf.expect("state", state, tc.state)
		})
	}
}

// After a failure that doesn't say whether NetBox allocated something, the
// provider must not send the request again, and must say what to check.
func TestAvailableObjectFailures(t *testing.T) {
	const unclear = "The allocation may have succeeded"
	for name, tc := range map[string]struct {
		answer    http.HandlerFunc
		want      string
		wantClear bool
	}{
		"connection lost": {func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }, unclear, false},
		"gateway timeout": {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusGatewayTimeout) }, unclear, false},
		"unreadable": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "[{")
		}, unclear, false},
		"empty": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			_, _ = io.WriteString(w, "[]")
		}, unclear, false},
		"refused": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `[{"status": ["wrong"]}]`)
		}, "wrong", true},
		"full": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"detail": "Insufficient resources are available to satisfy the request"}`)
		}, "Prefix 3 has no free IP address left", true},
	} {
		t.Run(name, func(t *testing.T) {
			var requests atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path == statusPath {
					_, _ = io.WriteString(w, `{"netbox-version": "4.7.8"}`)
					return
				}
				requests.Add(1)
				tc.answer(w, r)
			}))
			defer server.Close()
			tf := newTerraform(t, "netbox_available_ip_address", server.URL)
			config := attributes{"prefix_id": 3, "status": "active"}
			_, text := tf.apply(config, nil, tf.plan(config, nil))
			if !strings.Contains(text, tc.want) || tc.wantClear == strings.Contains(text, unclear) {
				t.Errorf("error: %s", text)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("%d requests, want 1", n)
			}
		})
	}
}

// allocatedResource passes on only the interfaces that these resources
// implement now. If one of them gets another, it has to as well.
func TestAvailableObjectInterfaces(t *testing.T) {
	for _, r := range []resource.Resource{resources.NewIPAddressResource(), resources.NewPrefixResource(), resources.NewVLANResource()} {
		var resp resource.MetadataResponse
		r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "netbox"}, &resp)
		_, validates := r.(resource.ResourceWithValidateConfig)
		_, validators := r.(resource.ResourceWithConfigValidators)
		_, upgrades := r.(resource.ResourceWithUpgradeState)
		_, moves := r.(resource.ResourceWithMoveState)
		if validates || validators || upgrades || moves {
			t.Errorf("%s implements an interface that allocatedResource ignores", resp.TypeName)
		}
	}
}
