package scholarly

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

const arxivCycle = `<entry>
<id>http://arxiv.org/abs/2607.15399v1</id>
<title>A cycle double cover</title>
<published>2026-07-20T10:00:00Z</published>
<updated>2026-07-24T10:00:00Z</updated>
<summary>Original abstract.</summary>
<category term="math.CO"/>
<arxiv:doi>10.1016/test</arxiv:doi>
<arxiv:comment>Withdrawn due to a gap in the proof.</arxiv:comment>
<author><name>A. Author</name></author>
</entry>`

const arxivStart = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/" xmlns:arxiv="http://arxiv.org/schemas/atom">`
const arxivHit = arxivStart + `<opensearch:totalResults>1</opensearch:totalResults>` + arxivCycle + `</feed>`
const arxivEmpty = arxivStart + `<opensearch:totalResults>0</opensearch:totalResults></feed>`

type fakeDoer func(*http.Request) (*http.Response, error)

func (f fakeDoer) Do(r *http.Request) (*http.Response, error) { return f(r) }

func fakeResponse(code int, raw string) (*http.Response, error) {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(raw))}, nil
}

func TestScholarlySearchMergesOnlyExactIdentityAndPreservesProvenance(t *testing.T) { // [REQ:REQ-P1-014]
	now := time.Date(2026, 11, 30, 13, 0, 0, 0, time.UTC)
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		deadline, ok := req.Context().Deadline()
		if !ok || time.Until(deadline) >= 4*time.Second {
			t.Error("paper providers need a deadline inside the federation budget")
		}
		q := req.URL.Query()
		switch req.URL.Host {
		case "export.arxiv.org":
			if q.Get("search_query") != `all:"cycle" AND all:"double" AND all:"cover" AND submittedDate:[202601010000 TO 202611302359]` {
				t.Error("arXiv did not receive the native date scope")
			}
			return fakeResponse(http.StatusOK, arxivHit)
		case "api.openalex.org":
			if q.Get("filter") != "from_publication_date:2026-01-01,to_publication_date:2026-11-30" || q.Get("per_page") != "3" {
				t.Error("OpenAlex did not receive the native date scope or cap")
			}
			return fakeResponse(http.StatusOK, `{"results":[{"id":"https://openalex.org/W1","doi":"https://doi.org/10.1016/TEST","title":"A cycle double cover","publication_date":"2026-07-20","primary_location":{"landing_page_url":"https://doi.org/10.1016/test"},"abstract_inverted_index":{"cover":[1],"Cycle":[0]}},{"id":"https://openalex.org/W2","doi":"https://doi.org/10.1016/another","title":"Background work","publication_date":"2026-01-01","abstract_inverted_index":{"cover":[1],"Cycle":[0]}}]}`)
		case "delphi.science":
			if q.Get("q") != "(cycle double cover) AND published:[2026-01-01 TO 2026-11-30]" {
				t.Error("Delphi did not receive the native date scope")
			}
			return fakeResponse(http.StatusOK, `{"results":[{"id":"palomar/P-1","source":"palomar","title":"A verified registry entry","url":"https://github.com/leanprover-community/mathlib4/tree/abc","page":"https://delphi.science/r/palomar/P-1","published":"2026-11-30"},{"id":"hexagon/X-1","source":"hexagon","title":"Separate submission","url":"https://hexagonmath.org/abs/2607.15399v1","published":"2026-07-20"},{"id":"arxiv/2607.15399","source":"arxiv","title":"A cycle double cover","url":"https://arxiv.org/abs/2607.15399","published":"2026-07-20"}]}`)
		case "api.crossref.org":
			return fakeResponse(http.StatusOK, `{"message":{"items":[]}}`)
		case "api.datacite.org":
			return fakeResponse(http.StatusOK, `{"data":[]}`)
		default:
			return nil, errors.New("unexpected host")
		}
	}))
	s.now = func() time.Time { return now }
	out, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
		Query: "cycle double cover", Limit: 3, PublishedFrom: "2026-01-01", PublishedTo: "2026-11-30",
	})
	require.NoError(t, err)
	require.Len(t, out.Papers, 3)
	require.Equal(t, "arxiv:2607.15399v1", out.Papers[0].Id)
	require.Equal(t, "https://arxiv.org/abs/2607.15399v1", out.Papers[0].CanonicalUrl)
	require.True(t, out.Papers[0].Withdrawn)
	require.Equal(t, "Withdrawn due to a gap in the proof.", out.Papers[0].Comment)
	require.Equal(t, now, out.Papers[0].RetrievedAt.AsTime())
	require.Equal(t, 1.0, out.Papers[0].Score)
	require.Len(t, out.Papers[0].AlternateRecords, 2)
	require.Equal(t, openAlex, out.Papers[0].AlternateRecords[0].Provider)
	require.Equal(t, "W1", out.Papers[0].AlternateRecords[0].ProviderId)
	require.Equal(t, delphi, out.Papers[0].AlternateRecords[1].Provider)
	require.Equal(t, "proof_registry", out.Papers[1].Kind)
	require.Equal(t, "https://github.com/leanprover-community/mathlib4/tree/abc", out.Papers[1].CanonicalUrl)
	require.Equal(t, "Cycle cover", out.Papers[2].Abstract)
	require.Equal(t, "doi:10.1016/another", out.Papers[2].Id)
	require.Equal(t, []int32{1, 2, 3}, []int32{out.Coverage[0].Count, out.Coverage[1].Count, out.Coverage[2].Count})
	require.Empty(t, out.Degradations)
	require.False(t, samePaper(
		&pb.PaperCandidate{Kind: "paper", ArxivId: "2607.15399", Version: 1, Doi: "shared"},
		&pb.PaperCandidate{Kind: "paper", ArxivId: "2607.15399", Version: 2, Doi: "shared"}))
}

