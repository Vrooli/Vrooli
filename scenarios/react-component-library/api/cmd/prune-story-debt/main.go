// prune-story-debt deletes the entries of library/story-gate-debt.json that no
// story gate matches any more: the finding was fixed, or the asset published a
// newer release (debt is bound to the release it was measured on). It only ever
// removes entries; a new finding must meet the gate, not join the list. A
// publish already retires the debt of the asset it released; this is the repair
// tool for a list that drifted out of band. Run it from the api directory:
//
//	go run ./cmd/prune-story-debt
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"react-component-library/internal/components"
	"react-component-library/internal/gates"
)

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	// <repo>/scenarios/react-component-library/api -> <repo>
	root := filepath.Clean(filepath.Join(cwd, "..", "..", ".."))
	// A publish retires its own entries under the library mutation lock; so does
	// this, or a prune running beside a publish could write back an entry the
	// publish had just retired.
	_, release, err := components.AcquireLibraryMutation(context.Background(), filepath.Join(root, "scenarios", "react-component-library", "library"))
	if err != nil {
		fatal(err)
	}
	defer release()
	removed, err := gates.PruneStoryGateDebt(root)
	if err != nil {
		fatal(err)
	}
	if len(removed) == 0 {
		fmt.Println("story-gate-debt.json: every entry still matches a finding")
		return
	}
	fmt.Printf("story-gate-debt.json: removed %d entries that match no finding:\n", len(removed))
	for _, entry := range removed {
		fmt.Println("  " + entry)
	}
	fmt.Println("story-gate-debt.max now holds the new entry count")
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "prune-story-debt:", err)
	os.Exit(1)
}
