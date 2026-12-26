// Package decimal reads provider-supplied quantities without converting to
// floating point or accepting Go rational, exponent or base-prefix notation.
package decimal

import (
	"math/big"
	"regexp"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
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

// Money reads a price in currency units, such as "0.0357". It returns nil for
// anything unreadable, because a missing price must never look like free.
func Money(currency, value string) *sharedv1.Money {
	amount, ok := Parse(value)
	if !ok || currency == "" {
		return nil
	}
	return FromRat(currency, amount)
}

// FromRat rounds to the nearest millionth.
func FromRat(currency string, amount *big.Rat) *sharedv1.Money {
	if amount == nil {
		return nil
	}
	scaled := new(big.Rat).Mul(amount, big.NewRat(1_000_000, 1))
	half := big.NewRat(1, 2)
	if scaled.Sign() < 0 {
		half.Neg(half)
	}
	scaled.Add(scaled, half)
	micros := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	if !micros.IsInt64() {
		return nil
	}
	return &sharedv1.Money{Currency: currency, Micros: micros.Int64()}
}

// Sum adds amounts of one currency. It returns nil when any part is missing or
// in another currency, so a total is never quietly short.
func Sum(parts ...*sharedv1.Money) *sharedv1.Money {
	if len(parts) == 0 {
		return nil
	}
	var total int64
	for _, part := range parts {
		if part == nil || part.GetCurrency() != parts[0].GetCurrency() {
			return nil
		}
		total += part.GetMicros()
	}
	return &sharedv1.Money{Currency: parts[0].GetCurrency(), Micros: total}
}

// Scale multiplies an amount, for a price per gigabyte or per hour.
func Scale(amount *sharedv1.Money, by *big.Rat) *sharedv1.Money {
	if amount == nil || by == nil {
		return nil
	}
	return FromRat(amount.GetCurrency(), new(big.Rat).Mul(big.NewRat(amount.GetMicros(), 1_000_000), by))
}
