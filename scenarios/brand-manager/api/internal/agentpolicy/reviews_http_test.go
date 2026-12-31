package agentpolicy

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/provenance"
)

func pendingReviews(t *testing.T, h http.Handler) []review {
	t.Helper()
	w := call(h, "", "GET", requests, "")
	require.Equal(t, 200, w.Code)
	var items []review
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &items))
	require.NotNil(t, items)
	return items
}

func reviewID(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	assertProblem(t, w, 428, "agent_review_required")
	id := w.Header().Get("X-Brand-Review-ID")
	require.NotEmpty(t, id)
	require.Contains(t, w.Body.String(), id)
	return id
}

func TestOnlyOneDecisionAndDispatchCanWin(t *testing.T) {
	fixture(t, `{"a_app":"ask"}`)
	var attempts atomic.Int64
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || string(body) != deliveryBody {
			w.WriteHeader(400)
			return
		}
		w.WriteHeader(502)
	}))
	submit := func() *httptest.ResponseRecorder { return call(h, "run", "POST", deliveryRoute, deliveryBody) }
	id := reviewID(t, submit())
	allow := func() *httptest.ResponseRecorder { return call(h, "", "POST", requests+"/"+id+"/allow", "{}") }
	// A racing duplicate must observe the decision already committed by its peer.
	race := func(send func() *httptest.ResponseRecorder) []int {
		results := make(chan int, 2)
		start := make(chan struct{})
		for range 2 {
			go func() { <-start; results <- send().Code }()
		}
		close(start)
		return []int{<-results, <-results}
	}
	require.ElementsMatch(t, []int{200, 404}, race(allow))
	require.Empty(t, pendingReviews(t, h))
	require.ElementsMatch(t, []int{502, 428}, race(submit))
	require.Equal(t, int64(1), attempts.Load(), "a failed dispatch still consumes the write")
	pending := pendingReviews(t, h)
	require.Len(t, pending, 1)
	require.NotEqual(t, id, pending[0].ID)
}

func TestDecisionRequiresACompleteOperatorRequest(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	submit := func() *httptest.ResponseRecorder { return call(h, "run", "POST", deliveryRoute, deliveryBody) }
	id := reviewID(t, submit())
	url := requests + "/" + id + "/allow"
	for _, body := range []string{"null", "[]", "{", "{}{}", `{"decision":"deny"}`} {
		assertProblem(t, call(h, "", "POST", url, body), 400, "invalid_request")
	}
	truncated := request("", "POST", url, "{}")
	truncated.ContentLength = 8
	assertProblem(t, response(h, truncated), 400, "request_interrupted")
	oversized := request("", "POST", url, strings.Repeat(" ", 1025))
	oversized.ContentLength = -1
	assertProblem(t, response(h, oversized), 413, "payload_too_large")
	routed := request("", "POST", url, "{}")
	routed.Header.Set("X-Vrooli-Test-Mode", "1")
	assertProblem(t, response(h, routed), 403, "permission_denied")
	require.Equal(t, id, reviewID(t, submit()), "invalid decisions must leave the same request pending")
	valid := request("", "POST", url, "{}")
	valid.Header.Set("Content-Type", "application/json; charset=utf-8")
	require.Equal(t, 200, response(h, valid).Code)
	require.Equal(t, 204, submit().Code)
	assertProblem(t, call(h, "", "POST", url, "{}"), 404, "review_not_found")
}

func TestReadDecisionCanRepeatOnlyUntilItsOriginalDeadline(t *testing.T) {
	fixture(t, `{"a_read":"ask"}`)
	reviews := newInbox()
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	reviews.now = func() time.Time { return now }
	h := reviews.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	submit := func() *httptest.ResponseRecorder { return call(h, "run", "GET", libraryRoute, "") }
	first := submit()
	id := reviewID(t, first)
	require.Equal(t, "2026-12-31T10:10:00Z", first.Header().Get("X-Brand-Review-Deadline"))
	now = now.Add(9 * time.Minute)
	require.Equal(t, id, reviewID(t, submit()))
	require.Equal(t, 200, call(h, "", "POST", requests+"/"+id+"/allow", "{}").Code)
	require.Equal(t, 204, submit().Code)
	require.Equal(t, 204, submit().Code)
	now = now.Add(time.Minute)
	require.NotEqual(t, id, reviewID(t, submit()))
}

