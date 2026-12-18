//go:build lpbs_qualification

package journeytest

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ingestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest/ingest_v1connect"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
)

// The Treasury collaborator speaks to the real Money Ledger test fixture as
// Treasury's writer. LPBS only reads the resulting Treasury receipt.
type treasuryJourneyLedgerWriter struct {
	client ingestconnect.IngestServiceClient
	token  string
}

func newTreasuryJourneyLedgerWriter(fixture map[string]string) *treasuryJourneyLedgerWriter {
	return &treasuryJourneyLedgerWriter{
		client: ingestconnect.NewIngestServiceClient(http.DefaultClient, fixture["url"]),
		token:  fixture["treasury_token"],
	}
}

func (w *treasuryJourneyLedgerWriter) IngestSandboxCapture(ctx context.Context, event *sharedpb.MoneyEvent) (commerce.ServiceOrderLedgerReceipt, error) {
	req := connect.NewRequest(&ingestpb.IngestEventRequest{Event: event})
	req.Header().Set("Authorization", "Bearer "+w.token)
	response, err := w.client.IngestEvent(ctx, req)
	if err != nil {
		return commerce.ServiceOrderLedgerReceipt{}, err
	}
	posting, receipt := response.Msg.GetPosting(), response.Msg.GetReceipt()
	if posting.GetEvent().GetExternalId() != event.GetExternalId() || posting.GetId() == "" || receipt.GetId() == "" || receipt.GetStatus() != "succeeded" {
		return commerce.ServiceOrderLedgerReceipt{}, errors.New("Money Ledger did not accept the Treasury test capture")
	}
	return commerce.ServiceOrderLedgerReceipt{PostingID: posting.GetId(), ReceiptID: receipt.GetId(), ExternalID: event.GetExternalId(), Duplicate: response.Msg.GetDuplicate()}, nil
}