func TestScholarlyLookupExactVersionAndDOI(t *testing.T) { // [REQ:REQ-P1-014]
	for _, tc := range []struct {
		name, id, body, status, want string
		httpStatus                   int
	}{
		{"exact version", "https://arxiv.org/pdf/2607.15399v1.pdf", arxivHit, statusOK, "arxiv:2607.15399v1", http.StatusOK},
		{"latest version", "arXiv:2607.15399", arxivHit, statusOK, "arxiv:2607.15399v1", http.StatusOK},
		{"wrong version", "2607.15399v2", arxivHit, statusUnavailable, "", http.StatusOK},
		{"absent version", "2607.15399v9", arxivEmpty, statusEmpty, "", http.StatusOK},
		{"exact DOI", "DOI:10.1016/Test", `{"id":"https://openalex.org/W1","doi":"https://doi.org/10.1016/test","title":"A paper","publication_date":"2021-07-20","updated_date":"2026-05-08T10:15:00.123456"}`, statusOK, "doi:10.1016/test", http.StatusOK},
		{"absent DOI", "https://doi.org/10.1016/none", `{}`, statusEmpty, "", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
				if id := normalizeArxiv(tc.id); id != "" {
					assert.Equal(t, id, req.URL.Query().Get("id_list"))
				} else {
					assert.Contains(t, req.URL.Path, normalizeDOI(tc.id))
				}
				return fakeResponse(tc.httpStatus, tc.body)
			}))
			resp, err := s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: tc.id})
			require.NoError(t, err)
			require.Len(t, resp.Coverage, 1)
			require.Equal(t, tc.status, resp.Coverage[0].Status)
			if tc.want == "" {
				require.Empty(t, resp.Papers)
				return
			}
			require.Len(t, resp.Papers, 1)
			require.Equal(t, tc.want, resp.Papers[0].Id)
			require.NotNil(t, resp.Papers[0].UpdatedAt)
		})
	}
	require.Equal(t, "math.GT/0309136v1", normalizeArxiv("arXiv:Math.Gt/0309136V1"))
}

func TestScholarlyCoverageDistinguishesFailureFromEmpty(t *testing.T) { // [REQ:REQ-P1-014]
	for _, tc := range []struct {
		name string
		code int
		raw  string
		err  error
		want string
	}{
		{name: "empty", code: 200, raw: `{"results":[]}`, want: statusEmpty},
		{name: "quota", code: 429, want: statusQuota},
		{name: "budget", code: 402, want: statusQuota},
		{name: "timeout", err: context.DeadlineExceeded, want: statusTimeout},
		{name: "unavailable", code: 503, want: statusUnavailable},
		{name: "redirect", code: 302, want: statusUnavailable},
		{name: "schema drift", code: 200, raw: `{"items":[]}`, want: statusUnavailable},
		{name: "oversize", code: 200, raw: strings.Repeat("x", maxResponseSize+1), want: statusUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host == "delphi.science" {
					return fakeResponse(200, `{"results":[{"id":"arxiv/2607.15399","source":"arxiv","title":"A live lead","url":"http://arxiv.org/abs/2607.15399"}]}`)
				}
				if req.URL.Host == "export.arxiv.org" {
					return fakeResponse(200, arxivEmpty)
				}
				if req.URL.Host == "api.crossref.org" {
					return fakeResponse(200, `{"message":{"items":[]}}`)
				}
				if req.URL.Host == "api.datacite.org" {
					return fakeResponse(200, `{"data":[]}`)
				}
				if tc.err != nil {
					return nil, tc.err
				}
				return fakeResponse(tc.code, tc.raw)
			}))
			out, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{Query: "cycle double cover", Limit: 50})
			require.NoError(t, err)
			require.Len(t, out.Papers, 1)
			require.Equal(t, []string{statusEmpty, tc.want, statusOK}, []string{
				out.Coverage[0].Status, out.Coverage[1].Status, out.Coverage[2].Status,
			})
			if tc.want == statusEmpty {
				require.Empty(t, out.Degradations)
			} else {
				require.Len(t, out.Degradations, 1)
				require.Equal(t, tc.want, out.Degradations[0].Reason)
				require.Equal(t, openAlex, out.Degradations[0].Leg)
			}
		})
	}
}

