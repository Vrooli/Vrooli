//go:build lpbs_qualification

package commerce

import (
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/bundle"
)

// TestVerificationGuestDelivery uses only a fresh guest process, synthetic
// buyer and fixture. The peer and ephemeral role are supplied over stdin.
func TestVerificationGuestDelivery(t *testing.T) {
	if os.Getenv("VROOLI_VERIFICATION_GUEST_LPBS") != "1" || os.Getenv("VROOLI_DEDICATED_VERIFICATION_JOURNEY") != "1" {
		t.Skip("use Compute Manager verification-guest")
	}
	var peer struct{ URL, Certificate, Token string }
	require.NoError(t, json.NewDecoder(io.LimitReader(os.Stdin, 16<<10)).Decode(&peer))
	runner, err := NewDedicatedWebsiteVerification(peer.URL, verificationTestToken(peer.Token), []byte(peer.Certificate))
	require.NoError(t, err)
	ctx := t.Context()
	require.Equal(t, verification.Capacity{Status: "ready", Slots: 1, Available: 1}, runner.Capacity(ctx))
	input := verification.Input{URL: "fixture://healthy", Profile: "standard", ExpectText: "Ready", Interaction: &verification.Interaction{Click: "Show details", ExpectText: "Details"}}
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	order := ServiceOrder{ID: "bf784bb7-18b7-46d4-835b-0818620fbb33", JobID: "8da3e454-0509-40a0-9eab-f23d8a9610b4", State: ServiceOrderAuthorized, AuthorizationID: "fixture", Mode: serviceOrderSandboxMode, OfferID: WebsiteVerificationOffer, OfferVersion: 1, JobInput: raw}
	digest := serviceOrderBuyerDigest(strings.Repeat("f", 64))
	require.NoError(t, order.bindSite(digest))
	out, err := runner.Verify(ctx, order)
	require.NoError(t, err)
	require.True(t, out.Passed)
	require.NotNil(t, out.Report)
	report, images, err := bundle.Read(out.Report.ZIP, input, out.ReceiptID, digest)
	require.NoError(t, err)
	require.Equal(t, verification.Passed, report.Status)
	require.Len(t, report.Checks, 14)
	require.Len(t, images, 2)
	require.Zero(t, report.ProviderCostMicros)
	retry, err := runner.Verify(ctx, order)
	require.NoError(t, err)
	require.Equal(t, out.ResultSHA256, retry.ResultSHA256)
	require.NoError(t, runner.ReleaseWorkerEvidence(ctx, order.ID, order.JobID, digest))
	require.NoError(t, runner.ReleaseWorkerEvidence(ctx, order.ID, order.JobID, digest))
	denied, err := runner.Verify(ctx, order)
	require.True(t, err != nil || !denied.Passed)
	require.Nil(t, denied.Report)
	t.Log("READY LPBS pinned checkout, 14 checks, 2 JPEGs, verified ZIP, zero provider cost, exact replay, idempotent erase and replay denial")
}
