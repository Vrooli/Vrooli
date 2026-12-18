package research_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	testdb "github.com/vrooli/api-core/databasetest"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research/research_v1connect"
	"google.golang.org/protobuf/proto"

	handler "web-search/handlers/research"
	"web-search/internal/evidence"
	internalresearch "web-search/internal/research"
	"web-search/internal/research/fetch"
)

func exactSourceClient(t *testing.T, fetcher *fetch.HTTPFetcher) researchconnect.ResearchServiceClient {
	t.Helper()
	db := testdb.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(evidence.Schema)))
	svc := internalresearch.NewService(internalresearch.Deps{
		ReceiptStore: evidence.NewSQLiteRepository(db, nil),
		Fetcher:      &fetch.EscalatingFetcher{HTTP: fetcher, Browser: unexpectedBrowserFetch{t}},
	})
	_, rpc := researchconnect.NewResearchServiceHandler(handler.NewConnectHandler(handler.Deps{Service: svc}))
	server := httptest.NewServer(rpc)
	t.Cleanup(server.Close)
	return researchconnect.NewResearchServiceClient(server.Client(), server.URL)
}

type unexpectedBrowserFetch struct{ t *testing.T }

func (f unexpectedBrowserFetch) Fetch(context.Context, string) (string, error) {
	f.t.Error("exact evidence must use the selected HTTP source without browser fallback")
	return "", fmt.Errorf("unexpected browser escalation")
}

func TestPinSourcePassagesPreservesVersionLocatorAndReadback(t *testing.T) {
	const document = `<html><body><nav>project menu</nav><p>Opening abstract.</p><div id="thm-é"><h2>Theorem 2</h2><p>Proof uses π and follows from convexity.</p></div><p>Next topic.</p></body></html>`
	const fetchedText = "Opening abstract.\nTheorem 2\nProof uses π and follows from convexity.\nNext topic."
	const excerpt = "Theorem 2\nProof uses "
	mux := http.NewServeMux()
	mux.HandleFunc("/preprint", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "version=2026-07&view=html" {
			t.Error("fetch lost version selectors")
		}
		http.Redirect(w, r, "/papers/v1?"+r.URL.RawQuery, http.StatusFound)
	})
	mux.HandleFunc("/papers/v1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, document)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	httpFetcher := fetch.NewHTTPFetcher(0, 0)
	httpFetcher.AllowPrivateAddresses = true
	client := exactSourceClient(t, httpFetcher)
	requestURL := server.URL + "/preprint?version=2026-07&view=html#thm-%C3%A9"
	fetchedURL := server.URL + "/papers/v1?version=2026-07&view=html"
	req := &researchv1.PinSourcePassagesRequest{Url: requestURL, MaxPassageBytes: int32(len(excerpt) + 1)}
	response, err := client.PinSourcePassages(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	got := response.Msg
	require.Equal(t, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_READABLE, got.AccessStatus)
	require.EqualValues(t, http.StatusOK, got.HttpStatus)
	require.Equal(t, requestURL, got.RequestedUrl)
	require.Equal(t, fetchedURL, got.FetchedUrl)
	require.Equal(t, "thm-é", got.Locator)
	require.True(t, got.PassageTruncated)
	require.Equal(t, []string{fetchedURL}, got.Receipt.RedirectUrls)
	require.Equal(t, requestURL, got.Receipt.OriginalUrl)
	require.Equal(t, evidence.ContentHash([]byte(fetchedText)), got.Receipt.ContentSha256)
	require.Len(t, got.Passages, 1)
	p := got.Passages[0]
	require.Equal(t, excerpt, p.Content)
	require.Equal(t, evidence.ContentHash([]byte(excerpt)), p.ContentSha256)
	require.Equal(t, excerpt, fetchedText[p.StartByte:p.EndByte])
	require.Equal(t, got.Receipt.ReceiptId, p.ReceiptId)

	readReceipt, err := client.GetEvidenceReceipt(t.Context(), connect.NewRequest(&researchv1.GetEvidenceReceiptRequest{ReceiptId: p.ReceiptId}))
	require.NoError(t, err)
	require.True(t, proto.Equal(got.Receipt, readReceipt.Msg))
	readPassage, err := client.GetEvidencePassage(t.Context(), connect.NewRequest(&researchv1.GetEvidencePassageRequest{PassageId: p.PassageId}))
	require.NoError(t, err)
	require.True(t, proto.Equal(p, readPassage.Msg))

	retry, err := client.PinSourcePassages(t.Context(), connect.NewRequest(req))
	require.NoError(t, err)
	require.NotEqual(t, got.Receipt.ReceiptId, retry.Msg.Receipt.ReceiptId)
	require.Equal(t, got.Receipt.ArtifactId, retry.Msg.Receipt.ArtifactId)
	require.Equal(t, p.ContentSha256, retry.Msg.Passages[0].ContentSha256)
}

func TestPinSourcePassagesPreservesAccessGaps(t *testing.T) {
	cases := []struct {
		name, mediaType, body, locator string
		code                           int
		status                         researchv1.SourceAccessStatus
	}{
		{"pdf", "application/pdf", "%PDF-1.7", "", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_PDF_ONLY},
		{"slow down", "text/html", "Slow down", "", http.StatusTooManyRequests, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_UNREACHABLE},
		{"forbidden", "text/html", "Forbidden", "", http.StatusForbidden, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED},
		{"payment", "text/html", "Subscription required", "", http.StatusPaymentRequired, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED},
		{"marked paywall", "text/html", `<script type="application/ld+json">{"@type":"ScholarlyArticle","isAccessibleForFree":false}</script><p>Preview only</p>`, "", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED},
		{"unreachable", "text/html", "Not found", "", http.StatusNotFound, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_UNREACHABLE},
		{"unsupported", "application/json", "{}", "", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_UNSUPPORTED_CONTENT},
		{"over body limit", "text/html", strings.Repeat("a", 257), "", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_CONTENT_TOO_LARGE},
		{"locator missing", "text/html", `<p id="actual">Known text</p>`, "#missing", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_LOCATOR_UNAVAILABLE},
		{"duplicate locator", "text/html", `<p id="same">First</p><p id="same">Second</p>`, "#same", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_LOCATOR_UNAVAILABLE},
		{"empty", "text/html", `<nav>Menu</nav>`, "", http.StatusOK, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_EMPTY_CONTENT},
	}
	httpFetcher := fetch.NewHTTPFetcher(0, 256)
	httpFetcher.AllowPrivateAddresses = true
	client := exactSourceClient(t, httpFetcher)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.mediaType)
				w.WriteHeader(tc.code)
				_, _ = fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			got, err := client.PinSourcePassages(t.Context(), connect.NewRequest(&researchv1.PinSourcePassagesRequest{Url: server.URL + tc.locator}))
			require.NoError(t, err)
			require.Equal(t, tc.status, got.Msg.AccessStatus)
			require.NotNil(t, got.Msg.Recovery)
			require.Equal(t, got.Msg.Receipt.ReceiptId, got.Msg.Recovery.ReceiptId)
			require.Equal(t, server.URL+tc.locator, got.Msg.Recovery.Url)
			if tc.status == researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED {
				require.Equal(t, "user_review", got.Msg.Recovery.Action)
				require.Equal(t, "browser-agent-access", got.Msg.Recovery.Skill)
			}
			if tc.code == http.StatusTooManyRequests {
				require.Equal(t, "wait", got.Msg.Recovery.Action)
			}
			require.EqualValues(t, tc.code, got.Msg.HttpStatus)
			require.Equal(t, server.URL, got.Msg.FetchedUrl)
			require.NotEmpty(t, got.Msg.Receipt.ReceiptId)
			require.NotEmpty(t, got.Msg.Receipt.FailureCode)
			require.Empty(t, got.Msg.Passages)
		})
	}
}

