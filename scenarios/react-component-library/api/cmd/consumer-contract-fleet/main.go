package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"react-component-library/internal/consumercontract"
)

func main() {
	root := flag.String("repo", "", "repository root")
	flag.Parse()
	repoRoot := *root
	if repoRoot == "" {
		var err error
		repoRoot, err = filepath.Abs(filepath.Join("..", "..", ".."))
		if err != nil {
			fail(err)
		}
	}
	report, err := consumercontract.ScanFleet(repoRoot)
	if err != nil {
		fail(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
		fail(err)
	}
}

func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(1) }
