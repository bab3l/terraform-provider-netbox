package compat_unit_tests

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// sampleNetBox answers every request with an object made up from go-netbox's
// response type for the path: every field has a value. Another variant has other
// values in all of them. Updates are recorded and applied to the response.
type sampleNetBox struct {
	server    *httptest.Server
	overrides map[string]any
	mu        sync.Mutex
	variant   int
	// read is the first object read since it was last cleared, as "dcim/sites/".
	read string
	// written is the body of the last update.
	written map[string]any
}

var objectPath = regexp.MustCompile(`^/api/([a-z-]+/[a-z0-9-]+/)(\d+/)?$`)

func newSampleNetBox(t *testing.T, overrides map[string]any) *sampleNetBox {
	t.Helper()
	fake := &sampleNetBox{overrides: overrides}
	fake.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == statusPath {
			_, _ = io.WriteString(w, `{"netbox-version": "4.7.8"}`)
			return
		}
		match := objectPath.FindStringSubmatch(r.URL.Path)
		if match == nil {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		typ := responseType(t, match[1])
		if typ == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if fake.read == "" {
			fake.read = match[1]
		}
		variant := fake.variant
		if match[1] != fake.read {
			// Related objects are found under any name.
			variant = 0
		}
		object := sample(typ, "", variant, 0).(map[string]any)
		if match[1] == fake.read {
			maps.Copy(object, fake.overrides)
		}
		if match[2] != "" {
			object["id"], _ = strconv.Atoi(strings.TrimSuffix(match[2], "/"))
		} else {
			object = map[string]any{"count": 1, "results": []any{object}}
		}
		if r.Method == http.MethodPut || r.Method == http.MethodPatch {
			fake.written = nil
			if err := json.NewDecoder(r.Body).Decode(&fake.written); err != nil {
				t.Errorf("%s %s: %v", r.Method, r.URL, err)
			}
			for name, value := range fake.written {
				if field, ok := fieldType(typ, name); ok {
					object[name] = respond(field, value)
				} else if _, ok := fake.overrides[name]; ok {
					object[name] = value // Not in go-netbox.
				}
			}
		}
		_ = json.NewEncoder(w).Encode(object)
	}))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *sampleNetBox) use(variant int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.variant = variant
}

func (f *sampleNetBox) lastWritten() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.written
}

// responseType returns go-netbox's type of an object, from the client's method
// that retrieves it: DcimAPI.DcimDevicesRetrieve for "dcim/devices/".
func responseType(t *testing.T, path string) reflect.Type {
	t.Helper()
	client := reflect.ValueOf(netbox.NewAPIClient(netbox.NewConfiguration())).Elem()
	app, objects, _ := strings.Cut(strings.TrimSuffix(path, "/"), "/")
	method := client.FieldByName(camel(app) + "API").MethodByName(camel(app) + camel(objects) + "Retrieve")
	if !method.IsValid() {
		t.Errorf("go-netbox can't retrieve %s", path)
		return nil
	}
	execute, ok := method.Type().Out(0).MethodByName("Execute")
	if !ok {
		t.Fatalf("no Execute for %s", path)
	}
	return execute.Type.Out(0).Elem()
}

func camel(name string) string {
	var result string
	for _, word := range strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '_' }) {
		result += strings.ToUpper(word[:1]) + word[1:]
	}
	return result
}

// plain removes pointers and go-netbox's Nullable wrappers from a type.
func plain(typ reflect.Type) reflect.Type {
	for {
		switch {
		case typ.Kind() == reflect.Pointer:
			typ = typ.Elem()
		case typ.Kind() == reflect.Struct && typ.NumField() == 2 && typ.Field(0).Name == "value" && typ.Field(1).Name == "isSet":
			typ = typ.Field(0).Type
		default:
			return typ
		}
	}
}

