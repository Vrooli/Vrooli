package commerce

import "net/url"

// CheckoutTax configures address collection and tax calculation together.
// No calculator is selected unless the composition boundary supplies one.
type CheckoutTax interface {
	Configure(values url.Values, existingCustomer bool)
}

type StripeAutomaticTax struct{}

func (StripeAutomaticTax) Configure(values url.Values, existingCustomer bool) {
	values.Set("automatic_tax[enabled]", "true")
	values.Set("billing_address_collection", "required")
	if existingCustomer {
		values.Set("customer_update[address]", "auto")
	}
}
