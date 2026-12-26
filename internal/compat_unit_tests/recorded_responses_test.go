// Package compat_unit_tests checks that the provider can read real API
// responses from every NetBox release it may meet, without a NetBox server.
//
// testdata/<series>/ holds responses recorded from that NetBox release by
// tools/apicompat/record_responses.py (see VERSION in each directory for the
// exact release). To add a release, record its responses and add its series
// to the expectations below where it behaves differently.
package compat_unit_tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/bab3l/go-netbox"
	"github.com/bab3l/terraform-provider-netbox/internal/utils"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// apiObject is what every NetBox model the provider reads has in common.
type apiObject interface {
	GetId() int64
	GetDisplay() string
}

// decoders maps each recorded fixture to the go-netbox type the provider
// decodes that endpoint's responses into.
var decoders = map[string]func([]byte) (apiObject, error){
	"tenant":              decode[netbox.Tenant],
	"site":                decode[netbox.Site],
	"device":              decode[netbox.Device],
	"interface_wireless":  decode[netbox.Interface],
	"interface_cabled":    decode[netbox.Interface],
	"cable":               decode[netbox.Cable],
	"rear_port":           decode[netbox.RearPort],
	"front_port":          decode[netbox.FrontPort],
	"prefix":              decode[netbox.Prefix],
	"ip_address":          decode[netbox.IPAddress],
	"vlan":                decode[netbox.VLAN],
	"custom_field_select": decode[netbox.CustomField],
}

func decode[T any, PT interface {
	*T
	apiObject
}](data []byte) (apiObject, error) {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return nil, err
	}
	return PT(&v), nil
}

// seriesDirs returns the recorded NetBox series, e.g. ["4.1", "4.2", ...].
func seriesDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir("testdata")
	if err != nil {
		t.Fatal(err)
	}
	var series []string
	for _, e := range entries {
		if e.IsDir() {
			series = append(series, e.Name())
		}
	}
	sort.Strings(series)
	if len(series) == 0 {
		t.Fatal("no recorded responses in testdata/")
	}
	return series
}

func load(t *testing.T, series, fixture string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", series, fixture+".json")) // #nosec G304 -- test fixtures under testdata/, names from this package
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func atLeast(series string, major, minor int) bool {
	parts := strings.SplitN(series, ".", 2)
	if len(parts) != 2 {
		return false
	}
	ma, err1 := strconv.Atoi(parts[0])
	mi, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil {
		return false
	}
	return ma > major || (ma == major && mi >= minor)
}

// Every recorded response must decode. go-netbox decodes tolerantly (since
// v0.1.7), so responses from releases newer than the one it is generated from
// decode even where they omit fields or use choice labels it doesn't know.
func TestRecordedResponsesDecode(t *testing.T) {
	for _, series := range seriesDirs(t) {
		for fixture, decodeFn := range decoders {
			t.Run(series+"/"+fixture, func(t *testing.T) {
				data := load(t, series, fixture)
				obj, err := decodeFn(data)
				if err != nil {
					t.Fatalf("decoding the NetBox %s response failed: %v", series, err)
				}
				var raw struct {
					ID      int64  `json:"id"`
					Display string `json:"display"`
				}
				if err := json.Unmarshal(data, &raw); err != nil {
					t.Fatal(err)
				}
				if obj.GetId() != raw.ID || obj.GetDisplay() != raw.Display {
					t.Errorf("decoded id/display %d/%q, response has %d/%q", obj.GetId(), obj.GetDisplay(), raw.ID, raw.Display)
				}
			})
		}
	}
}

// NetBox 4.4 renamed interface type labels (e.g. "IEEE 802.11ac" became
// "IEEE 802.11ac (Wi-Fi 5)"). The provider uses the value, which is unchanged.
func TestRecordedInterfaceTypeValue(t *testing.T) {
	for _, series := range seriesDirs(t) {
		var iface netbox.Interface
		if err := json.Unmarshal(load(t, series, "interface_wireless"), &iface); err != nil {
			t.Fatalf("NetBox %s: %v", series, err)
		}
		typ := iface.GetType()
		if got := string(typ.GetValue()); got != "ieee802.11ac" {
			t.Errorf("NetBox %s: interface type value = %q, want ieee802.11ac", series, got)
		}
	}
}

// NetBox 4.5 replaced front port rear_port/rear_port_position with rear_ports
// mappings, so the old fields are absent from 4.5+ responses.
func TestRecordedFrontPortRearPort(t *testing.T) {
	for _, series := range seriesDirs(t) {
		var front netbox.FrontPort
		if err := json.Unmarshal(load(t, series, "front_port"), &front); err != nil {
			t.Fatalf("NetBox %s: %v", series, err)
		}
		rear := utils.GetLegacyObject(front.AdditionalProperties, "rear_port")
		position, _ := utils.GetLegacyInt64(front.AdditionalProperties, "rear_port_position")
		if atLeast(series, 4, 5) {
			if rear != nil {
				t.Errorf("NetBox %s: rear_port id = %d, want none (field removed in 4.5)", series, rear.GetId())
			}
		} else if rear == nil || rear.GetId() == 0 || position != 1 {
			t.Errorf("NetBox %s: rear_port %v position %d, want a rear port at position 1", series, rear, position)
		}
	}
}

// The provider maps custom field values from responses to its custom_fields
// attribute. The select field was set to "alpha" in every recording.
func TestRecordedCustomFieldValues(t *testing.T) {
	for _, series := range seriesDirs(t) {
		t.Run(series, func(t *testing.T) {
			if atLeast(series, 4, 7) {
				// NetBox 4.7 returns select values as {"value": ..., "label": ...}
				// objects. Reading them is planned for provider 0.2 (docs/ROADMAP.md).
				t.Skip("select values are {value, label} objects from NetBox 4.7; supported from provider 0.2")
			}
			var site netbox.Site
			if err := json.Unmarshal(load(t, series, "site"), &site); err != nil {
				t.Fatal(err)
			}
			var state []utils.CustomFieldModel
			for name := range site.GetCustomFields() {
				cfType := "text"
				if strings.HasPrefix(name, "rec_select_") {
					cfType = "select"
				}
				state = append(state, utils.CustomFieldModel{Name: types.StringValue(name), Type: types.StringValue(cfType)})
			}
			sort.Slice(state, func(i, j int) bool { return state[i].Name.ValueString() < state[j].Name.ValueString() })
			got := utils.MapToCustomFieldModels(site.GetCustomFields(), state)
			if len(got) != 2 {
				t.Fatalf("mapped %d custom fields, want 2: %v", len(got), got)
			}
			want := map[string]string{"select": "alpha", "text": "hello"}
			for _, cf := range got {
				if cf.Value.ValueString() != want[cf.Type.ValueString()] {
					t.Errorf("%s custom field %s = %q, want %q", cf.Type.ValueString(), cf.Name.ValueString(), cf.Value.ValueString(), want[cf.Type.ValueString()])
				}
			}
		})
	}
}