func TestQueueLimitDoesNotDisplaceEarlierRequests(t *testing.T) {
	fixture(t, `{"a_read":"ask"}`)
	reviews := newInbox()
	now := time.Now()
	reviews.now = func() time.Time { return now }
	h := reviews.wrap(http.NotFoundHandler())
	submit := func(n int) *httptest.ResponseRecorder {
		return call(h, "run", "GET", fmt.Sprintf("%s/brands/brand-%d", libraryRoute, n), "")
	}
	first := reviewID(t, submit(0))
	for n := 1; n < 100; n++ {
		now = now.Add(time.Second)
		reviewID(t, submit(n))
	}
	assertProblem(t, submit(100), 429, "review_queue_full")
	require.Equal(t, first, reviewID(t, submit(0)))
	items := pendingReviews(t, h)
	require.Len(t, items, 100)
	require.Equal(t, first, items[0].ID)
	now = now.Add(501 * time.Second)
	reviewID(t, submit(100))
	require.Len(t, pendingReviews(t, h), 100)
	assertProblem(t, call(h, "", "POST", requests+"/"+first+"/allow", "{}"), 404, "review_not_found")
}

func TestReviewTracksRevisionAndPresentationChoices(t *testing.T) {
	_, h := fixture(t, `{"a_draft":"ask","a_draw":"ask"}`)
	const body = `{"ver":0,"name":"River","story":"private draft notes"}`
	submit := func(tag string) *httptest.ResponseRecorder {
		r := request("run", "PUT", libraryRoute+"/brands/river", body)
		r.Header.Set("If-Match", tag)
		return response(h, r)
	}
	id := reviewID(t, submit(`"v1"`))
	require.NotContains(t, call(h, "", "GET", requests, "").Body.String(), "private draft notes")
	require.Equal(t, 200, call(h, "", "POST", requests+"/"+id+"/allow", "{}").Code)
	require.NotEqual(t, id, reviewID(t, submit(`"v2"`)))
	require.Equal(t, 204, submit(`"v1"`).Code)

	draw := func(letters string) *httptest.ResponseRecorder {
		r := request("run", "POST", "/vrooli.brand_manager.v1.candidates.CandidatesService/ExploreCandidates", `{"brandId":"river"}`)
		r.Header.Set("X-Brand-Allow-Letters", letters)
		return response(h, r)
	}
	first := draw("0")
	assertProblem(t, first, 428, "failed_precondition")
	allow := requests + "/" + first.Header().Get("X-Brand-Review-ID") + "/allow"
	require.Equal(t, 200, call(h, "", "POST", allow, "{}").Code)
	assertProblem(t, draw("1"), 428, "failed_precondition")
	require.Equal(t, 204, draw("0").Code)
}

// Change the environment at the point where the final request bytes arrive,
// without a scheduler race or a sleep.
type onEOF struct {
	io.Reader
	done func()
}

func (r onEOF) Read(p []byte) (int, error) {
	n, err := r.Reader.Read(p)
	if err == io.EOF {
		r.done()
	}
	return n, err
}

func TestExpiredIdentityOrRevokedPermissionStopsAnInFlightUpload(t *testing.T) {
	root, _ := fixture(t, `{"a_app":"yes"}`)
	i := newInbox()
	now := time.Now()
	i.now = func() time.Time { return now }
	h := i.wrap(http.NotFoundHandler())
	for _, change := range []func(){
		func() { now = now.Add(time.Minute) },
		func() {
			require.NoError(t, os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"a_app":"no"}`), 0600))
		},
	} {
		r := request("run", "POST", deliveryRoute, deliveryBody)
		p := provenance.FromContext(r.Context())
		p.ExpiresAt = now.Add(time.Minute)
		r = r.WithContext(provenance.NewContext(r.Context(), p))
		r.Body = io.NopCloser(onEOF{strings.NewReader(deliveryBody), change})
		assertProblem(t, response(h, r), 403, "permission_denied")
	}
	require.Empty(t, pendingReviews(t, h))
}

type stalledPanel struct {
	*httptest.ResponseRecorder
	writing, release chan struct{}
}

func (w *stalledPanel) Write(data []byte) (int, error) {
	close(w.writing)
	<-w.release
	return w.ResponseRecorder.Write(data)
}

func TestSlowInboxClientCannotHoldAReviewDecision(t *testing.T) {
	_, h := fixture(t, `{"a_app":"ask"}`)
	id := reviewID(t, call(h, "run", "POST", deliveryRoute, deliveryBody))
	panel := &stalledPanel{httptest.NewRecorder(), make(chan struct{}), make(chan struct{})}
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		h.ServeHTTP(panel, request("", "GET", requests, ""))
	}()
	select {
	case <-panel.writing:
	case <-finished:
		t.Fatal("inbox response was empty")
	}
	decided := make(chan int, 1)
	go func() { decided <- call(h, "", "POST", requests+"/"+id+"/allow", "{}").Code }()
	select {
	case code := <-decided:
		close(panel.release)
		require.Equal(t, 200, code)
	case <-time.After(5 * time.Second):
		close(panel.release)
		<-finished
		<-decided
		t.Fatal("the operator decision waited for an earlier client to read its response")
	}
	<-finished
	require.Contains(t, panel.Body.String(), id, "the earlier reader receives its original snapshot")
	require.Empty(t, pendingReviews(t, h))
}