func fieldType(typ reflect.Type, name string) (reflect.Type, bool) {
	for i := range typ.NumField() {
		if tag, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ","); tag == name {
			return plain(typ.Field(i).Type), true
		}
	}
	return nil, false
}

// isChoice reports whether a type is a choice field: {"value": ..., "label": ...}.
func isChoice(typ reflect.Type) bool {
	if typ.Kind() != reflect.Struct {
		return false
	}
	_, value := fieldType(typ, "value")
	_, label := fieldType(typ, "label")
	return value && label
}

// sample makes up the JSON value of a field.
func sample(typ reflect.Type, name string, variant, depth int) any {
	typ = plain(typ)
	switch name {
	case "tags":
		return []any{}
	case "custom_fields":
		return map[string]any{}
	}
	if typ == reflect.TypeFor[time.Time]() {
		return fmt.Sprintf("2024-01-0%dT00:00:00Z", variant+1)
	}
	switch typ.Kind() {
	case reflect.String:
		return fmt.Sprintf("%s-%c", name, 'a'+variant)
	case reflect.Bool:
		return variant == 0
	case reflect.Int32, reflect.Int64:
		if name == "id" || strings.HasSuffix(name, "_id") {
			return variant + 1
		}
		return variant + 10
	case reflect.Float32, reflect.Float64:
		return float64(variant) + 10.5
	case reflect.Slice:
		return []any{sample(typ.Elem(), name, variant, depth+1)}
	case reflect.Map, reflect.Interface:
		return map[string]any{"key": fmt.Sprintf("%c", 'a'+variant)}
	case reflect.Struct:
		object := map[string]any{}
		for i := range typ.NumField() {
			tag, options, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			if tag == "" || tag == "-" || depth > 1 && options == "omitempty" {
				continue
			}
			object[tag] = sample(typ.Field(i).Type, tag, variant, depth+1)
		}
		if isChoice(typ) {
			object["label"] = "Label"
			if text, ok := object["value"].(string); ok {
				object["value"] = strings.Replace(text, "value", name, 1)
			}
		}
		return object
	default:
		panic(fmt.Sprintf("no sample for %s %s", name, typ))
	}
}

// respond turns a value from a request into what a response holds.
func respond(typ reflect.Type, value any) any {
	switch {
	case value == nil:
		return nil
	case isChoice(typ):
		if value == "" {
			return nil
		}
		return map[string]any{"value": value, "label": "Label"}
	case typ.Kind() == reflect.Slice:
		values, ok := value.([]any)
		if !ok {
			return value
		}
		result := make([]any, 0, len(values))
		for _, v := range values {
			result = append(result, respond(plain(typ.Elem()), v))
		}
		return result
	case typ.Kind() == reflect.Struct:
		if id, ok := value.(float64); ok {
			object := sample(typ, "", 0, 1).(map[string]any)
			object["id"] = id
			return object
		}
	}
	return value
}

// tryImport imports the object with ID 1 and refreshes it, as terraform import does.
func (tf *terraform) tryImport() (map[string]tftypes.Value, string) {
	ctx := context.Background()
	imported, err := tf.server.ImportResourceState(ctx, &tfprotov6.ImportResourceStateRequest{TypeName: tf.typeName, ID: "1"})
	if err != nil {
		return nil, err.Error()
	}
	if text := errorText(imported.Diagnostics); text != "" {
		return nil, text
	}
	read, err := tf.server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{
		TypeName: tf.typeName, CurrentState: imported.ImportedResources[0].State, Private: imported.ImportedResources[0].Private,
	})
	if err != nil {
		return nil, err.Error()
	}
	if text := errorText(read.Diagnostics); text != "" {
		return nil, text
	}
	return tf.decode(read.NewState), ""
}

// optionalAttributesOf says how to test the resources that a made-up object and
// a configuration with every attribute don't suit.
type optionalAttributesOf struct {
	// object holds fields of the made-up object that need a real value.
	object map[string]any
	// omit are attributes to leave out of the configuration, because they
	// conflict with others. They are deprecated aliases with tests of their own.
	omit []string
	// together are attributes that can only be removed together.
	together []string
	// fields maps attributes to API fields with another name.
	fields map[string]string
}

