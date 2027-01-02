//go:build e2e

package main

import (
	"fmt"
	"os"
	"testing"

	"github.com/vrooli/api-core/boottest"
)

// Verify this API entry point serves its own healthy response and terminates.
// boottest owns process setup, isolated storage, deadlines, and diagnostics.
func TestE2E_BinaryBootsAndServesHealth(t *testing.T) {
	boottest.Run(t, boottest.Config{Service: "search-hub-api", Variant: fmt.Sprintf("boot-test-%d", os.Getpid())})
}
