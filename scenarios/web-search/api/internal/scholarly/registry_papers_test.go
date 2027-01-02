package scholarly

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

func TestRequestPaceSerializesInFlightProviderCalls(t *testing.T) {
	var pace requestPace
	firstNow := time.Now().Add(time.Hour)
	releaseFirst, err := pace.acquire(t.Context(), firstNow)
	require.NoError(t, err)
	secondAcquired := make(chan struct{})
	go func() {
		release, err := pace.acquire(context.Background(), firstNow.Add(2*time.Second))
		if err == nil {
			close(secondAcquired)
			release()
		}
	}()
	select {
	case <-secondAcquired:
		t.Fatal("second call entered while the first call was active")
	case <-time.After(25 * time.Millisecond):
	}
	releaseFirst()
	select {
	case <-secondAcquired:
	case <-time.After(time.Second):
		t.Fatal("second call did not acquire the provider slot after release")
	}
}

func TestCrossrefSearchMapsPublicMetadataAndDateFilters(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.crossref.org", req.URL.Host)
		assert.Equal(t, "periodic coloring", req.URL.Query().Get("query.bibliographic"))
		assert.Equal(t, "3", req.URL.Query().Get("rows"))
		assert.Contains(t, req.URL.Query().Get("filter"), "from-pub-date:2026-01-01")
		assert.Contains(t, req.URL.Query().Get("filter"), "until-pub-date:2026-12-31")
		assert.NotContains(t, req.URL.String(), "private search phrase")
		return fakeResponse(200, `{"message":{"items":[{"DOI":"10.5555/periodic","title":["Periodic <i>colorings</i>"],"author":[{"given":"Ada","family":"Lovelace"}],"published":{"date-parts":[[2026,6,5]]},"deposited":{"date-parts":[[2026,7,1]]},"URL":"https://doi.org/10.5555/periodic","abstract":"<jats:p>Useful &amp; exact.</jats:p>"},{"DOI":"10.5555/outside","title":["Outside date range"],"published":{"date-parts":[[2025,12,31]]}}]}}`)
	}))
	s.now = func() time.Time { return time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC) }
	rows, err := s.crossrefPapers(t.Context(), "periodic coloring", "", 3, dateRange{from: "2026-01-01", to: "2026-12-31"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "doi:10.5555/periodic", rows[0].Id)
	assert.Equal(t, "Periodic colorings", rows[0].Title)
	assert.Equal(t, "Ada Lovelace", rows[0].Authors[0])
	assert.Equal(t, "Useful & exact.", rows[0].Abstract)
	assert.Equal(t, "10.5555/periodic", rows[0].Doi)
	assert.Equal(t, "2026-06-05", rows[0].PublishedAt.AsTime().Format(time.DateOnly))
	assert.Equal(t, "2026-07-01", rows[0].UpdatedAt.AsTime().Format(time.DateOnly))
}

func TestDataCiteSearchMapsMetadataAndHonorsPublicationRange(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.datacite.org", req.URL.Host)
		assert.Contains(t, req.URL.Query().Get("query"), "dataset climate")
		assert.Equal(t, "2", req.URL.Query().Get("page[size]"))
		assert.Empty(t, req.URL.Query().Get("published"))
		return fakeResponse(200, `{"data":[{"attributes":{"doi":"10.5281/zenodo.1","titles":[{"title":"Climate dataset"}],"creators":[{"name":"Doe, Jane"}],"dates":[{"date":"2026-02-03","dateType":"Issued"}],"types":{"resourceTypeGeneral":"Dataset"},"descriptions":[{"description":"A public dataset.","descriptionType":"Abstract"}],"url":"https://zenodo.org/records/1","updated":"2026-02-04T12:00:00Z"}},{"attributes":{"doi":"10.5281/zenodo.2","titles":[{"title":"Old dataset"}],"dates":[{"date":"2025-01-01","dateType":"Issued"}]}}]}`)
	}))
	rows, err := s.dataCitePapers(t.Context(), "dataset climate", "", 2, dateRange{from: "2026-01-01"})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, "doi:10.5281/zenodo.1", rows[0].Id)
	assert.Equal(t, "Doe, Jane", rows[0].Authors[0])
	assert.Equal(t, "A public dataset.", rows[0].Abstract)
	assert.Equal(t, "dataset", rows[0].Kind)
	assert.Equal(t, "2026-02-03", rows[0].PublishedAt.AsTime().Format(time.DateOnly))
}

func TestDataCitePublicationYearFallback(t *testing.T) {
	got := dataCiteDateValue(dataCiteWork{PublicationYear: 2024})
	require.NotNil(t, got)
	assert.Equal(t, "2024-01-01", got.AsTime().Format(time.DateOnly))
	assert.Equal(t, "dataset", dataCiteKind("Dataset"))
	assert.Equal(t, "software", dataCiteKind("Software"))
	assert.Equal(t, "paper", dataCiteKind("Preprint"))
}

func TestDataCiteYearFilterBoundAndBroadRanges(t *testing.T) {
	assert.Equal(t, "2020,2021", dataCiteYears(dateRange{from: "2020-03-01", to: "2021-02-28"}))
	assert.Empty(t, dataCiteYears(dateRange{from: "2000-01-01", to: "2020-12-31"}))
	assert.Empty(t, dataCiteYears(dateRange{}))
}

func TestRegistryDOILookupRequiresExactIdentityAndProviderSelection(t *testing.T) {
	for _, tc := range []struct {
		provider, id, host, body string
	}{
		{crossref, "10.5555/exact", "api.crossref.org", `{"message":{"DOI":"10.5555/exact","title":["Exact Crossref title"],"published":{"date-parts":[[2026,1,1]]},"URL":"https://doi.org/10.5555/exact"}}`},
		{dataCite, "10.5281/zenodo.9", "api.datacite.org", `{"data":{"attributes":{"doi":"10.5281/zenodo.9","titles":[{"title":"Exact DataCite title"}],"dates":[{"date":"2026-01-01","dateType":"Issued"}],"url":"https://zenodo.org/records/9"}}}`},
		{europePMC, "10.5555/europe", "www.ebi.ac.uk", `{"hitCount":1,"resultList":{"result":[{"id":"12345","source":"MED","doi":"10.5555/europe","title":"Europe PMC record"}]}}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
				assert.Equal(t, tc.host, req.URL.Host)
				return fakeResponse(200, tc.body)
			}))
			out, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: tc.id, Provider: tc.provider})
			require.NoError(t, err)
			require.Len(t, out.Papers, 1)
			require.Equal(t, statusOK, out.Coverage[0].Status)
		})
	}
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		return fakeResponse(200, `{"message":{"DOI":"10.5555/other","title":["Wrong record"],"URL":"https://doi.org/10.5555/other"}}`)
	}))
	out, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "10.5555/exact", Provider: crossref})
	require.NoError(t, err)
	require.Empty(t, out.Papers)
	require.Equal(t, statusUnavailable, out.Coverage[0].Status)
}