var tagged = map[string]any{"value": "tagged", "label": "Tagged"}

// servicePorts has only the field of NetBox 4.7 that protocol and ports follow from.
var servicePorts = map[string]any{"port_mappings": []any{"tcp/80", "udp/53"}}

var optionalAttributes = map[string]optionalAttributesOf{
	"netbox_available_prefix":         {omit: []string{"site"}, together: []string{"scope_type", "scope_id"}},
	"netbox_circuit_group_assignment": {omit: []string{"circuit_id"}},
	"netbox_circuit_termination":      {object: map[string]any{"term_side": "A"}, omit: []string{"site", "provider_network"}},
	"netbox_cluster":                  {omit: []string{"site"}, together: []string{"scope_type", "scope_id"}},
	"netbox_contact":                  {object: map[string]any{"title": "title-a"}, omit: []string{"group"}},
	"netbox_fhrp_group":               {object: map[string]any{"protocol": "vrrp2", "auth_type": "plaintext"}},
	"netbox_front_port":               {omit: []string{"rear_port", "rear_port_position"}},
	"netbox_front_port_template":      {omit: []string{"rear_port", "rear_port_position"}},
	"netbox_interface":                {object: map[string]any{"mode": tagged}, together: []string{"mode", "tagged_vlans"}},
	"netbox_notification_group":       {fields: map[string]string{"group_ids": "groups", "user_ids": "users"}},
	"netbox_owner":                    {fields: map[string]string{"user_group_ids": "user_groups", "user_ids": "users"}},
	"netbox_prefix":                   {omit: []string{"site"}, together: []string{"scope_type", "scope_id"}},
	"netbox_rack":                     {object: map[string]any{"width": map[string]any{"value": 19, "label": "19 inches"}}},
	"netbox_service":                  {object: servicePorts, omit: []string{"device", "virtual_machine", "protocol", "ports"}},
	"netbox_service_template":         {object: servicePorts, omit: []string{"protocol", "ports"}},
	"netbox_tunnel_termination":       {object: map[string]any{"outside_ip": map[string]any{"id": 1, "url": "", "display": "1", "address": "192.0.2.1/32"}}},
	"netbox_vlan_group":               {object: map[string]any{"vid_ranges": []any{[]any{100, 199}}}, together: []string{"scope_type", "scope_id"}},
	"netbox_virtual_machine":          {object: map[string]any{"virtual_disk_count": 0}}, // Otherwise NetBox calculates the disk.
	"netbox_vm_interface":             {object: map[string]any{"mode": tagged}, together: []string{"mode", "tagged_vlans"}},
	"netbox_wireless_lan":             {together: []string{"scope_type", "scope_id"}},
}

