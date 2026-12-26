// Package amount reads and writes money the way a person types it.
package amount

import (
	"fmt"
	"math/big"
	"strings"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

const micros = 1_000_000

// Parse reads "50" or "12.50" exactly. It refuses signs, exponents and
// anything finer than a millionth.
func Parse(value, currency string) (*sharedv1.Money, error) {
	value, currency = strings.TrimSpace(value), strings.ToUpper(strings.TrimSpace(currency))
	if len(currency) != 3 {
		return nil, fmt.Errorf("%q is not a currency, such as USD", currency)
	}
	if value == "" || strings.Trim(value, "0123456789.") != "" {
		return nil, fmt.Errorf("%q is not an amount, such as 12.50", value)
	}
	number, ok := new(big.Rat).SetString(value)
	if !ok {
		return nil, fmt.Errorf("%q is not an amount, such as 12.50", value)
	}
	number.Mul(number, big.NewRat(micros, 1))
	if !number.IsInt() || !number.Num().IsInt64() {
		return nil, fmt.Errorf("%s is too fine or too large", value)
	}
	return &sharedv1.Money{Currency: currency, Micros: number.Num().Int64()}, nil
}

// Text writes an amount with two decimals, or "not known".
func Text(m *sharedv1.Money) string {
	if m == nil {
		return "not known"
	}
	return big.NewRat(m.GetMicros(), micros).FloatString(2) + " " + m.GetCurrency()
}
