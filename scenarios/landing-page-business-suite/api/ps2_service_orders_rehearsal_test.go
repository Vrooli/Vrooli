//go:build lpbs_rehearsal

package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
)

func TestPS2RehearsalFileVerifierBindsDurableJobAndOffer(t *testing.T) {
	root := t.TempDir()
	verifier, err := serviceorders.NewRehearsalFileVerifier(root)
	if err != nil {
		t.Fatal(err)
	}
	input := json.RawMessage(`{"sector":"Apple FY2026 public filings"}`)
	artifact := serviceorders.FileDeliveryManifest{
		JobID: "job-1", OfferID: "company-market-scan", OfferVersion: 1,
		JobInput: input,
		Report:   "# Test Scan\n\n## Scope\nApple FY2026 public filings. This test report summarizes a company filing and identifies the bounds of the supplied evidence.\n\n## Source\nhttps://www.sec.gov/Archives/edgar/data/example/filing.htm\n\n## Not checked\nCompetitor filings, forward estimates, market share, and analyst interpretation.\n",
	}
	write := func(value serviceorders.FileDeliveryManifest) {
		t.Helper()
		raw, marshalErr := json.Marshal(value)
		if marshalErr != nil {
			t.Fatal(marshalErr)
		}
		if writeErr := os.WriteFile(filepath.Join(root, value.JobID+".json"), raw, 0o600); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	write(artifact)
	order := commerce.ServiceOrder{ID: "order-1", JobID: "job-1", OfferID: "company-market-scan", OfferVersion: 1, JobInput: input}
	first, err := verifier.Verify(context.Background(), order)
	if err != nil || !first.Passed || first.ReceiptID == "" {
		t.Fatalf("Verify() = %+v, %v; want bound valid artifact", first, err)
	}
	replay, err := verifier.Verify(context.Background(), order)
	if err != nil || replay != first {
		t.Fatalf("same artifact replay = %+v, %v; want same receipt %+v", replay, err, first)
	}
	order.VerificationID = first.ReceiptID
	order.State = commerce.ServiceOrderReconciled
	result, err := verifier.ReadResult(context.Background(), order)
	if err != nil || result.Format != "markdown" || string(result.Body) != artifact.Report {
		t.Fatalf("verified result = %+v, %v; want the order-bound Markdown artifact", result, err)
	}
	artifact.JobInput = json.RawMessage(`{"sector":"changed input"}`)
	write(artifact)
	changed, err := verifier.Verify(context.Background(), order)
	if err != nil || changed.Passed || changed.ReceiptID == first.ReceiptID {
		t.Fatalf("changed-input artifact = %+v, %v; want failed distinct verification receipt", changed, err)
	}
}

func TestPS2RehearsalFileVerifierRejectsSymlinks(t *testing.T) {
	root := t.TempDir()
	verifier, err := serviceorders.NewRehearsalFileVerifier(root)
	if err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "artifact.json")
	if err := os.WriteFile(outside, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "job-1.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := verifier.Verify(context.Background(), commerce.ServiceOrder{JobID: "job-1"}); err == nil {
		t.Fatal("symlink delivery artifact was accepted")
	}
}

func TestPS2RehearsalFileVerifierBindsWorkbookBytesToManifest(t *testing.T) {
	root := t.TempDir()
	verifier, err := serviceorders.NewRehearsalFileVerifier(root)
	if err != nil {
		t.Fatal(err)
	}
	var body bytes.Buffer
	archive := zip.NewWriter(&body)
	for _, part := range []string{"[Content_Types].xml", "xl/workbook.xml"} {
		if _, err := archive.Create(part); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	order := commerce.ServiceOrder{ID: "order-1", JobID: "job-1", OfferID: "private-test-offer", OfferVersion: 1, JobInput: json.RawMessage(`{"file":"sample.csv"}`)}
	digest := fmt.Sprintf("%x", sha256.Sum256(body.Bytes()))
	manifest, err := json.Marshal(serviceorders.FileDeliveryManifest{
		JobID: order.JobID, OfferID: order.OfferID, OfferVersion: order.OfferVersion, JobInput: order.JobInput, WorkbookSHA256: digest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, order.JobID+".json"), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	workbookPath := filepath.Join(root, order.JobID+".xlsx")
	if err := os.WriteFile(workbookPath, body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	verified, err := verifier.Verify(t.Context(), order)
	if err != nil || !verified.Passed || verified.ResultSHA256 != digest || verified.ReceiptID == "" {
		t.Fatalf("verified workbook = %+v, %v", verified, err)
	}
	order.State, order.VerificationID = commerce.ServiceOrderReconciled, verified.ReceiptID
	result, err := verifier.ReadResult(t.Context(), order)
	if err != nil || result.Format != "xlsx" || !bytes.Equal(result.Body, body.Bytes()) {
		t.Fatalf("verified workbook delivery = %s format, %d bytes, error %v", result.Format, len(result.Body), err)
	}
	if err := os.WriteFile(workbookPath, append(body.Bytes(), 0), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := verifier.ReadResult(t.Context(), order); err == nil || len(result.Body) != 0 {
		t.Fatalf("changed workbook remained deliverable: %d bytes, error %v", len(result.Body), err)
	}
}

func TestRehearsalCannotRunWithProductionSignals(t *testing.T) {
	t.Setenv("VROOLI_ENVIRONMENT", "development")
	t.Setenv("LPBS_ENVIRONMENT", "test")
	t.Setenv("STRIPE_MODE", "test")
	t.Setenv("VROOLI_RUNTIME_RELEASE_ID", "")
	t.Setenv("LPBS_SERVICE_ORDER_TEST_MODE", "1")
	if err := validateRehearsalEnvironment(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ key, value string }{
		{"VROOLI_ENVIRONMENT", " Production "}, {"LPBS_ENVIRONMENT", "PROD"},
		{"VROOLI_ENVIRONMENT", "staging"}, {"LPBS_ENVIRONMENT", "unknown"},
		{"STRIPE_MODE", "live"}, {"STRIPE_MODE", "invalid"}, {"VROOLI_RUNTIME_RELEASE_ID", "release"},
	} {
		t.Run(tc.key+"="+tc.value, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			blocked := validateRehearsalEnvironment()
			if blocked == nil {
				t.Fatal("rehearsal accepted a production or ambiguous mode")
			}
			if err := configurePS2ServiceOrders(nil); err == nil || err.Error() != blocked.Error() {
				t.Fatal("checkout reached configuration before validating the rehearsal")
			}
			if _, err := openLPBSRehearsalAuthority(); err == nil || err.Error() != blocked.Error() {
				t.Fatal("credential path reached before validating the rehearsal")
			}
		})
	}
}

func TestRehearsalOriginsAreLocal(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:41000": true, "https://[::1]:443/": true,
		"https://example.invalid": false, "http://localhost": false, "http://user@127.0.0.1": false,
		"https://127.0.0.1/private": false, "https://127.0.0.1?route": false, "http://10.0.0.1": false,
	} {
		if got := localRehearsalOrigin(raw); got != want {
			t.Errorf("origin %q got %t", raw, got)
		}
	}
}
