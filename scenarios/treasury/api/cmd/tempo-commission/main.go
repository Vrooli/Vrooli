// Command tempo-commission stages the local direct adapter. It neither
// creates a wallet grant nor requests a payment.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"treasury/internal/rail/mpp"
)

func main() {
	if len(os.Args) != 2 || (os.Args[1] != "enable" && os.Args[1] != "disable") {
		log.Fatal("from treasury/api run go run ./cmd/tempo-commission enable|disable")
	}
	exe, err := filepath.Abs("treasury-api")
	if err != nil {
		log.Fatal(err)
	}
	if info, err := os.Lstat(exe); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0100 == 0 {
		log.Fatal("run from the installed treasury/api directory")
	}
	if err := mpp.ConfigureLocal(exe, os.Args[1] == "enable"); err != nil {
		log.Fatal(err)
	}
	fmt.Println("Local direct adapter preference saved. Restart Treasury and check treasury rail tempo-status. No payment or grant requested.")
}
