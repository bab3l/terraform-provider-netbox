package utils

import "testing"

func TestParseVLANIDRange(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		"1": "1", "7-7": "7", "100-199": "100-199", "1-4094": "1-4094",
		"": "", "0": "", "0-5": "", "4095": "", "1-4095": "", "9-1": "", "a": "", "1-": "", "-1": "", "1-2-3": "", "1, 2": "", "1 - 2": "", "99999": "",
	} {
		got, err := ParseVLANIDRange(value)
		if want == "" {
			if err == nil {
				t.Errorf("%q: got %v, want an error", value, got)
			}
			continue
		}
		if err != nil || got.String() != want {
			t.Errorf("%q: got %v, %v, want %s", value, got, err, want)
		}
	}
}

func TestSameVLANIDs(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		a, b []VLANIDRange
		want bool
	}{
		"order":     {[]VLANIDRange{{200, 299}, {1, 5}}, []VLANIDRange{{1, 5}, {200, 299}}, true},
		"adjacent":  {[]VLANIDRange{{11, 20}, {1, 10}, {21, 21}}, []VLANIDRange{{1, 21}}, true},
		"gap":       {[]VLANIDRange{{1, 10}, {12, 20}}, []VLANIDRange{{1, 20}}, false},
		"different": {[]VLANIDRange{{1, 10}}, []VLANIDRange{{1, 11}}, false},
		"none":      {nil, []VLANIDRange{{1, 1}}, false},
	} {
		if got := SameVLANIDs(tt.a, tt.b); got != tt.want {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
}
