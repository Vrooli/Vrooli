// Command rank-models reads a shortlist request from stdin and writes a
// versioned receipt. It performs no network, acquisition, or runtime calls.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"

	"audio-tools/internal/modelcatalog"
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
	var request modelcatalog.ShortlistRequest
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
	results, err := modelcatalog.Default().Shortlist(request, func(model modelcatalog.Model, host modelcatalog.Platform) (modelcatalog.ArtifactFacts, error) {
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
		Policy                string                        `json:"policy"`
		Request               modelcatalog.ShortlistRequest `json:"request"`
		Results               []modelcatalog.ShortlistEntry `json:"results"`
		NumericVerifier       string                        `json:"numeric_verifier,omitempty"`
		VerifiedLocalEvidence *int                          `json:"verified_local_evidence,omitempty"`
	}{modelcatalog.ShortlistPolicyVersion, request, results, verifier, verified})
}
