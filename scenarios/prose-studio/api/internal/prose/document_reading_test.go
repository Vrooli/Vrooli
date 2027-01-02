package prose

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDocumentDiscoveryAndReading(t *testing.T) {
	t.Run("listing is newest first bounded and status filterable [REQ:PS-P0-039]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
		for i := 0; i < 205; i++ {
			status := "draft"
			if i%2 == 0 {
				status = "assembled"
			}
			doc := Document{ID: fmt.Sprintf("doc-%03d", i), Title: fmt.Sprintf("Title %03d", i), ProfileKey: "listing", Status: status, CreatedAt: base.Add(time.Duration(i) * time.Minute), Outline: []OutlineSection{{Intent: "one", Summary: "one", TargetWords: 10}}}
			require.NoError(t, s.saveJSON(ctx, "prose_documents", doc.ID, doc))
		}
		bounded, err := s.ListDocuments(ctx, 1000, "")
		require.NoError(t, err)
		require.Len(t, bounded, maxDocumentListLimit)
		require.Equal(t, "doc-204", bounded[0].ID, "newest insertion is first")
		require.Equal(t, "Title 204", bounded[0].Title)
		require.False(t, bounded[0].CreatedAt.IsZero())

		limited, err := s.ListDocuments(ctx, 3, "")
		require.NoError(t, err)
		require.Len(t, limited, 3)
		require.Equal(t, "doc-204", limited[0].ID)
		require.Equal(t, "doc-203", limited[1].ID)

		assembled, err := s.ListDocuments(ctx, 5, "ASSEMBLED")
		require.NoError(t, err)
		require.Len(t, assembled, 5)
		for _, summary := range assembled {
			require.Equal(t, "assembled", summary.Status)
		}
		none, err := s.ListDocuments(ctx, 5, "archived")
		require.NoError(t, err)
		require.Empty(t, none)
	})

	t.Run("read returns prose outline coherence and provenance by id [REQ:PS-P0-039]", func(t *testing.T) {
		s, _ := newTestService(t)
		ctx := context.Background()
		_, err := s.CreateProfile(ctx, Profile{Key: "reading-039", Sampler: Sampler{Kind: samplerDirect, K: 1}, Budget: Budget{MaxOutputTokens: 128}, Composition: CompositionPolicy{SectionCount: 3}})
		require.NoError(t, err)
		created, err := s.CreateDocument(ctx, Document{Title: "Readable article", ProfileKey: "reading-039"}, nil)
		require.NoError(t, err)

		read, err := s.GetDocument(ctx, created.ID)
		require.NoError(t, err)
		require.Equal(t, created.ID, read.ID)
		require.NotEmpty(t, read.AssembledText)
		require.Len(t, read.Outline, 3)
		require.NotNil(t, read.Coherence)
		require.Equal(t, 3, read.Provenance.SectionCount)
		require.Greater(t, read.Provenance.TotalCostMicros, int64(0))
		require.NotEmpty(t, read.Provenance.Providers)
		require.NotEmpty(t, read.Provenance.Models)

		_, err = s.GetDocument(ctx, "")
		require.ErrorIs(t, err, ErrDocumentIDRequired)
		_, err = s.GetDocument(ctx, "missing-document")
		require.ErrorIs(t, err, ErrDocumentNotFound)
	})
}