// removalProblem removes an attribute from the configuration, and says what is
// wrong if NetBox keeps its value.
func (tf *terraform) removalProblem(removed *tfprotov6.SchemaAttribute, state map[string]tftypes.Value, fake *sampleNetBox, how optionalAttributesOf) string {
	config := map[string]tftypes.Value{}
	proposed := map[string]tftypes.Value{}
	for _, a := range tf.schema.Block.Attributes {
		config[a.Name] = state[a.Name]
		if a.Name == removed.Name || !a.Optional && !a.Required || slices.Contains(how.omit, a.Name) ||
			slices.Contains(how.together, removed.Name) && slices.Contains(how.together, a.Name) {
			config[a.Name] = tftypes.NewValue(a.ValueType(), nil)
		}
		proposed[a.Name] = config[a.Name]
		if a.Computed && config[a.Name].IsNull() {
			proposed[a.Name] = state[a.Name]
		}
	}
	ctx := context.Background()
	plan, err := tf.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: tf.typeName, Config: tf.encode(tf.schema, config),
		PriorState: tf.encode(tf.schema, state), ProposedNewState: tf.encode(tf.schema, proposed),
	})
	if err != nil {
		return err.Error()
	}
	if text := errorText(plan.Diagnostics); text != "" {
		return "plan: " + text
	}
	planned := tf.decode(plan.PlannedState)
	if planned[removed.Name].Equal(state[removed.Name]) {
		return kept
	}
	if len(plan.RequiresReplace) > 0 {
		return ""
	}
	fake.mu.Lock()
	fake.written = nil
	fake.mu.Unlock()
	resp, err := tf.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: tf.typeName, Config: tf.encode(tf.schema, config),
		PriorState: tf.encode(tf.schema, state), PlannedState: plan.PlannedState,
	})
	if err != nil {
		return err.Error()
	}
	if text := errorText(resp.Diagnostics); text != "" {
		return "apply: " + text
	}
	want := planned[removed.Name]
	if got := tf.decode(resp.NewState)[removed.Name]; want.IsKnown() && !want.Equal(got) {
		return fmt.Sprintf("the state after apply is %s instead of %s", got, want)
	}
	field := removed.Name
	if other, ok := how.fields[field]; ok {
		field = other
	}
	if _, ok := fake.lastWritten()[field]; !ok {
		return notSent
	}
	return ""
}

// unrelatedUpdateProblem updates an object with a value in NetBox that the
// configuration doesn't have, and says what is wrong if the update changes it
// without showing that in the plan.
func (tf *terraform) unrelatedUpdateProblem(unconfigured *tfprotov6.SchemaAttribute, state map[string]tftypes.Value, fake *sampleNetBox, how optionalAttributesOf) string {
	config := map[string]tftypes.Value{}
	proposed := map[string]tftypes.Value{}
	updated := false
	for _, name := range []string{"description", "comments", "name", "label", "priority", "outside_ip"} {
		value, ok := state[name]
		if !ok || name == unconfigured.Name || updated {
			continue
		}
		updated = true
		switch {
		case name == "outside_ip":
			config[name] = tftypes.NewValue(tftypes.String, "7")
		case value.Type().Is(tftypes.String):
			config[name] = tftypes.NewValue(tftypes.String, "updated")
		default:
			config[name] = tftypes.NewValue(tftypes.Number, 7)
		}
	}
	if !updated {
		return "the test knows no attribute to update"
	}
	for _, a := range tf.schema.Block.Attributes {
		if _, ok := config[a.Name]; !ok {
			config[a.Name] = state[a.Name]
			if a.Name == unconfigured.Name || !a.Optional && !a.Required || slices.Contains(how.omit, a.Name) {
				config[a.Name] = tftypes.NewValue(a.ValueType(), nil)
			}
		}
		proposed[a.Name] = config[a.Name]
		if a.Computed && config[a.Name].IsNull() {
			proposed[a.Name] = state[a.Name]
		}
	}
	ctx := context.Background()
	plan, err := tf.server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName: tf.typeName, Config: tf.encode(tf.schema, config),
		PriorState: tf.encode(tf.schema, state), ProposedNewState: tf.encode(tf.schema, proposed),
	})
	if err != nil {
		return err.Error()
	}
	if text := errorText(plan.Diagnostics); text != "" {
		return "plan: " + text
	}
	planned := tf.decode(plan.PlannedState)[unconfigured.Name]
	if planned.IsKnown() && !planned.Equal(state[unconfigured.Name]) || len(plan.RequiresReplace) > 0 {
		return "" // The plan shows it.
	}
	resp, err := tf.server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName: tf.typeName, Config: tf.encode(tf.schema, config),
		PriorState: tf.encode(tf.schema, state), PlannedState: plan.PlannedState,
	})
	if err != nil {
		return err.Error()
	}
	if text := errorText(resp.Diagnostics); text != "" {
		return "apply: " + text
	}
	if state[unconfigured.Name].IsNull() {
		// The state doesn't show it, so the plan can't either.
		field := unconfigured.Name
		if other, ok := how.fields[field]; ok {
			field = other
		}
		if value, ok := fake.lastWritten()[field]; ok {
			return fmt.Sprintf("another update sets it to %v, although the state doesn't show it", value)
		}
	}
	if got := tf.decode(resp.NewState)[unconfigured.Name]; !got.Equal(state[unconfigured.Name]) {
		return fmt.Sprintf("another update changes it from %s to %s", state[unconfigured.Name], got)
	}
	return ""
}

