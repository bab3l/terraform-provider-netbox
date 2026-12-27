package utils

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"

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

// Several attributes are quantities that are written as strings. These read
// them completely or not at all: fmt.Sscanf reads "100GB" as 100. The errors
// continue a sentence that starts with the name of the attribute.

// ParseWholeNumber reads a string of digits as a number from minimum to maximum.
func ParseWholeNumber(s string, minimum, maximum int64) (int64, error) {
	// ParseInt alone would accept a sign.
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || strings.Trim(s, "0123456789") != "" || n < minimum || n > maximum {
		return 0, fmt.Errorf("must be a whole number from %d to %d, without a unit", minimum, maximum)
	}
	return n, nil
}

// ParseFloat alone would also accept hexadecimal numbers, NaN and infinity.
var decimalPattern = regexp.MustCompile(`^[+-]?([0-9]+\.?[0-9]*|\.[0-9]+)([eE][+-]?[0-9]+)?$`)

// ParseDecimal reads a decimal number.
func ParseDecimal(s string) (float64, error) {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || !decimalPattern.MatchString(s) {
		return 0, errors.New("must be a decimal number, without a unit")
	}
	return f, nil
}
