package compat_unit_tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// NetBox 4.2 replaced site and provider_network on circuit terminations with
// termination_type and termination_id, and circuit on circuit group assignments
// with member_type and member_id. The provider keeps the old attributes as
// deprecated aliases. These tests check both forms against recorded responses.

const circuitTermination = "netbox_circuit_termination"

// referenceCase is a recorded object and what its reference should read as.
type referenceCase struct {
	fixture    string
	resource   string
	endpoint   string
	typeAttr   string
	idAttr     string
	objectType string
	// alias is the deprecated attribute for this type of object, if any, and
	// aliasEndpoint and aliasName are how the provider looks its value up.
	alias         string
	aliasEndpoint string
	aliasName     string
	otherAliases  []string
}

var referenceCases = []referenceCase{
	{
		fixture: "circuit_termination_site", resource: circuitTermination,
		endpoint: "/api/circuits/circuit-terminations/", typeAttr: "termination_type", idAttr: "termination_id",
		objectType: "dcim.site", alias: "site", aliasEndpoint: "/api/dcim/sites/", aliasName: "name",
		otherAliases: []string{"provider_network"},
	},
	{
		fixture: "circuit_termination_provider_network", resource: circuitTermination,
		endpoint: "/api/circuits/circuit-terminations/", typeAttr: "termination_type", idAttr: "termination_id",
		objectType: "circuits.providernetwork", alias: "provider_network", aliasEndpoint: "/api/circuits/provider-networks/", aliasName: "name",
		otherAliases: []string{"site"},
	},
	{
		fixture: "circuit_termination_region", resource: circuitTermination,
		endpoint: "/api/circuits/circuit-terminations/", typeAttr: "termination_type", idAttr: "termination_id",
		objectType: "dcim.region", otherAliases: []string{"site", "provider_network"},
	},
	{
		fixture: "circuit_group_assignment_circuit", resource: "netbox_circuit_group_assignment",
		endpoint: "/api/circuits/circuit-group-assignments/", typeAttr: "member_type", idAttr: "member_id",
		objectType: "circuits.circuit", alias: "circuit_id", aliasEndpoint: "/api/circuits/circuits/", aliasName: "cid",
	},
	{
		fixture: "circuit_group_assignment_virtual_circuit", resource: "netbox_circuit_group_assignment",
		endpoint: "/api/circuits/circuit-group-assignments/", typeAttr: "member_type", idAttr: "member_id",
		objectType: "circuits.virtualcircuit", otherAliases: []string{"circuit_id"},
	},
}

// referenceTest is a referenceCase loaded for one NetBox series.
type referenceTest struct {
	referenceCase
	tf       *terraform
	fake     *fakeNetBox
	id       string
	objectID int64
	name     string
	// base is the configuration without the reference.
	base attributes
}

// config returns the base configuration with some attributes set.
func (r *referenceTest) config(set attributes) attributes {
	result := attributes{}
	for _, values := range []attributes{r.base, set} {
		for name, value := range values {
			result[name] = value
		}
	}
	return result
}

func (r *referenceTest) pair() attributes {
	return r.config(attributes{r.typeAttr: r.objectType, r.idAttr: r.objectID})
}

func (r *referenceTest) aliased(value interface{}) attributes {
	return r.config(attributes{r.alias: value})
}

// state returns a state as provider 0.1 wrote it: without the new attributes.
func (r *referenceTest) state(set attributes) attributes {
	result := r.config(set)
	result["id"] = r.id
	if r.resource == circuitTermination {
		result["mark_connected"] = false
	}
	return result
}

func forEachReference(t *testing.T, test func(t *testing.T, r *referenceTest)) {
	t.Helper()
	recorded := map[string]int{}
	for _, series := range seriesDirs(t) {
		for _, c := range referenceCases {
			if _, err := os.Stat(filepath.Join("testdata", series, c.fixture+".json")); os.IsNotExist(err) {
				continue
			}
			recorded[c.fixture]++
			t.Run(series+"/"+c.fixture, func(t *testing.T) {
				test(t, loadReference(t, c, series))
			})
		}
	}
	for _, c := range referenceCases {
		if recorded[c.fixture] < 2 {
			t.Errorf("%s: recorded for %d NetBox releases, want at least 2", c.fixture, recorded[c.fixture])
		}
	}
}

