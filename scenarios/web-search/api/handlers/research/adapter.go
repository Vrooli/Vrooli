package research

import (
	"errors"
	"math"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"

	"web-search/internal/evidence"
	internalresearch "web-search/internal/research"
)

func receiptToProto(r evidence.Receipt) *researchv1.GetEvidenceReceiptResponse {
	return &researchv1.GetEvidenceReceiptResponse{
		ReceiptId: r.ReceiptID, ObservationId: r.ObservationID, ProducerExecutionId: r.ProducerExecutionID,
		OriginalUrl: r.URL, FinalUrl: r.FinalURL, RedirectUrls: r.RedirectURLs, RetrievedAt: r.RetrievedAt.UTC().Format(time.RFC3339Nano),
		ContentSha256: r.ContentHash, ArtifactId: r.ArtifactID, ExtractionRevision: r.ExtractionRevision,
		Retention: r.Retention, FailureCode: r.FailureCode,
	}
}

func passageToProto(p evidence.Passage) (*researchv1.GetEvidencePassageResponse, error) {
	if p.StartByte < 0 || p.EndByte < p.StartByte || p.EndByte > evidence.MaxContentBytes || len(p.Content) > evidence.MaxPassageBytes {
		return nil, connect.NewError(connect.CodeInternal, errors.New("stored evidence passage violates bounds"))
	}
	return &researchv1.GetEvidencePassageResponse{PassageId: p.PassageID, ReceiptId: p.ReceiptID, StartByte: int32(p.StartByte), EndByte: int32(p.EndByte), Content: p.Content, ContentSha256: p.Hash}, nil
}

// briefToProto projects an internal research Brief onto the wire shape.
func briefToProto(b internalresearch.Brief) *researchv1.Brief {
	out := &researchv1.Brief{
		Query:   b.Query,
		Level:   b.Level,
		Summary: b.Summary,
	}
	for _, c := range b.Citations {
		if c.ResultIndex < 0 || c.ResultIndex > math.MaxInt32 {
			continue
		}
		out.Citations = append(out.Citations, &researchv1.Citation{
			ResultIndex: int32(c.ResultIndex),
			Url:         c.URL,
			Title:       c.Title,
			RetrievedAt: c.RetrievedAt.UTC().Format(time.RFC3339Nano),
		})
	}
	return out
}

// rfc3339ToProto parses an RFC3339 timestamp string into a proto timestamp,
// returning nil for an empty/unparseable value.
func rfc3339ToProto(s string) *timestamppb.Timestamp {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil
	}
	return timestamppb.New(t)
}