func TestDefaultPaperSearchLeavesRegistryIndexesOptIn(t *testing.T) {
	var hosts []string
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		hosts = append(hosts, req.URL.Host)
		switch req.URL.Host {
		case "export.arxiv.org":
			return fakeResponse(200, arxivEmpty)
		case "api.openalex.org":
			return fakeResponse(200, `{"results":[],"meta":{"count":0}}`)
		case "delphi.science":
			return fakeResponse(200, `{"results":[]}`)
		default:
			t.Errorf("default search contacted opt-in provider %s", req.URL.Host)
			return fakeResponse(500, "")
		}
	}))
	out, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{Query: "public research"})
	require.NoError(t, err)
	require.Equal(t, []string{arxiv, openAlex, delphi}, []string{
		out.Coverage[0].Provider, out.Coverage[1].Provider, out.Coverage[2].Provider,
	})
	require.ElementsMatch(t, []string{"export.arxiv.org", "api.openalex.org", "delphi.science"}, hosts)
}

func TestScholarlyLemmasKeepNativeEvidenceAndProviderChoice(t *testing.T) { // [REQ:REQ-P1-014]
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/search":
			body, _ := io.ReadAll(req.Body)
			assert.JSONEq(t, `{"query":"projective modules","n_results":2}`, string(body))
			return fakeResponse(200, `{"theorems":[{"theorem_id":4,"name":"Theorem 5.11","body":"Projectivity descends.","link":null,"theorem_type":"theorem","similarity":0.9,"paper":{"paper_id":"1011.0038v1","source":"arXiv","title":"Faithfully flat descent"}},{"theorem_id":4,"body":"Duplicate."}]}`)
		case "/graph/embedding":
			assert.Equal(t, "formal", req.URL.Query().Get("formality"))
			return fakeResponse(200, `{"results":[{"statement_id":"formal-1","name":"Module.free_of_flat_of_isLocalRing","body":"theorem Module.free_of_flat_of_isLocalRing","formality":"formal","source":"Lean Repo","title":"Mathlib","kind":"theorem","similarity":0.7}]}`)
		case "/api/search":
			body, _ := io.ReadAll(req.Body)
			assert.JSONEq(t, `{"query":"projective modules","num_results":10}`, string(body))
			return fakeResponse(200, `[{"type":"paper","entity_name":"Corollary 7","doi":"doi.org/10.1007/BF01187350","title":"Projective and free modules","journal":"Math. Z.","statement":"A projective module is free.","candidate_id":"native:corollary:7"},{"candidate_id":"native:corollary:8","statement":"Second result"}]`)
		default:
			return nil, errors.New("unexpected lemma request")
		}
	}))
	theorems, err := s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{Query: "projective modules", Limit: 2})
	require.NoError(t, err)
	require.Len(t, theorems.Lemmas, 1)
	require.Equal(t, "theoremsearch:4", theorems.Lemmas[0].Id)
	require.Equal(t, "https://arxiv.org/abs/1011.0038v1", theorems.Lemmas[0].CanonicalUrl)
	require.Equal(t, 0.9, theorems.Lemmas[0].Score)

	formal, err := s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{Query: "projective modules", Formality: "formal"})
	require.NoError(t, err)
	require.Len(t, formal.Lemmas, 1)
	require.Equal(t, "lean4", formal.Lemmas[0].Prover)
	require.Equal(t, "https://api.theoremsearch.com/graph/statement/formal-1", formal.Lemmas[0].CanonicalUrl)

	matlasResult, err := s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{Query: "projective modules", Provider: matlas, Limit: 1})
	require.NoError(t, err)
	require.Len(t, matlasResult.Lemmas, 1)
	require.Equal(t, "10.1007/bf01187350", matlasResult.Lemmas[0].Doi)
	require.Equal(t, "https://doi.org/10.1007/bf01187350", matlasResult.Lemmas[0].CanonicalUrl)
}