func loadReference(t *testing.T, c referenceCase, version string) *referenceTest {
	t.Helper()
	series := version
	if version == "4.1" {
		series = "4.2" // any response will do: the provider should send no request
	}
	body := load(t, series, c.fixture)
	var response map[string]interface{}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	r := &referenceTest{referenceCase: c, id: idOf(response)}
	objects := map[string]string{
		c.endpoint:              string(body),
		c.endpoint + r.id + "/": string(body),
	}
	nested := response[strings.TrimSuffix(c.typeAttr, "_type")].(map[string]interface{})
	r.objectID, _ = strconv.ParseInt(idOf(nested), 10, 64)
	if c.alias != "" {
		r.name = nested[c.aliasName].(string)
		addObject(t, objects, c.aliasEndpoint, nested)
	}
	if c.resource == circuitTermination {
		circuit := response["circuit"].(map[string]interface{})
		addObject(t, objects, "/api/circuits/circuits/", circuit)
		r.base = attributes{"circuit": idOf(circuit), "term_side": "A"}
	} else {
		group := response["group"].(map[string]interface{})
		addObject(t, objects, "/api/circuits/circuit-groups/", group)
		r.base = attributes{"group_id": idOf(group), "priority": "primary"}
	}
	r.fake = newFakeNetBox(t, version+".0", objects)
	r.tf = newTerraform(t, c.resource, r.fake.server.URL)
	return r
}

func idOf(object map[string]interface{}) string {
	return fmt.Sprintf("%.0f", object["id"])
}

func addObject(t *testing.T, objects map[string]string, endpoint string, object map[string]interface{}) {
	t.Helper()
	body, err := json.Marshal(object)
	if err != nil {
		t.Fatal(err)
	}
	objects[endpoint] = string(body)
	objects[endpoint+idOf(object)+"/"] = string(body)
}

// Importing fills in both forms, the alias as an ID, and either form then plans
// no changes.
func TestReferenceImport(t *testing.T) {
	forEachReference(t, func(t *testing.T, r *referenceTest) {
		state := r.tf.refresh(r.tf.loadState(attributes{"id": r.id}))
		want := attributes{r.typeAttr: r.objectType, r.idAttr: r.objectID}
		if r.alias != "" {
			want[r.alias] = strconv.FormatInt(r.objectID, 10)
		}
		for _, other := range r.otherAliases {
			want[other] = nil
		}
		r.tf.expect("imported state", state, want)
		r.tf.expectNoChanges(state, r.tf.plan(r.pair(), state))
		if r.alias != "" {
			r.tf.expectNoChanges(state, r.tf.plan(r.aliased(strconv.FormatInt(r.objectID, 10)), state))
		}
	})
}

// A 0.1 configuration and state plan no changes, refreshed or not, and neither
// does switching the refreshed state to the new attributes.
func TestReferenceUpgradeFrom01(t *testing.T) {
	forEachReference(t, func(t *testing.T, r *referenceTest) {
		if r.alias == "" {
			t.Skip("0.1 could not refer to this type of object")
		}
		for _, value := range []string{r.name, strconv.FormatInt(r.objectID, 10)} {
			config := r.aliased(value)
			old := r.tf.loadState(r.state(attributes{r.alias: value}))
			r.tf.expectNoChanges(old, r.tf.plan(config, old))

			refreshed := r.tf.refresh(old)
			r.tf.expect("refreshed state", refreshed, attributes{
				r.typeAttr: r.objectType, r.idAttr: r.objectID, r.alias: value,
			})
			r.tf.expectNoChanges(refreshed, r.tf.plan(config, refreshed))
			r.tf.expectNoChanges(refreshed, r.tf.plan(r.pair(), refreshed))
		}
	})
}

