package utils

import (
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
