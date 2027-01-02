// compare-proof independently audits an external proof term of a reviewed Lean target.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"math-research/internal/verify"
)

func main() {
	target := flag.String("target", "", "reviewed Lean target defining MathResearchTarget.Goal")
	candidate := flag.String("proof", "", "candidate Lean proof term")
	resource := flag.String("resource", "resource-mathlib", "installed Mathlib resource command")
	flag.Parse()
	result, err := compare(*target, *candidate, *resource)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if result.Verdict != "verified" {
		os.Exit(1)
	}
}

func compare(target, candidate, resource string) (verify.Comparison, error) {
	if target == "" || candidate == "" {
		return verify.Comparison{}, errors.New("both -target and -proof are required")
	}
	targetBytes, err := readSource(target)
	if err != nil {
		return verify.Comparison{}, err
	}
	candidateBytes, err := readSource(candidate)
	if err != nil {
		return verify.Comparison{}, err
	}
	return verify.New(resource).Compare(context.Background(), targetBytes, candidateBytes)
}

func readSource(path string) ([]byte, error) {
	source, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	return io.ReadAll(io.LimitReader(source, (1<<20)+1))
}