func TestPinSourcePassagesRejectsPrivateDestinationsAndInvalidInputs(t *testing.T) {
	client := exactSourceClient(t, fetch.NewHTTPFetcher(0, 0))
	privateResult, err := client.PinSourcePassages(t.Context(), connect.NewRequest(&researchv1.PinSourcePassagesRequest{Url: "http://127.0.0.1:9/papers/v1#proof"}))
	require.NoError(t, err)
	require.Equal(t, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_DESTINATION_BLOCKED, privateResult.Msg.AccessStatus)
	require.Equal(t, "alternate_source", privateResult.Msg.Recovery.Action)
	require.Empty(t, privateResult.Msg.Recovery.Url)
	require.Empty(t, privateResult.Msg.FetchedUrl)
	require.Empty(t, privateResult.Msg.Passages)
	for _, req := range []*researchv1.PinSourcePassagesRequest{
		{Url: "https://secret@example.test/paper"}, {Url: "file:///papers/v1"},
		{Url: "https://example.test/paper", MaxPassageBytes: -1},
		{Url: "https://example.test/paper", MaxPassageBytes: internalresearch.MaxSourcePassageBytes + 1},
	} {
		_, err := client.PinSourcePassages(t.Context(), connect.NewRequest(req))
		require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	}
}

func TestLivePinSourcePassagesArxiv(t *testing.T) {
	if os.Getenv("WEB_SEARCH_LIVE_SOURCE_PASSAGES") == "" {
		t.Skip("set WEB_SEARCH_LIVE_SOURCE_PASSAGES to verify public arXiv evidence")
	}
	client := exactSourceClient(t, fetch.NewHTTPFetcher(20*time.Second, 0))
	for _, tc := range []struct{ url, locator, phrase string }{
		{"https://arxiv.org/abs/2607.07851v1", "", "Kime-Representation Formulations"},
		{"https://arxiv.org/html/2607.07851v1#S3.Thmtheorem11", "S3.Thmtheorem11", "Non-canonical uncertainty relation"},
		{"https://arxiv.org/html/2607.07851v1#S3.Thmtheorem12", "S3.Thmtheorem12", "Problem 3.12 (Status of the expected-bracket"},
	} {
		resp, err := client.PinSourcePassages(t.Context(), connect.NewRequest(&researchv1.PinSourcePassagesRequest{Url: tc.url}))
		require.NoError(t, err)
		got := resp.Msg
		require.Equal(t, researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_READABLE, got.AccessStatus, "%s (%d)", got.FetchedUrl, got.HttpStatus)
		require.Equal(t, tc.locator, got.Locator)
		require.Equal(t, strings.SplitN(tc.url, "#", 2)[0], got.FetchedUrl)
		require.Len(t, got.Passages, 1)
		p := got.Passages[0]
		require.Contains(t, p.Content, tc.phrase)
		require.Equal(t, evidence.ContentHash([]byte(p.Content)), p.ContentSha256)
		t.Logf("fetched=%s locator=%q receipt_sha256=%s passage_sha256=%s span=%d:%d", got.FetchedUrl, got.Locator, got.Receipt.ContentSha256, p.ContentSha256, p.StartByte, p.EndByte)
	}
}