// Creating sends the type and ID, whichever form is configured, and nothing
// that NetBox removed.
func TestReferenceCreate(t *testing.T) {
	forEachReference(t, func(t *testing.T, r *referenceTest) {
		id := strconv.FormatInt(r.objectID, 10)
		type createCase struct {
			config, planned, applied attributes
		}
		pairWant := attributes{r.typeAttr: r.objectType, r.idAttr: r.objectID}
		for _, other := range r.otherAliases {
			pairWant[other] = nil
		}
		if r.alias != "" {
			pairWant[r.alias] = id
		}
		cases := map[string]createCase{"pair": {r.pair(), pairWant, pairWant}}
		if r.alias != "" {
			for form, value := range map[string]string{"alias by ID": id, "alias by name": r.name} {
				planned := attributes{r.typeAttr: r.objectType, r.idAttr: unknown, r.alias: value}
				for _, other := range r.otherAliases {
					planned[other] = nil
				}
				cases[form] = createCase{r.aliased(value), planned, attributes{
					r.typeAttr: r.objectType, r.idAttr: r.objectID, r.alias: value,
				}}
			}
		}
		for form, c := range cases {
			if text := r.tf.validate(c.config); text != "" {
				t.Errorf("%s: %s", form, text)
			}
			planned := r.tf.plan(c.config, nil)
			r.tf.expect(form+" plan", planned, c.planned)
			state, text := r.tf.apply(c.config, nil, planned)
			if text != "" {
				t.Fatalf("%s: %s", form, text)
			}
			r.tf.expect(form+" state", state, c.applied)
			if r.fake.written[r.typeAttr] != r.objectType || r.fake.written[r.idAttr] != float64(r.objectID) {
				t.Errorf("%s: sent %s %v and %s %v", form, r.typeAttr, r.fake.written[r.typeAttr], r.idAttr, r.fake.written[r.idAttr])
			}
			for _, removed := range []string{"site", "provider_network", "circuit_id", "termination", "member"} {
				if value, sent := r.fake.written[removed]; sent {
					t.Errorf("%s: sent %s = %v", form, removed, value)
				}
			}
			r.tf.expectNoChanges(state, r.tf.plan(c.config, state))
		}
	})
}

// Changing something else keeps the reference known where it can't have moved.
func TestReferenceUnrelatedUpdate(t *testing.T) {
	forEachReference(t, func(t *testing.T, r *referenceTest) {
		id := strconv.FormatInt(r.objectID, 10)
		change := func(config attributes) attributes {
			if r.resource == circuitTermination {
				config["port_speed"] = 1000
			} else {
				config["priority"] = nil
			}
			return config
		}
		state := r.tf.refresh(r.tf.loadState(attributes{"id": r.id}))
		planned := r.tf.plan(change(r.pair()), state)
		r.tf.expect("pair plan", planned, attributes{r.typeAttr: r.objectType, r.idAttr: r.objectID})
		if r.alias == "" {
			return
		}
		r.tf.expect("pair plan", planned, attributes{r.alias: id})
		r.tf.expect("alias plan", r.tf.plan(change(r.aliased(id)), state), attributes{
			r.typeAttr: r.objectType, r.idAttr: r.objectID, r.alias: id,
		})
		// By apply time, the name may belong to another object.
		r.tf.expect("alias by name plan", r.tf.plan(change(r.aliased(r.name)), state), attributes{
			r.typeAttr: r.objectType, r.idAttr: unknown, r.alias: r.name,
		})
	})
}

// When the object moves to a type the alias can't express, the plan shows it
// and moves it back.
func TestReferenceDrift(t *testing.T) {
	forEachReference(t, func(t *testing.T, r *referenceTest) {
		if r.alias != "" {
			return // covered by the cases without an alias: their object is where it moved to
		}
		for _, alias := range r.otherAliases {
			old := r.tf.loadState(r.state(attributes{alias: "moved"}))
			state := r.tf.refresh(old)
			r.tf.expect("refreshed state", state, attributes{alias: nil, r.typeAttr: r.objectType, r.idAttr: r.objectID})
			planned := r.tf.plan(r.config(attributes{alias: "moved"}), state)
			r.tf.expect("plan", planned, attributes{alias: "moved", r.idAttr: unknown})
			if planned[r.typeAttr].Equal(state[r.typeAttr]) {
				t.Errorf("the plan keeps %s %s", r.typeAttr, state[r.typeAttr])
			}
		}
	})
}