func TestScholarlyInvalidInputNeverCallsUpstream(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		t.Errorf("invalid input reached %s", req.URL.Host)
		return nil, errors.New("unexpected egress")
	}))
	_, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{Query: "test", PublishedFrom: "2026-11-30", PublishedTo: "2026-11-29"})
	require.ErrorIs(t, err, ErrInvalidInput)
	_, err = s.SearchPapers(t.Context(), &pb.SearchPapersRequest{Query: strings.Repeat("a", maxQuery+1)})
	require.ErrorIs(t, err, ErrInvalidInput)
	_, err = s.SearchPapers(t.Context(), &pb.SearchPapersRequest{Query: "test", Provider: "https://localhost"})
	require.ErrorIs(t, err, ErrInvalidInput)
	_, err = s.LookupPaper(t.Context(), &pb.LookupPaperRequest{Id: "https://internal.local/abs/2607.15399v1"})
	require.ErrorIs(t, err, ErrInvalidInput)
	_, err = s.SearchLemmas(t.Context(), &pb.SearchLemmasRequest{Query: "test", Provider: matlas, Formality: "formal"})
	require.ErrorIs(t, err, ErrInvalidInput)
	require.Empty(t, publicLink("https://127.0.0.1/metadata"))
	require.Empty(t, publicLink("https://name@arxiv.org/abs/2607.15399v1"))
	require.ErrorIs(t, newPublicClient().CheckRedirect(nil, nil), http.ErrUseLastResponse)
}

func TestScholarlyCategoryUsesNativeScopeAndReportsUnsupported(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		query := req.URL.Query()
		switch req.URL.Host {
		case "export.arxiv.org":
			if query.Get("search_query") != `all:"cycle double cover" AND all:"proof" AND cat:math.CO` {
				t.Errorf("unexpected arXiv category request %q", query.Get("search_query"))
			}
			return fakeResponse(200, arxivHit)
		case "delphi.science":
			if query.Get("q") != `("cycle double cover" proof) AND cat:math.CO` {
				t.Errorf("unexpected Delphi category request %q", query.Get("q"))
			}
			return fakeResponse(200, `{"results":[]}`)
		case "api.crossref.org", "api.datacite.org":
			return fakeResponse(200, `{}`)
		default:
			t.Error("unsupported category escaped to another source")
			return fakeResponse(500, "")
		}
	}))
	out, err := s.SearchPapers(t.Context(), &pb.SearchPapersRequest{
		Query: `"cycle double cover" proof`, ArxivCategory: "math.co",
	})
	require.NoError(t, err)
	require.Len(t, out.Papers, 1)
	require.Equal(t, []string{"math.CO"}, out.Papers[0].Categories)
	require.Equal(t, "math.CO", out.Coverage[0].ArxivCategory)
	require.Equal(t, statusUnavailable, out.Coverage[1].Status)
	require.Len(t, out.Degradations, 1)
	require.False(t, out.Degradations[0].Retryable)
	require.Equal(t, statusEmpty, out.Coverage[2].Status)
}

func TestScholarlyPaperDeadlineReturnsPartialCoverage(t *testing.T) {
	s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "api.openalex.org" {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		if req.URL.Host == "export.arxiv.org" {
			return fakeResponse(200, arxivHit)
		}
		if req.URL.Host == "api.crossref.org" {
			return fakeResponse(200, `{"message":{"items":[]}}`)
		}
		if req.URL.Host == "api.datacite.org" {
			return fakeResponse(200, `{"data":[]}`)
		}
		return fakeResponse(200, `{"results":[]}`)
	}))
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	out, err := s.SearchPapers(ctx, &pb.SearchPapersRequest{Query: "cycle double cover"})
	require.NoError(t, err)
	require.Len(t, out.Papers, 1)
	require.Equal(t, statusOK, out.Coverage[0].Status)
	require.Equal(t, statusTimeout, out.Coverage[1].Status)
	require.Equal(t, statusEmpty, out.Coverage[2].Status)
}

func TestPaperSearchDeadlineBySelection(t *testing.T) {
	for _, tc := range []struct {
		name, provider string
		parent, want   time.Duration
	}{
		{"parallel", "", time.Minute, 3400 * time.Millisecond},
		{"selected", "arxiv", time.Minute, 12 * time.Second},
		{"caller", "arxiv", 2 * time.Second, 2 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), tc.parent)
			defer cancel()
			s := NewService(fakeDoer(func(req *http.Request) (*http.Response, error) {
				deadline, ok := req.Context().Deadline()
				assert.True(t, ok)
				assert.WithinDuration(t, time.Now().Add(tc.want), deadline, time.Second)
				if req.URL.Host == "export.arxiv.org" {
					return fakeResponse(200, arxivHit)
				}
				return fakeResponse(200, `{"results":[]}`)
			}))
			out, err := s.SearchPapers(ctx, &pb.SearchPapersRequest{Query: "cycle double cover", Provider: tc.provider})
			require.NoError(t, err)
			require.Len(t, out.Papers, 1)
		})
	}
}
