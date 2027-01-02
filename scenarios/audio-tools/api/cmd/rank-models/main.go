// Command rank-models reads a shortlist request from stdin and writes a
// versioned receipt. It performs no network, acquisition, or runtime calls.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"audio-tools/cmd/rank-models/shortlist"
	"audio-tools/internal/catalog"
)

func main() {
	root := flag.String("repo-root", "../../..", "Vrooli checkout containing resource owner manifests")
	lean := flag.String("verify-with-lean", "", "Lean executable used to independently replay numeric ranking")
	evidenceRoot := flag.String("evidence-root", "", "verify file results against SHA-256 inside this directory")
	flag.Parse()
	if err := run(os.Stdin, os.Stdout, *root, *lean, *evidenceRoot); err != nil {
		fmt.Fprintln(os.Stderr, "rank-models:", err)
		os.Exit(1)
	}
}

func run(input io.Reader, output io.Writer, root, lean, evidenceRoot string) error {
	decoder := json.NewDecoder(input)
	decoder.DisallowUnknownFields()
	var request shortlist.ShortlistRequest
	if err := decoder.Decode(&request); err != nil {
		return err
	}
	var trailing json.RawMessage
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("expected exactly one shortlist request")
	}
	var verified *int
	if evidenceRoot != "" {
		count, err := verifyLocalEvidence(evidenceRoot, request.Evidence)
		if err != nil {
			return err
		}
		verified = &count
	}
	results, err := shortlist.Rank(catalog.DefaultModels(), request, func(model catalog.Model, host catalog.Platform) (shortlist.ArtifactFacts, error) {
		return artifactFacts(root, model, host)
	})
	if err != nil {
		return err
	}
	var verifier string
	if lean != "" {
		if err := verifyNumericRanking(lean, root, request, results); err != nil {
			return err
		}
		verifier = "Lean numeric ordering and gates"
	}
	return json.NewEncoder(output).Encode(struct {
		Policy                string                     `json:"policy"`
		Request               shortlist.ShortlistRequest `json:"request"`
		Results               []shortlist.ShortlistEntry `json:"results"`
		NumericVerifier       string                     `json:"numeric_verifier,omitempty"`
		VerifiedLocalEvidence *int                       `json:"verified_local_evidence,omitempty"`
	}{shortlist.ShortlistPolicyVersion, request, results, verifier, verified})
}
