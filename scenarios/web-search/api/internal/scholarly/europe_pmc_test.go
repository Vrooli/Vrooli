package scholarly

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEuropePMCPapersMapPublicMetadataAndBoundDates(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "www.ebi.ac.uk", req.URL.Host)
		assert.Equal(t, "/europepmc/webservices/rest/search", req.URL.Path)
		q := req.URL.Query()
		assert.Equal(t, "json", q.Get("format"))
		assert.Equal(t, "core", q.Get("resultType"))
		assert.Equal(t, "4", q.Get("pageSize"))
		assert.Contains(t, q.Get("query"), "BRCA1 variant")
		assert.Contains(t, q.Get("query"), "FIRST_PDATE:[2020-01-01 TO 2026-12-31]")
		return fakeResponse(200, `{"hitCount":2,"resultList":{"result":[
			{"id":"32882217","source":"MED","doi":"10.1038/s41586-020-2649-2","title":"A biomedical <i>discovery</i>","authorString":"Example A, Author B","authorList":{"author":[{"fullName":"Example A"},{"fullName":"Author B"}]},"firstPublicationDate":"2021-04-12","abstractText":"<p>Evidence &amp; context.</p>"},
			{"id":"old-record","source":"MED","doi":"10.5555/old","title":"Outside date","firstPublicationDate":"2019-12-31"}
		]}}`)
	}))
	rows, err := s.europePMCPapers(t.Context(), "BRCA1 variant", "", 4, dateRange{from: "2020-01-01", to: "2026-12-31"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	row := rows[0]
	assert.Equal(t, "doi:10.1038/s41586-020-2649-2", row.Id)
	assert.Equal(t, europePMC, row.Provider)
	assert.Equal(t, "A biomedical discovery", row.Title)
	assert.Equal(t, "https://europepmc.org/article/MED/32882217", row.CanonicalUrl)
	assert.Equal(t, "Evidence & context.", row.Abstract)
	assert.Equal(t, []string{"Example A", "Author B"}, row.Authors)
	assert.Equal(t, "2021-04-12", row.PublishedAt.AsTime().Format("2006-01-02"))
}

func TestEuropePMCDOILookupRequiresExactIdentity(t *testing.T) {
	const doi = "10.5555/exact"
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "www.ebi.ac.uk", req.URL.Host)
		assert.Equal(t, "DOI:"+doi, req.URL.Query().Get("query"))
		return fakeResponse(200, `{"hitCount":1,"resultList":{"result":[{"id":"123","source":"MED","doi":"10.5555/other","title":"Wrong article"}]}}`)
	}))
	rows, err := s.europePMCPapers(t.Context(), "", doi, 1, dateRange{})
	require.Error(t, err)
	require.Empty(t, rows)
}

func TestEuropePMCRejectsUnsafeRecordIdentifiersAndPublisherTextControls(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		return fakeResponse(200, `{"hitCount":1,"resultList":{"result":[{"id":"../private","source":"MED","doi":"10.5555/unsafe","title":"unsafe"}]}}`)
	}))
	rows, err := s.europePMCPapers(t.Context(), "public query", "", 2, dateRange{})
	require.Error(t, err)
	require.Empty(t, rows)
	assert.Equal(t, "clean title", europePMCText("clean\x1btitle\u202e", 80))
}

func TestEuropePMCRequiresResponseSchema(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		return fakeResponse(200, `{"resultList":{}}`)
	}))
	_, err := s.europePMCPapers(t.Context(), "query", "", 2, dateRange{})
	require.Error(t, err)
}
