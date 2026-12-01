package cost

import (
	"regexp"
	"strings"

	"nutrition-planner/internal/decimalx"
)

var receiptCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// ParseReceiptPrice accepts an amount paired with an explicit currency code.
func ParseReceiptPrice(price string) (decimalx.Decimal, string) {
	parts := strings.Fields(price)
	if len(parts) != 2 {
		return decimalx.Unknown, ""
	}
	number, currency := parts[0], parts[1]
	if receiptCurrency.MatchString(number) {
		number, currency = currency, number
	}
	if !receiptCurrency.MatchString(currency) || currency == "XXX" || currency == "XTS" || len(number) > 32 || strings.HasPrefix(number, "-") {
		return decimalx.Unknown, ""
	}
	amount, err := decimalx.Parse(number)
	if err != nil || amount.IsUnknown() {
		return decimalx.Unknown, ""
	}
	return amount, currency
}
