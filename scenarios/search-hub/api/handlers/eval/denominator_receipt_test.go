package eval

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	"google.golang.org/protobuf/types/known/timestamppb"

	internaleval "search-hub/internal/eval"
)

type receiptReader struct {
	entry *journalv1.Entry
}

func (r receiptReader) GetEntry(_ context.Context, request *connect.Request[journalv1.GetEntryRequest]) (*connect.Response[journalv1.GetEntryResponse], error) {
	if request.Msg.GetId() != r.entry.GetId() || request.Msg.GetScope() != denominatorReviewScope {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("unknown receipt"))
	}
	return connect.NewResponse(&journalv1.GetEntryResponse{Entry: r.entry}), nil
}

func TestIndependentDenominatorReviewRequiresVerifiedHumanReceipt(t *testing.T) {
	suite := &evalv1.EvalSuite{SuiteId: "provider.suite", ProviderId: "provider", Cases: []*evalv1.EvalCase{
		{CaseId: "positive", Query: "fixture question", ExpectIds: []string{"source-id"}},
	}}
	template, err := internaleval.BuildIndependentReviewTemplate(suite)
	require.NoError(t, err)
	positive := template.Cases[0]
	body, err := json.Marshal(internaleval.IndependentReviewReceipt{
		SchemaVersion: template.SchemaVersion, SuiteID: template.SuiteID, ProviderID: template.ProviderID,
		CorpusSHA256: template.CorpusSHA256, ReviewerID: "reviewer",
		Cases: []internaleval.IndependentReviewReceiptCase{{
			CaseID: positive.CaseID, QuerySHA256: positive.QuerySHA256, ExpectedIDs: positive.ExpectedIDs,
			Sources: []internaleval.IndependentReviewIDSource{{
				ExpectedID: "source-id", SourceURI: "source-ledger://entries/source-id", SourceSHA256: strings.Repeat("a", 64),
			}},
		}},
	})
	require.NoError(t, err)
	uri := fmt.Sprintf("source-ledger://entries/receipt?scope=%s&sha256=%x", denominatorReviewScope, sha256.Sum256(body))
	for _, test := range []struct {
		name, kind, status, actorID, message string
	}{
		{name: "verified human", kind: "human", status: "verified", actorID: "reviewer"},
		{name: "similarly named verified agent", kind: "agent", status: "verified", actorID: "reviewer", message: "independent human attribution"},
		{name: "unsigned operator", kind: "operator", status: "absent", message: "independent human attribution"},
		{name: "unverified human", kind: "human", status: "absent", actorID: "reviewer", message: "requires a verified Source Ledger actor"},
		{name: "mismatched human", kind: "human", status: "verified", actorID: "another-reviewer", message: "reviewer_id must match"},
	} {
		t.Run(test.name, func(t *testing.T) {
			entry := &journalv1.Entry{
				Id: "receipt", Kind: denominatorReviewKind, Body: string(body), CreatedAt: timestamppb.New(time.Now()),
				Attribution: &journalv1.Attribution{ActorId: test.actorID, ActorKind: test.kind, VerificationStatus: test.status},
			}
			verifier := &independentDenominatorReviewVerifier{reader: receiptReader{entry: entry}}
			err := verifier.VerifyIndependentDenominatorReview(context.Background(), suite, "reviewer", uri)
			if test.message == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, test.message)
			}
		})
	}
}
