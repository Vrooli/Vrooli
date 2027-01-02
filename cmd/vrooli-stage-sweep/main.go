// Command vrooli-stage-sweep performs low-priority maintenance of local CLI
// build scratch from a checkout root without competing for the refresh lock.
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/vrooli/vrooli/internal/setup"
)

var scenarioSweep func(string, bool, func(string, int64)) error

func main() {
	if scenarioSweep != nil && (len(os.Args) == 2 || len(os.Args) == 3 && os.Args[2] == "--apply") && os.Args[1] == "--scenario-snapshots" {
		if _, err := os.Stat("cmd/vrooli/main.go"); err != nil {
			log.Fatal(err)
		}
		apply := len(os.Args) == 3
		var total int64
		count := 0
		err := scenarioSweep(".", apply, func(path string, size int64) { fmt.Println(size, path); count++; total += size })
		fmt.Printf("scenario snapshots apply=%t count=%d allocated_bytes=%d\n", apply, count, total)
		if err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "--apply" {
		log.Fatal("usage: vrooli-stage-sweep --apply or --scenario-snapshots [--apply] on Linux (from the Vrooli checkout root)")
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
