package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/vrooli/cli-core/cliapp"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
)

const maxBundleBytes = 10 << 20

func exportProof(ctx cliapp.OperationContext) (*researchv1.ExportProofResponse, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.ExportProof, &researchv1.ExportProofRequest{
		ProblemId: ctx.Positional("problem-id"), ReceiptId: ctx.Positional("receipt-id"), ReviewNote: ctx.Flag("review-note"),
	})
	if err != nil {
		return nil, err
	}
	if response.Sha256 == "" {
		return nil, fmt.Errorf("exported proof has no SHA-256 digest")
	}
	if err := checkBundle(response.Bundle, response.Sha256); err != nil {
		return nil, fmt.Errorf("validate exported proof: %w", err)
	}
	path := ctx.Flag("output")
	if err := writeBundle(path, response.Bundle); err != nil {
		return nil, fmt.Errorf("write proof export %q: %w", path, err)
	}
	return response, nil
}

func renderExportProofJSON(ctx cliapp.RunContext, response *researchv1.ExportProofResponse) error {
	return json.NewEncoder(ctx.Stdout()).Encode(map[string]string{
		"output": ctx.Flag("output"), "sha256": response.Sha256,
	})
}

func replayProofExport(ctx cliapp.OperationContext) (*researchv1.ProofReceipt, error) {
	file, err := os.Open(ctx.Flag("bundle"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	bundle, err := io.ReadAll(io.LimitReader(file, maxBundleBytes+1))
	if err != nil {
		return nil, err
	}
	if err := checkBundle(bundle, ctx.Flag("sha256")); err != nil {
		return nil, err
	}
	response, err := call(ctx, researchconnect.MathResearchServiceClient.ReplayExport, &researchv1.ReplayExportRequest{Bundle: bundle})
	return response.GetReceipt(), err
}

func checkBundle(bundle []byte, expectedSHA256 string) error {
	if len(bundle) == 0 || len(bundle) > maxBundleBytes {
		return fmt.Errorf("proof bundle must be non-empty and at most %d bytes", maxBundleBytes)
	}
	if expectedSHA256 != "" {
		actual := sha256.Sum256(bundle)
		if hex.EncodeToString(actual[:]) != expectedSHA256 {
			return fmt.Errorf("proof bundle SHA-256 does not match %q", expectedSHA256)
		}
	}
	return nil
}

// A completed file becomes visible only after it has been written and synced.
// Linking keeps an existing artifact safe if writers choose the same path.
func writeBundle(path string, bundle []byte) error {
	staged, err := os.CreateTemp(filepath.Dir(path), ".math-research-proof-*")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	defer staged.Close()
	if _, err := staged.Write(bundle); err != nil {
		return err
	}
	if err := staged.Sync(); err != nil {
		return err
	}
	if err := staged.Close(); err != nil {
		return err
	}
	return os.Link(staged.Name(), path)
}

func recordProofProvenance(ctx cliapp.OperationContext) (*researchv1.ProofProvenanceEvent, error) {
	response, err := call(ctx, researchconnect.MathResearchServiceClient.RecordProofProvenance, &researchv1.RecordProofProvenanceRequest{
		ProblemId: ctx.Positional("problem-id"), ReceiptId: ctx.Positional("receipt-id"), Destination: ctx.Flag("destination"),
		State: ctx.Flag("state"), Evidence: ctx.Flag("evidence"),
	})
	return response.GetEvent(), err
}

func getProofStatus(ctx cliapp.OperationContext) (*researchv1.GetProofStatusResponse, error) {
	return call(ctx, researchconnect.MathResearchServiceClient.GetProofStatus, &researchv1.GetProofStatusRequest{
		ProblemId: ctx.Positional("problem-id"), ReceiptId: ctx.Positional("receipt-id"),
	})
}

func renderProofStatus(_ cliapp.OperationContext, status *researchv1.GetProofStatusResponse) cliapp.ListReport {
	results := []string{"Statement review pending"}
	if review := status.GetStatementReview(); review != nil {
		results[0] = "Statement reviewed by " + review.Reviewer
	}
	if len(status.ExternalProvenance) == 0 {
		results = append(results, "No external evidence recorded")
	}
	for _, event := range status.ExternalProvenance {
		results = append(results, fmt.Sprintf("%s at %s (%s)", event.State, event.Destination, event.Evidence))
	}
	return cliapp.ListReport{Summary: receiptSummary(status.Receipt), Results: results}
}
