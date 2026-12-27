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

func TestParseDecimal(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]float64{"0": 0, "42": 42, "12.5": 12.5, "100.50": 100.5, ".5": 0.5, "5.": 5, "-1.5": -1.5, "+1.5": 1.5, "1e3": 1000, "1.5E-1": 0.15} {
		if got, err := ParseDecimal(value); err != nil || got != want {
			t.Errorf("%q: got %v, %v, want %v", value, got, err, want)
		}
	}
	for _, value := range []string{"", ".", "-", "12.5kg", "12,5", "1.2.3", " 12.5", "12.5 ", "0x10", "0x1p4", "1_000", "NaN", "Inf", "-infinity", "1e999", "heavy"} {
		if got, err := ParseDecimal(value); err == nil {
			t.Errorf("%q: got %v, want an error", value, got)
		}
	}
}
