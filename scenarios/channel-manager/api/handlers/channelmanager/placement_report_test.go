package channelmanager

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

func TestFetchPlacementReport(t *testing.T) {
	now := time.Date(2026, 12, 31, 22, 0, 0, 0, time.UTC)
	link, err := placement.FromURL("https://vrooli.com/apps/aquila?utm_source=youtube&utm_medium=organic_social&utm_campaign=aquila-first-customers&utm_content=pl_G8MumkG3LARfD_rvhou7yA#web", now.Add(-time.Hour))
	require.NoError(t, err)
	q := placement.Query{Version: placement.Version, Links: []placement.Link{link}}
	w := placement.Window{Days: 7, Amounts: []placement.Money{}}
	m := w
	m.Days = 30
	report := placement.Report{Version: q.Version, Selection: q.Digest(), Observed: now, From: link.Published, Through: now,
		Releases: []placement.Release{{Key: link.Key, Week: w, Month: m, Cohort: w, Revisions: []string{}}}, Bundle: []placement.Money{}, Unlinked: []placement.Money{},
	}
	for _, stage := range []string{"visits", "checkout", "payments", "product", "settlement"} {
		report.Coverage = append(report.Coverage, placement.Coverage{Stage: stage, State: "unknown"})
	}
	report.Digest = report.DigestOfContents()
	exercisePlacementTransport(t, q, report)
}

func TestReadPrivatePlacementFixture(t *testing.T) {
	path := os.Getenv("CHANNEL_MANAGER_PLACEMENT_FIXTURE")
	if path == "" {
		t.Skip("requires the private LPBS local rehearsal file")
	}
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var fixture struct {
		Scope     string
		Selection placement.Query
		Report    placement.Report
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	require.Contains(t, fixture.Scope, "isolated")
	require.NotEmpty(t, fixture.Report.Releases)
	exercisePlacementTransport(t, fixture.Selection, fixture.Report)
}

func exercisePlacementTransport(t *testing.T, q placement.Query, report placement.Report) {
	t.Helper()
	now := report.Observed
	var raw []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var got placement.Query
		if r.Method != "POST" || r.URL.RequestURI() != "/api/v1/metrics/channel-results" || r.Header.Get("Authorization") != "Bearer fixture" || json.NewDecoder(r.Body).Decode(&got) != nil || got.Digest() != q.Digest() {
			w.WriteHeader(400)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer server.Close()
	original, err := json.Marshal(report)
	require.NoError(t, err)
	raw = original
	fetch := func(at time.Time) (placement.Report, error) {
		return fetchPlacementReport(t.Context(), server.Client(), server.URL, "fixture", q, at)
	}
	got, err := fetch(now)
	require.NoError(t, err)
	require.Equal(t, report, got)
	_, err = fetch(now.Add(3 * time.Minute))
	require.Error(t, err)
	for _, raw = range [][]byte{
		append(bytes.Clone(original), '1'), original[:len(original)-2],
		append([]byte(`{"buyer":"excluded",`), original[1:]...),
		bytes.Replace(original, []byte(report.Digest), []byte("bad"), 1),
	} {
		_, err = fetch(now)
		require.Error(t, err)
	}
	redirect := httptest.NewServer(http.RedirectHandler(server.URL+"/api/v1/metrics/channel-results", 307))
	defer redirect.Close()
	raw = original
	_, err = fetchPlacementReport(t.Context(), server.Client(), redirect.URL, "fixture", q, now)
	require.Error(t, err)
}
