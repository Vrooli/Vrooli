package shopping

import "nutrition-planner/internal/decimalx"

// CheckoutSubtotal returns the priced part of the trip in the requested
// currency. Unknown lines retain their labels so a cap cannot pass on a subtotal.
func CheckoutSubtotal(lines []Line, currency string) (decimalx.Decimal, []string, int) {
	total := decimalx.KnownInt(0)
	var unknown []string
	known := 0
	for _, line := range lines {
		amount := line.checkoutAmount
		sign, err := decimalx.Compare(amount, decimalx.KnownInt(0))
		switch {
		case err != nil, sign < 0, line.checkoutCurrency != "" && line.checkoutCurrency != currency:
			unknown = append(unknown, line.Label)
		default:
			total, _ = decimalx.Add(total, amount)
			known++
		}
	}
	return total, unknown, known
}
