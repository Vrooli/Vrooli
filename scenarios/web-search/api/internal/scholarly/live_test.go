package scholarly

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

func TestScholarlyPublicProvidersLive(t *testing.T) {
	if os.Getenv("WEB_SEARCH_SCHOLARLY_LIVE") != "1" {
		t.Skip("set WEB_SEARCH_SCHOLARLY_LIVE=1 to query public providers")
	}
	s := NewService(nil)
	t.Run("arxiv exact withdrawal and version", func(t *testing.T) {
		result, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "2607.04365v2"})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Len(t, result.Papers, 1)
		require.Equal(t, "https://arxiv.org/abs/2607.04365v2", result.Papers[0].CanonicalUrl)
		require.True(t, result.Papers[0].Withdrawn)
	})
	t.Run("arxiv exact absence", func(t *testing.T) {
		result, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "2607.99999"})
		require.NoError(t, err)
		require.Equal(t, statusEmpty, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Empty(t, result.Papers)
	})
	t.Run("arxiv keywords and category", func(t *testing.T) {
		result, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
			Query: "cycle double cover", Provider: arxiv, Limit: 5,
			ArxivCategory: "math.CO", PublishedFrom: "2026-01-01", PublishedTo: "2026-11-30",
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Papers)
		for _, paper := range result.Papers {
			require.Contains(t, paper.Categories, "math.CO")
		}
	})
	t.Run("openalex exact DOI", func(t *testing.T) {
		result, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "10.3390/e18110410"})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Len(t, result.Papers, 1)
		require.Equal(t, "10.3390/e18110410", result.Papers[0].Doi)
	})
	t.Run("openalex keywords", func(t *testing.T) {
		result, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
			Query: "relative entropy Bekenstein bound Casini", Provider: openAlex, Limit: 5,
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Papers)
	})
	t.Run("crossref exact DOI", func(t *testing.T) {
		result, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "10.3390/e18110410", Provider: crossref})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Len(t, result.Papers, 1)
		require.Equal(t, "10.3390/e18110410", result.Papers[0].Doi)
	})
	t.Run("crossref bibliographic search", func(t *testing.T) {
		result, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
			Query: "periodic coloring tilings", Provider: crossref, Limit: 3,
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Papers)
	})
	t.Run("datacite exact DOI", func(t *testing.T) {
		result, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "10.5281/zenodo.25146862", Provider: dataCite})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Len(t, result.Papers, 1)
		require.Equal(t, "10.5281/zenodo.25146862", result.Papers[0].Doi)
	})
	t.Run("datacite public research search", func(t *testing.T) {
		result, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
			Query: "periodic coloring tilings", Provider: dataCite, Limit: 3,
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Papers)
	})
	t.Run("delphi proof registry", func(t *testing.T) {
		result, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
			Query: "source:palomar", Provider: delphi, Limit: 5, ArxivCategory: "math.CO",
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.Equal(t, "proof_registry", result.Papers[0].Kind)
		require.Equal(t, "math.CO", result.Coverage[0].ArxivCategory)
	})
	t.Run("theoremsearch", func(t *testing.T) {
		result, err := s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{
			Query: "every projective module over a local ring is free", Limit: 3,
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Lemmas[0].Statement)
	})
	t.Run("matlas", func(t *testing.T) {
		result, err := s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{
			Query: "every projective module over a local ring is free", Provider: matlas, Limit: 3,
		})
		require.NoError(t, err)
		require.Equal(t, statusOK, result.Coverage[0].Status, result.Coverage[0].Detail)
		require.NotEmpty(t, result.Lemmas[0].Statement)
	})
}
