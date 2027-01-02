package prose

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/prose-studio/v1/prose"
	_ "modernc.org/sqlite"
	internal "prose-studio/internal/prose"
)

func seedReadingDocument(t *testing.T, db *sql.DB, doc internal.Document) {
	t.Helper()
	raw, err := json.Marshal(doc)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO prose_documents(id,payload) VALUES(?,?)`, doc.ID, string(raw))
	require.NoError(t, err)
}

func TestConnectDocumentDiscoveryAndReading(t *testing.T) {
	db, err := sql.Open("sqlite", "file:handler-doc-reading?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	require.NoError(t, internal.EnsureSchema(db))

	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	seedReadingDocument(t, db, internal.Document{
		ID: "doc-old", Title: "Older draft", ProfileKey: "fixture-profile", Status: "draft",
		CreatedAt: base,
	})
	seedReadingDocument(t, db, internal.Document{
		ID: "doc-new", Title: "Newest assembled", ProfileKey: "fixture-profile", Status: "assembled",
		AssembledText: "First paragraph.\n\nSecond paragraph.",
		Outline:       []internal.OutlineSection{{Intent: "opening", Summary: "Set it up", TargetWords: 40}, {Intent: "close", Summary: "Land it", TargetWords: 30}},
		Coherence:     map[string]any{"cross_section_repetition": 0.12, "style_drift": 0.03, "verdict": map[string]any{"coherent": true}},
		Provenance: internal.DocumentProvenance{
			SectionCount: 2, WordCount: 4, TotalCostMicros: 4200, InputTokens: 30, OutputTokens: 20,
			Providers: []string{"local-provider"}, Models: []string{"local-model"},
		},
		CreatedAt: base.Add(time.Hour),
	})
	h := &handler{service: internal.NewWithGateway(db, nil)}

	t.Run("list returns newest first bounded and filtered over Connect [REQ:PS-P0-039]", func(t *testing.T) {
		response, err := h.ListDocuments(context.Background(), connect.NewRequest(&v1.ListDocumentsRequest{Limit: 1, Status: "assembled"}))
		require.NoError(t, err)
		documents := response.Msg.GetDocuments()
		require.Len(t, documents, 1)
		require.Equal(t, "doc-new", documents[0].GetId())
		require.Equal(t, "Newest assembled", documents[0].GetTitle())
		require.Equal(t, int32(2), documents[0].GetSectionCount())
		require.True(t, documents[0].GetCoherent())
	})

	t.Run("read returns prose outline coherence and provenance over Connect [REQ:PS-P0-039]", func(t *testing.T) {
		response, err := h.GetDocument(context.Background(), connect.NewRequest(&v1.GetDocumentRequest{Id: "doc-new"}))
		require.NoError(t, err)
		doc := response.Msg.GetDocument()
		require.Equal(t, "doc-new", doc.GetId())
		require.Equal(t, "First paragraph.\n\nSecond paragraph.", doc.GetAssembledText())
		require.Len(t, doc.GetOutline(), 2)
		require.Equal(t, "opening", doc.GetOutline()[0].GetIntent())
		require.Equal(t, true, doc.GetCoherence().AsMap()["verdict"].(map[string]any)["coherent"])
		require.Equal(t, int32(2), doc.GetDocumentProvenance().GetSectionCount())
		require.Equal(t, int64(4200), doc.GetDocumentProvenance().GetTotalCostMicros())
		require.Equal(t, []string{"local-provider"}, doc.GetDocumentProvenance().GetProviders())
		require.Equal(t, []string{"local-model"}, doc.GetDocumentProvenance().GetModels())

		_, err = h.GetDocument(context.Background(), connect.NewRequest(&v1.GetDocumentRequest{Id: "missing"}))
		require.Error(t, err)
		require.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	})
}