// These attributes don't behave like the others. An entry that is no longer
// needed fails the test.
var (
	// notImported aren't in the state after an import.
	notImported = map[string]string{
		"netbox_available_ip_address.ip_range_id": notStored,
		"netbox_available_ip_address.prefix_id":   notStored,
		"netbox_fhrp_group.auth_key":              secret,
		"netbox_ike_policy.preshared_key":         secret,
		"netbox_virtual_machine.site":             "NetBox takes it from the cluster if it isn't set",
		"netbox_webhook.secret":                   secret,
		"netbox_wireless_lan.auth_psk":            secret,
	}
	// changesNotShown don't show in a plan when they change outside Terraform.
	changesNotShown = map[string]string{
		"netbox_available_ip_address.ip_range_id": notStored,
		"netbox_available_ip_address.prefix_id":   notStored,
		"netbox_fhrp_group.auth_key":              secret,
		"netbox_ike_policy.preshared_key":         secret,
		"netbox_webhook.secret":                   secret,
		"netbox_wireless_lan.auth_psk":            secret,
	}
	// notKept change, or can't be tested, when another attribute is updated and
	// they aren't configured.
	notKept = map[string]string{
		"netbox_device.location":                "NetBox takes it from the rack, and allows no other",
		"netbox_front_port.rear_ports":          oneRequired,
		"netbox_front_port_template.rear_ports": oneRequired,
		"netbox_service.parent_object_id":       oneRequired,
		"netbox_service.parent_object_type":     oneRequired,
	}
	// notCleared keep their value when they are removed from the configuration.
	notCleared = map[string]string{
		"netbox_cable.bundle":                                 "depends on who set it, see TestAccLaterAttributes",
		"netbox_circuit.status":                               keptByPlan,
		"netbox_circuit_group_assignment.member_id":           oneRequired,
		"netbox_circuit_group_assignment.member_type":         oneRequired,
		"netbox_circuit_termination.termination_id":           oneRequired,
		"netbox_circuit_termination.termination_type":         oneRequired,
		"netbox_contact_assignment.role_id":                   "NetBox requires it",
		"netbox_config_context.profile":                       "depends on who set it, see TestAccProfiles_assignment",
		"netbox_custom_field.choice_set":                      "NetBox requires it for selections, and the type can't change",
		"netbox_custom_field.related_object_type":             "NetBox requires it for objects, and the type can't change",
		"netbox_custom_field_choice_set.order_alphabetically": keptByPlan,
		"netbox_custom_link.button_class":                     keptByPlan,
		"netbox_custom_link.enabled":                          keptByPlan,
		"netbox_custom_link.new_window":                       keptByPlan,
		"netbox_custom_link.weight":                           keptByPlan,
		"netbox_device.airflow":                               "depends on who set it, see TestDeviceAirflow",
		"netbox_device.cooling_method":                        "depends on who set it, see TestAccCoolingMethod",
		"netbox_device.local_context_data":                    "depends on who set it, see TestAccLocalContextData",
		"netbox_device.location":                              "NetBox takes it from the rack if it isn't set",
		"netbox_device_role.color":                            keptByPlan,
		"netbox_device_type.cooling_method":                   "depends on who set it, see TestAccCoolingMethod",
		"netbox_event_rule.action_object_id":                  "NetBox 4.5 and later require it",
		"netbox_front_port.positions":                         "computed from rear_ports",
		"netbox_front_port.rear_ports":                        oneRequired,
		"netbox_front_port_template.positions":                "computed from rear_ports",
		"netbox_front_port_template.rear_ports":               oneRequired,
		"netbox_ike_policy.mode":                              keptByPlan,
		"netbox_ike_policy.version":                           keptByPlan,
		"netbox_ike_proposal.authentication_algorithm":        keptByPlan,
		"netbox_inventory_item.discovered":                    keptByPlan,
		"netbox_inventory_item_role.color":                    keptByPlan,
		"netbox_ipsec_policy.pfs_group":                       keptByPlan,
		"netbox_interface.vlan_translation_policy":            "depends on who set it, see TestInterfaceVLANTranslationPolicy",
		"netbox_journal_entry.comments":                       "NetBox requires it",
		"netbox_module.status":                                keptByPlan,
		"netbox_module_bay.module_bay_types":                  "depends on who set it, see TestAccLaterAttributes",
		"netbox_module_bay_template.module_bay_types":         "depends on who set it, see TestAccLaterAttributes",
		"netbox_module_type.module_bay_types":                 "depends on who set it, see TestAccLaterAttributes",
		"netbox_module_type.attributes":                       "depends on who set it, see TestAccModuleTypeResource_attributes",
		"netbox_module_type.profile":                          "depends on who set it, see TestAccProfiles_assignment",
		"netbox_power_feed.mark_connected":                    keptByPlan,
		"netbox_rack.cooling_capability":                      "depends on who set it, see TestAccCoolingAttributes",
		"netbox_rack.cooling_capacity":                        "depends on who set it, see TestAccCoolingAttributes",
		"netbox_rack_type.cooling_capability":                 "depends on who set it, see TestAccCoolingAttributes",
		"netbox_rack_type.cooling_capacity":                   "depends on who set it, see TestAccCoolingAttributes",
		"netbox_module_type.cooling_method":                   "depends on who set it, see TestAccCoolingAttributes",
		"netbox_vlan_group.vid_ranges":                        "depends on who set it, see TestAccVLANGroupResource_vidRanges",
		"netbox_rack.desc_units":                              fromRackType,
		"netbox_rack.form_factor":                             fromRackType,
		"netbox_rack.group":                                   "depends on who set it, see TestAccLaterAttributes",
		"netbox_rack.outer_unit":                              fromRackType,
		"netbox_rack.starting_unit":                           fromRackType,
		"netbox_rack.u_height":                                fromRackType,
		"netbox_rack.weight_unit":                             fromRackType,
		"netbox_rack.width":                                   fromRackType,
		"netbox_rack_role.color":                              keptByPlan,
		"netbox_rack_type.desc_units":                         keptByPlan,
		"netbox_rack_type.starting_unit":                      keptByPlan,
		"netbox_rack_type.u_height":                           keptByPlan,
		"netbox_rack_type.width":                              keptByPlan,
		"netbox_service.parent_object_id":                     oneRequired,
		"netbox_service.parent_object_type":                   oneRequired,
		"netbox_service.port_mappings":                        oneRequired,
		"netbox_service_template.port_mappings":               oneRequired,
		"netbox_tag.color":                                    keptByPlan,
		"netbox_tunnel_termination.role":                      keptByPlan,
		"netbox_virtual_machine.local_context_data":           "depends on who set it, see TestAccLocalContextData",
		"netbox_virtual_machine.virtual_machine_type":         "depends on who set it, see TestAccLaterAttributes",
		"netbox_vm_interface.vlan_translation_policy":         "depends on who set it, see TestInterfaceVLANTranslationPolicy",
		"netbox_wireless_link.status":                         keptByPlan,
	}
)

