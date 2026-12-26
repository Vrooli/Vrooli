package measures

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"audio-tools/testsupport/testutil/mocks"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	sharedmeasuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/measures/v1"
)

type countSources struct {
	byok, speakers, wakewords int64
	windows                   [][2]time.Time
}

type (
	speakerCountSource  struct{ source *countSources }
	wakewordCountSource struct{ source *countSources }
)

func TestModuleMountsWithMissingOptionalCounters(t *testing.T) {
	module := Module(Deps{Logger: &mocks.FakeLogger{}, Clock: scheduletest.New(time.Now().UTC())})
	router := mux.NewRouter()
	module.Mount(router)

	for _, path := range []string{
		"/vrooli.audio_tools.v1.measures.MeasuresService/CountCorpusClips",
		"/vrooli.audio_tools.v1.measures.MeasuresService/CountExperimentRuns",
		"/vrooli.audio_tools.v1.measures.MeasuresService/CountExperiments",
		"/vrooli.audio_tools.v1.measures.MeasuresService/CountDuplexAccountingOperations",
	} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Connect-Protocol-Version", "1")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, req)
		require.Equalf(t, http.StatusBadRequest, resp.Code, "%s: %s", path, resp.Body.String())
		require.Contains(t, resp.Body.String(), "retired")
	}
}

func (s *countSources) observe(from, to time.Time) {
	s.windows = append(s.windows, [2]time.Time{from, to})
}

func (s *countSources) CountCreatedBetween(_ context.Context, from, to time.Time) (int64, error) {
	s.observe(from, to)
	return s.byok, nil
}

func (s speakerCountSource) CountCreatedBetween(_ context.Context, from, to time.Time) (int64, error) {
	s.source.observe(from, to)
	return s.source.speakers, nil
}

func (s wakewordCountSource) CountCreatedBetween(_ context.Context, from, to time.Time) (int64, error) {
	s.source.observe(from, to)
	return s.source.wakewords, nil
}

func TestModuleServesAggregateCountsThroughConnectAndRegistry(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	clk := scheduletest.New(now)
	sources := &countSources{byok: 3, speakers: 7, wakewords: 8}
	d := Deps{BYOK: sources, Speakers: speakerCountSource{sources}, Wakewords: wakewordCountSource{sources}, Logger: &mocks.FakeLogger{}, Clock: clk}
	module := Module(d)
	router := mux.NewRouter()
	module.Mount(router)

	body := `{"window":{"token":"TIME_WINDOW_TOKEN_LAST_7D"}}`
	req := httptest.NewRequest(http.MethodPost, "/vrooli.audio_tools.v1.measures.MeasuresService/CountBYOKCredentials", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connect-Protocol-Version", "1")
	resp := httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var connectResult struct {
		Count string `json:"count"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &connectResult))
	require.Equal(t, "3", connectResult.Count)
	require.Equal(t, now.Add(-7*24*time.Hour), sources.windows[0][0])
	require.Equal(t, now, sources.windows[0][1])

	req = httptest.NewRequest(http.MethodGet, "/measures/declarations", nil)
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.Contains(t, resp.Body.String(), "speaker_profiles.speaker-profiles-created")
	require.NotContains(t, resp.Body.String(), "corpus_clips.corpus-clips-created")
	require.NotContains(t, resp.Body.String(), "duplex_accounting_operations")
	require.NotContains(t, resp.Body.String(), "secret")

	req = httptest.NewRequest(http.MethodPost, "/measures/execute", strings.NewReader(`{"measure":"speaker_profiles.speaker-profiles-created","params":{"window":"last_30d"}}`))
	req.Header.Set("Content-Type", "application/json")
	resp = httptest.NewRecorder()
	router.ServeHTTP(resp, req)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var measureResult struct {
		Value      string `json:"value"`
		Provenance struct {
			ExecutedQuery string    `json:"executed_query"`
			ComputedAt    time.Time `json:"computed_at"`
		} `json:"provenance"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &measureResult))
	require.Equal(t, "7", measureResult.Value)
	require.Contains(t, measureResult.Provenance.ExecutedQuery, "[")
	require.NotZero(t, measureResult.Provenance.ComputedAt)
	require.Equal(t, now.Add(-30*24*time.Hour), sources.windows[1][0])
	require.Equal(t, now, sources.windows[1][1])
	require.NotContains(t, resp.Body.String(), "secret")
}

func TestMeasureWindowRejectsUnspecifiedToken(t *testing.T) {
	_, err := countInWindow(context.Background(), &sharedmeasuresv1.TimeWindow{
		Window: &sharedmeasuresv1.TimeWindow_Token{Token: sharedmeasuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_UNSPECIFIED},
	}, time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC), func(context.Context, time.Time, time.Time) (int64, error) {
		t.Fatal("invalid window must not reach the source")
		return 0, nil
	})
	require.Error(t, err)
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
