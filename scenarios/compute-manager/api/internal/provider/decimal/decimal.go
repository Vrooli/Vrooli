// Package decimal reads provider-supplied quantities without converting to
// floating point or accepting Go rational, exponent or base-prefix notation.
package decimal

import (
	"math/big"
	"regexp"
)

var unsigned = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)

// Parse uses the same bounded wire representation for conventional and
// chain-denominated rates. The caller owns units and whether zero is valid.
func Parse(value string) (*big.Rat, bool) {
	if len(value) > 64 || !unsigned.MatchString(value) {
		return nil, false
	}
	return new(big.Rat).SetString(value)
}
