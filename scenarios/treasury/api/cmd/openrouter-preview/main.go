// Command openrouter-preview retries only the unsigned quote for one order.
// It never sends a payment credential or returns an authentication challenge.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"treasury/internal/rail/openrouter"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "supply the existing unpaid order UUID")
		os.Exit(2)
	}
	a, err := credentialauthority.Default()
	if err != nil {
		fail("credential store unavailable")
	}
	key, err := a.Resolve("vrooli/treasury/openrouter-billing", "value")
	switch {
	case errors.Is(err, credentialauthority.ErrUnconfigured), err == nil && key == "":
		fail("no billing key is stored yet")
	case errors.Is(err, credentialauthority.ErrProviderAbsent):
		fail("this computer has no credential store")
	case errors.Is(err, credentialauthority.ErrProviderUnavailable):
		fail("the credential store does not answer or is locked")
	case err != nil:
		fail("the billing key cannot be read")
	}
	if err := openrouter.Preview(context.Background(), os.Args[1], key, time.Now); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Unpaid quote matches the 10.50 OUSD Treasury rail")
}

// fail says why, never with the key or the store's own message.
func fail(why string) {
	fmt.Fprintln(os.Stderr, why)
	os.Exit(1)
}
