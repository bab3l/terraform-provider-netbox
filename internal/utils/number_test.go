package utils

import (
	"math"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// configNumber parses a number the way Terraform reads one from configuration.
func configNumber(t *testing.T, s string) types.Number {
	t.Helper()
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		t.Fatal(err)
	}
	return types.NumberValue(f)
}

func TestNumberFromAPI(t *testing.T) {
	t.Parallel()
	sum := types.NumberValue(new(big.Float).Add(configNumber(t, "0.1").ValueBigFloat(), configNumber(t, "0.2").ValueBigFloat()))
	for name, tc := range map[string]struct {
		api     float64
		current types.Number
		want    types.Number
	}{
		"whole number":                     {10, types.NumberNull(), configNumber(t, "10")},
		"whole number written as decimal":  {10, types.NumberNull(), configNumber(t, "10.0")},
		"whole number with an exponent":    {10, types.NumberNull(), configNumber(t, "1e1")},
		"zero":                             {0, types.NumberNull(), configNumber(t, "0")},
		"negative":                         {-1.5, types.NumberNull(), configNumber(t, "-1.50")},
		"inexact in binary":                {0.1, types.NumberNull(), configNumber(t, "0.1")},
		"inexact in binary, large":         {999999999999.1234, types.NumberNull(), configNumber(t, "999999999999.1234")},
		"unknown current":                  {0.1, types.NumberUnknown(), configNumber(t, "0.1")},
		"changed on the server":            {0.2, configNumber(t, "0.1"), configNumber(t, "0.2")},
		"current from arithmetic is kept":  {0.3, sum, sum},
		"current integer above 2^53 kept":  {9007199254740992, configNumber(t, "9007199254740993"), configNumber(t, "9007199254740993")},
		"different integer isn't confused": {11, configNumber(t, "10"), configNumber(t, "11")},
	} {
		if got := NumberFromAPI(&tc.api, tc.current); !got.Equal(tc.want) {
			t.Errorf("%s: got %s, want %s", name, got, tc.want)
		}
	}
	if got := NumberFromAPI(nil, configNumber(t, "10")); !got.IsNull() {
		t.Errorf("no value: got %s, want null", got)
	}
}

func TestParseWholeNumber(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]int64{"0": 0, "42": 42, "2147483647": math.MaxInt32} {
		if got, err := ParseWholeNumber(value, 0, math.MaxInt32); err != nil || got != want {
			t.Errorf("%q: got %d, %v, want %d", value, got, err, want)
		}
	}
	for _, value := range []string{"", " ", "100GB", "4.5", "42.0", " 42", "42 ", "4 2", "-1", "+1", "1e3", "0x10", "1_000", "1,000", "one", "2147483648", "99999999999999999999"} {
		if got, err := ParseWholeNumber(value, 0, math.MaxInt32); err == nil {
			t.Errorf("%q: got %d, want an error", value, got)
		}
	}
	if got, err := ParseWholeNumber("4294967295", 1, math.MaxUint32); err != nil || got != math.MaxUint32 {
		t.Errorf("largest ASN: got %d, %v", got, err)
	}
	for _, value := range []string{"0", "4294967296"} {
		if got, err := ParseWholeNumber(value, 1, math.MaxUint32); err == nil {
			t.Errorf("%q: got %d, want an error", value, got)
		}
	}
}

func TestParseNonNegativeDecimal(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]float64{"0": 0, "42": 42, "12.5": 12.5, "100.50": 100.5, ".5": 0.5, "5.": 5, "+1.5": 1.5, "1e3": 1000, "1.5E-1": 0.15} {
		if got, err := ParseNonNegativeDecimal(value); err != nil || got != want {
			t.Errorf("%q: got %v, %v, want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"", ".", "-", "-1.5", "12.5kg", "12,5", "1.2.3", " 12.5", "12.5 ", "0x10", "0x1p4", "1_000", "NaN", "Inf", "-infinity", "1e999", "heavy"} {
		if got, err := ParseNonNegativeDecimal(value); err == nil {
			t.Errorf("%q: got %v, want an error", value, got)
		}
	}
}

func TestNumbersFromAPIKeepSpelling(t *testing.T) {
	t.Parallel()
	null, unknown := types.StringNull(), types.StringUnknown()
	str := types.StringValue
	for _, tc := range []struct {
		api           float64
		current, want types.String
	}{
		{100, str("100"), str("100")},
		{100, str("0100"), str("0100")},
		{0, str("000"), str("000")},
		{100, null, str("100")},
		{100, unknown, str("100")},
		// Changed outside Terraform.
		{101, str("0100"), str("101")},
		{100, str("1000"), str("100")},
		{100, str("100GB"), str("100")},
		{100, str(""), str("100")},
	} {
		if got := WholeNumberFromAPI(int32(tc.api), tc.current); !got.Equal(tc.want) {
			t.Errorf("whole number %v with %s: got %s, want %s", tc.api, tc.current, got, tc.want)
		}
		if got := DecimalFromAPI(tc.api, tc.current); !got.Equal(tc.want) {
			t.Errorf("decimal %v with %s: got %s, want %s", tc.api, tc.current, got, tc.want)
		}
	}
	for _, tc := range []struct {
		api           float64
		current, want types.String
	}{
		{100.5, str("100.50"), str("100.50")},
		{100.5, str("+1.005e2"), str("+1.005e2")},
		{0.5, str(".5"), str(".5")},
		{100, str("100.0"), str("100.0")},
		{100.51, str("100.50"), str("100.51")},
		{100.5, str("100"), str("100.5")},
		{1234567.25, null, str("1234567.25")},
	} {
		if got := DecimalFromAPI(tc.api, tc.current); !got.Equal(tc.want) {
			t.Errorf("decimal %v with %s: got %s, want %s", tc.api, tc.current, got, tc.want)
		}
	}
	if got := WholeNumberFromAPI(int32(100), str("100.0")); !got.Equal(str("100")) {
		t.Errorf("a whole number doesn't have the spelling 100.0: got %s", got)
	}
}

func TestUpdateReferenceAttributeKeepsIDSpelling(t *testing.T) {
	t.Parallel()
	if got := UpdateReferenceAttribute(types.StringValue("007"), "name", "slug", 7); got.ValueString() != "007" {
		t.Errorf("same ID: got %s", got)
	}
	if got := UpdateReferenceAttribute(types.StringValue("007"), "name", "slug", 8); got.ValueString() != "8" {
		t.Errorf("other ID: got %s", got)
	}
}
