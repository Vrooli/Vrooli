// check-candidate checks one scientific candidate using a pinned local verifier.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"

	"math-research/internal/verify"
)

func main() {
	problem := flag.String("problem", "", "registered problem ID (PHYS-0001)")
	candidate := flag.String("candidate", "", "JSON candidate path")
	checker := flag.String("verifier", "", "local copy of the pinned verifier from "+verify.PHYS0001VerifierURL)
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := check(ctx, *problem, *candidate, *checker)
	stop()
	os.Exit(code)
}

func check(ctx context.Context, problem, candidate, checker string) int {
	if problem == "" || candidate == "" || checker == "" || flag.NArg() != 0 {
		flag.Usage()
		return 2
	}
	data, err := readInput(candidate, verify.MaxCandidateBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	source, err := readInput(checker, verify.MaxVerifierBytes)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	receipt, err := verify.CheckUnsolvedScienceCandidate(ctx, problem, data, source)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := json.NewEncoder(os.Stdout).Encode(receipt); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if receipt.Verdict == "rejected" {
		return 1
	}
	return 0
}

func readInput(path string, maximum int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maximum {
		return nil, fmt.Errorf("%s must be a regular file of at most %d bytes", path, maximum)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maximum+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maximum {
		return nil, fmt.Errorf("%s exceeds %d bytes", path, maximum)
	}
	return data, nil
}
