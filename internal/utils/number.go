package utils

import (
	"math/big"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// numberPrecision is the precision, in bits, with which Terraform parses
// numbers in configuration.
const numberPrecision = 512

// NumberFromAPI maps a decimal from the API to a Terraform number.
//
// The API client decodes decimals as float64, which can't hold 0.1 exactly,
// while Terraform keeps many more digits. So the result is the shortest decimal
// that reads as the same float64: the one NetBox sent. If current already reads
// as that float64 it is kept, which preserves integers above 2^53 and the
// results of arithmetic in configuration.
func NumberFromAPI(value *float64, current types.Number) types.Number {
	if value == nil {
		return types.NumberNull()
	}
	if IsSet(current) {
		if f, _ := current.ValueBigFloat().Float64(); f == *value {
			return current
		}
	}
	text := strconv.FormatFloat(*value, 'f', -1, 64)
	number, _, err := big.ParseFloat(text, 10, numberPrecision, big.ToNearestEven)
	if err != nil {
		return types.NumberValue(big.NewFloat(*value))
	}
	return types.NumberValue(number)
}