// References to objects created in the same apply.
func TestReferenceUnknown(t *testing.T) {
	r := loadReference(t, referenceCases[0], "4.7")
	for name, c := range map[string]struct{ config, planned attributes }{
		"pair with unknown ID": {
			attributes{"termination_type": "dcim.site", "termination_id": unknown},
			attributes{"termination_type": "dcim.site", "termination_id": unknown, "site": unknown, "provider_network": nil},
		},
		"pair with unknown type": {
			attributes{"termination_type": unknown, "termination_id": 1},
			attributes{"termination_type": unknown, "termination_id": 1, "site": unknown, "provider_network": unknown},
		},
		"unknown alias": {
			attributes{"site": unknown},
			attributes{"termination_type": "dcim.site", "termination_id": unknown, "site": unknown, "provider_network": nil},
		},
		"either alias": {
			attributes{"site": unknown, "provider_network": unknown},
			attributes{"termination_type": unknown, "termination_id": unknown, "site": unknown, "provider_network": unknown},
		},
		"alias or pair": {
			attributes{"termination_type": unknown, "termination_id": unknown, "site": unknown},
			attributes{"termination_type": unknown, "termination_id": unknown, "site": unknown, "provider_network": unknown},
		},
	} {
		t.Run(name, func(t *testing.T) {
			config := r.config(c.config)
			if text := r.tf.validate(config); text != "" {
				t.Errorf("unexpected error: %s", text)
			}
			r.tf.expect("plan", r.tf.plan(config, nil), c.planned)
		})
	}
}

func TestReferenceValidation(t *testing.T) {
	termination := loadReference(t, referenceCases[0], "4.7")
	assignment := loadReference(t, referenceCases[3], "4.7")
	for name, c := range map[string]struct {
		r    *referenceTest
		set  attributes
		want string
	}{
		"no target":          {termination, nil, "Exactly one of these attributes must be configured"},
		"both aliases":       {termination, attributes{"site": "1", "provider_network": "1"}, "Exactly one of these attributes must be configured"},
		"alias and pair":     {termination, attributes{"site": "1", "termination_type": "dcim.site", "termination_id": 1}, "Exactly one of these attributes must be configured"},
		"alias and ID":       {termination, attributes{"site": "1", "termination_id": 1}, "must be configured together"},
		"type without ID":    {termination, attributes{"termination_type": "dcim.site"}, "must be configured together"},
		"unsupported type":   {termination, attributes{"termination_type": "dcim.rack", "termination_id": 1}, "value must be one of"},
		"no member":          {assignment, nil, "Exactly one of these attributes must be configured"},
		"circuit and member": {assignment, attributes{"circuit_id": "1", "member_type": "circuits.circuit", "member_id": 1}, "Exactly one of these attributes must be configured"},
		"unsupported member": {assignment, attributes{"member_type": "circuits.provider", "member_id": 1}, "value must be one of"},
	} {
		t.Run(name, func(t *testing.T) {
			if text := c.r.tf.validate(c.r.config(c.set)); !strings.Contains(text, c.want) {
				t.Errorf("error %q, want one containing %q", text, c.want)
			}
		})
	}
}

// NetBox 4.1 has neither pair, and this release of the provider no longer
// speaks its API.
func TestReferenceRequiresNetBox42(t *testing.T) {
	for _, c := range referenceCases {
		t.Run(c.fixture, func(t *testing.T) {
			r := loadReference(t, c, "4.1")
			configs := []attributes{r.pair()}
			if r.alias != "" {
				configs = append(configs, r.aliased(r.name))
			}
			for _, config := range configs {
				_, text := r.tf.apply(config, nil, r.tf.plan(config, nil))
				if !strings.Contains(text, "Requires NetBox 4.2 or later") {
					t.Errorf("error %q, want the version requirement", text)
				}
			}
			if r.fake.written != nil {
				t.Errorf("sent %v", r.fake.written)
			}
		})
	}
}
