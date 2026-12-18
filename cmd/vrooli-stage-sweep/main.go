// Command vrooli-stage-sweep performs low-priority maintenance of local CLI
// build scratch from a checkout root without competing for the refresh lock.
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/vrooli/vrooli/internal/setup"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "--apply" {
		log.Fatal("usage: vrooli-stage-sweep --apply (from the Vrooli checkout root)")
	}
	if _, err := os.Stat("cmd/vrooli/main.go"); err != nil {
		log.Fatal(err)
	}
	n := 0
	err := setup.SweepLocalCLIStages(".", func(path string) {
		n++
		fmt.Println(path)
	})
	fmt.Printf("swept %d stale stages\n", n)
	if err != nil {
		log.Fatal(err)
	}
}
