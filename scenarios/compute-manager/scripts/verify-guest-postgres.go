//go:build compute_qualification

// Verify the local resource before staging any PostgreSQL code into guest
// media. The test harness never resolves or acquires a missing artifact.
package main

import (
	"log"
	"os"

	"github.com/vrooli/binaryfetch"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("expected local PostgreSQL tree and managed-service digest")
	}
	if err := binaryfetch.VerifyArtifact(os.Args[1], "dir", os.Args[2]); err != nil {
		log.Fatal(err)
	}
}