const (
	secret    = "a secret, which the provider doesn't read back"
	notStored = "NetBox doesn't store where an address was allocated from; an import ID can include it"
	// The attributes are computed without a default, so Terraform fills in the
	// value from the state. A default would change objects whose value was set
	// outside Terraform.
	keptByPlan   = "computed without a default"
	oneRequired  = "NetBox requires one of these references"
	fromRackType = "NetBox takes it from the rack type if there is one"

	kept    = "the plan keeps the value"
	notSent = "the update doesn't mention the field, so NetBox keeps the value"
)

// TestOptionalAttributes checks for every optional attribute of every resource
// that an import and a refresh read it, and that NetBox loses the value when the
// attribute is removed from the configuration.
func TestOptionalAttributes(t *testing.T) {
	schemas, err := providerserver.NewProtocol6(provider.New("test")())().GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, typeName := range slices.Sorted(maps.Keys(schemas.ResourceSchemas)) {
		if typeName == "netbox_site_asn_assignment" {
			continue // Another import ID, and no optional attributes.
		}
		t.Run(typeName, func(t *testing.T) {
			how := optionalAttributes[typeName]
			check := func(attribute, problem string, exceptions map[string]string) {
				t.Helper()
				name := typeName + "." + attribute
				reason, excepted := exceptions[name]
				switch {
				case problem != "" && !excepted:
					t.Errorf("%s: %s", name, problem)
				case problem == "" && excepted:
					t.Errorf("%s behaves like the others now, so remove its exception (%s)", name, reason)
				}
			}
			fake := newSampleNetBox(t, how.object)
			tf := newTerraform(t, typeName, fake.server.URL)
			state, text := tf.tryImport()
			if text != "" {
				t.Fatal(text)
			}
			// other is an object with other values, for example the other boolean.
			fake.use(1)
			other, _ := tf.tryImport()
			full := []map[string]tftypes.Value{maps.Clone(state), maps.Clone(other)}
			var optional []*tfprotov6.SchemaAttribute
			for _, a := range tf.schema.Block.Attributes {
				if !a.Optional || a.Name == "tags" || a.Name == "custom_fields" || slices.Contains(how.omit, a.Name) {
					continue
				}
				optional = append(optional, a)
				problem := ""
				if state[a.Name].IsNull() {
					problem = "an import doesn't read it"
					for i := range full {
						switch {
						case a.Type.Is(tftypes.Bool):
							full[i][a.Name] = tftypes.NewValue(tftypes.Bool, i == 0)
						case a.Type.Is(tftypes.Number):
							full[i][a.Name] = tftypes.NewValue(tftypes.Number, i+1)
						default:
							full[i][a.Name] = tftypes.NewValue(tftypes.String, fmt.Sprintf("%s-%c", a.Name, 'a'+i))
						}
					}
				}
				check(a.Name, problem, notImported)
			}
			changed := tf.refresh(full[0])
			for _, a := range optional {
				problem := ""
				if _, fixed := how.object[a.Name]; !fixed && changed[a.Name].Equal(full[0][a.Name]) {
					problem = "a refresh doesn't read it"
				}
				check(a.Name, problem, changesNotShown)

				var problems []string
				if a.Computed || state[a.Name].IsNull() {
					for i, base := range []map[string]tftypes.Value{state, other} {
						fake.use(i)
						if problem := tf.unrelatedUpdateProblem(a, base, fake, how); problem != "" {
							problems = append(problems, problem)
						}
					}
					check(a.Name, strings.Join(problems, "; "), notKept)
				}

				problems = nil
				for i, base := range []map[string]tftypes.Value{state, other} {
					fake.use(i)
					base = maps.Clone(base)
					base[a.Name] = full[i][a.Name]
					problems = append(problems, tf.removalProblem(a, base, fake, how))
				}
				// A default can be equal to one of the values.
				problem = problems[0]
				if problem == kept {
					problem = problems[1]
				}
				check(a.Name, problem, notCleared)
			}
		})
	}
}
