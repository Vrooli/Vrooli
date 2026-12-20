// Command openrouter-preview retries only the unsigned quote for one order.
// It never sends a payment credential or returns an authentication challenge.
package main

import (
	"context"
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
		fmt.Fprintln(os.Stderr, "credential store unavailable")
		os.Exit(1)
	}
	key, err := a.Resolve("vrooli/treasury/openrouter-billing", "value")
	if err != nil || key == "" {
		fmt.Fprintln(os.Stderr, "billing key unavailable")
		os.Exit(1)
	}
	if err := openrouter.Preview(context.Background(), os.Args[1], key, time.Now); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("Unpaid quote matches the 10.50 OUSD Treasury rail")
}
