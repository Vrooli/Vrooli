package subscriber

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSubscriberCorpusRequiresReviewedAttributionAndReturnsIndependentHits(t *testing.T) {
	record := document{
		ID: "a", Title: "Arrival procedures", Snippet: "Report to reception",
		SourceURL: "https://example.test/arrival", Version: "r1", Publisher: "Example", RightsRecord: "review-r1",
	}
	write := func(docs ...document) string {
		t.Helper()
		data, err := json.Marshal(map[string]any{"version": 1, "documents": docs})
		require.NoError(t, err)
		path := filepath.Join(t.TempDir(), "corpus.json")
		require.NoError(t, os.WriteFile(path, data, 0600))
		return path
	}
	unreviewed := record
	unreviewed.RightsRecord = ""
	_, err := loadCorpus(write(unreviewed))
	require.ErrorContains(t, err, "row 1")
	_, err = loadCorpus(write(record, record))
	require.ErrorContains(t, err, "duplicate ID")

	other := record
	other.ID = "b"
	other.Title = "Reception"
	other.Snippet = "Report your arrival"
	corpus, err := loadCorpus(write(other, record))
	require.NoError(t, err)
	first := corpus.search(context.Background(), "ARRIVAL arrival", 1)
	require.Len(t, first, 1)
	require.Equal(t, "a", first[0].GetId())
	first[0].Title = "mutated result"
	first[0].Metadata.Fields["publisher"].Kind = nil
	second := corpus.search(context.Background(), "arrival", 2)
	require.Len(t, second, 2)
	require.Equal(t, "Arrival procedures", second[0].GetTitle())
	require.Equal(t, "Example", second[0].GetMetadata().GetFields()["publisher"].GetStringValue())
	require.Equal(t, "b", second[1].GetId())
}
