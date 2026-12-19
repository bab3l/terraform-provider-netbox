package netboxlookup

import (
	"encoding/json"
	"testing"

	"github.com/bab3l/go-netbox"
)

func TestPinBriefToIDSerializesID(t *testing.T) {
	rack := netbox.Rack{Id: 42, Name: "R1"}
	brief := netbox.BriefRackRequest{Name: rack.GetName()}
	PinBriefToID(&brief, &rack)

	raw, err := json.Marshal(brief)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["id"] != float64(42) || got["name"] != "R1" {
		t.Fatalf("serialized brief = %s, want id 42 and name R1", raw)
	}
}

func TestPinBriefToIDKeepsOtherProperties(t *testing.T) {
	brief := netbox.BriefTunnelRequest{AdditionalProperties: map[string]interface{}{"extra": 1}}
	SetBriefID(&brief, 7)
	if brief.AdditionalProperties["id"] != int32(7) || brief.AdditionalProperties["extra"] != 1 {
		t.Fatalf("AdditionalProperties = %v", brief.AdditionalProperties)
	}
}

func TestPinBriefToIDIgnoresUnsupportedValues(t *testing.T) {
	SetBriefID(nil, 1)
	var nilBrief *netbox.BriefRackRequest
	SetBriefID(nilBrief, 1)
	notABrief := struct{ Name string }{"x"}
	SetBriefID(&notABrief, 1)
	brief := netbox.BriefRackRequest{}
	SetBriefID(&brief, 0)
	if brief.AdditionalProperties != nil {
		t.Fatalf("ID 0 must not be pinned, got %v", brief.AdditionalProperties)
	}
}
