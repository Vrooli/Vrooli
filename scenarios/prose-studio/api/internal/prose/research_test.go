package prose

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research/research_v1connect"
)

type researchStub struct {
	researchconnect.UnimplementedResearchServiceHandler
	answer  *researchv1.AnswerResponse
	failure connect.Code
}

func (s *researchStub) Answer(_ context.Context, r *connect.Request[researchv1.AnswerRequest]) (*connect.Response[researchv1.AnswerResponse], error) {
	if r.Msg.GetQuery() != "public topic" || r.Msg.GetMinimumSources() != 2 || r.Msg.GetEffort() != "l2" {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	if s.failure != 0 {
		return nil, connect.NewError(s.failure, errors.New("test lookup"))
	}
	return connect.NewResponse(s.answer), nil
}
func TestResearchEvidence(t *testing.T) {
	for _, b := range []Brief{{SourceURLs: []string{"https://example.com"}}, {Research: true, SourceURLs: []string{"file:///tmp"}}, {Research: true, ResearchQuery: "topic", SourceURLs: []string{"https://example.org"}}, {Research: true, SourceURLs: []string{"https://user:pw@example.org"}}} {
		require.Error(t, b.validateResearch())
	}
	stub := &researchStub{}
	_, handler := researchconnect.NewResearchServiceHandler(stub)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := researchconnect.NewResearchServiceClient(server.Client(), server.URL)
	for _, test := range []struct {
		second      string
		abstain, ok bool
	}{{"https://example.net", false, true}, {"https://example.net", true, false}, {"https://example.org/a", false, false}, {"javascript:void(0)", false, false}} {
		stub.answer = &researchv1.AnswerResponse{Abstained: test.abstain, Gaps: []string{"gap"}, Brief: &researchv1.Brief{Summary: "Verified result", Citations: []*researchv1.Citation{{Url: "https://example.org", Title: "First"}, {Url: test.second}}}}
		e, err := gatherEvidence(t.Context(), client, "public topic", nil)
		if !test.ok {
			require.Error(t, err)
			require.Empty(t, e.Summary)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, "Verified result", e.Summary)
		require.Equal(t, "First", e.Citations[0].Title)
		require.Equal(t, []string{"gap"}, e.Gaps)
	}
}

type sourceWriter struct {
	storyGateway
	live bool
}

func (g *sourceWriter) Generate(ctx context.Context, q GatewayRequest) ([]GatewayCandidate, error) {
	if !g.live {
		return g.storyGateway.Generate(ctx, q)
	}
	q.Locality = "local_only"
	g.calls = append(g.calls, q)
	return (HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}).Generate(ctx, q)
}
func TestLiveSourceWriting(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_SOURCE_TEST") != "1" {
		t.Skip("opt-in public source pinning")
	}
	service, _ := newTestService(t)
	gateway := &sourceWriter{live: os.Getenv("PROSE_STUDIO_LIVE_TEST") == "1"}
	service.gateway = gateway
	studio := NewStudio(service)
	if !gateway.live {
		studio.skills = func(context.Context, []string) ([]string, error) { return []string{"brief"}, nil }
	}
	run, err := studio.Submit(t.Context(), Brief{Count: 1, Message: "Write a 30-second educational script for a 10-year-old about why leaves turn yellow in autumn. Credit the sources in a separate production note.", Situation: "educational-video", Research: true, SourceURLs: []string{"https://www.nesdis.noaa.gov/about/k-12-education/understanding-our-planet/why-do-leaves-change-color", "https://www.nps.gov/articles/why-do-leaves-change-in-the-fall.htm"}}, false)
	require.NoError(t, err)
	require.NoError(t, studio.next(t.Context()))
	got, err := studio.Run(t.Context(), run.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status, got.Error)
	require.Len(t, got.Evidence.Citations, 2)
	require.Len(t, got.Drafts, 1)
	if gateway.live {
		require.Contains(t, got.Drafts[0], "chlorophyll")
		require.Contains(t, got.Drafts[0], "[1]")
		t.Log(got.Model, got.Drafts[0])
	}
	for _, c := range got.Evidence.Citations {
		require.NotEmpty(t, c.PassageID)
		require.NotEmpty(t, c.Excerpt)
		require.Contains(t, gateway.calls[0].Query, c.PassageID)
	}
}

func (s *researchStub) PinSourcePassages(_ context.Context, r *connect.Request[researchv1.PinSourcePassagesRequest]) (*connect.Response[researchv1.PinSourcePassagesResponse], error) {
	a := &researchv1.PinSourcePassagesResponse{AccessStatus: researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_ACCESS_RESTRICTED}
	if r.Msg.Url == "https://example.org/page" {
		a.AccessStatus = researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_READABLE
		a.Receipt = &researchv1.GetEvidenceReceiptResponse{ReceiptId: "page"}
		a.Passages = []*researchv1.GetEvidencePassageResponse{{ReceiptId: "page", PassageId: "opening", Content: "Read this."}}
		a.PassageTruncated = true
	}
	if len(a.Passages) == 0 {
		a.Recovery = &researchv1.SourceRecovery{Url: r.Msg.Url, Action: "user_review", Skill: "browser-agent-access", Instruction: "Ask for an authorized excerpt."}
	}
	return connect.NewResponse(a), nil
}

func TestNoDraftFromIncompleteSourceSet(t *testing.T) {
	_, h := researchconnect.NewResearchServiceHandler(&researchStub{})
	server := httptest.NewServer(h)
	defer server.Close()
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	s.research = func(ctx context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Empty(t, q)
		return gatherEvidence(ctx, researchconnect.NewResearchServiceClient(server.Client(), server.URL), q, urls)
	}
	r, err := s.Submit(t.Context(), Brief{Message: "Do not use as search terms", Situation: "email", Research: true, SourceURLs: []string{"https://example.org/page", "https://example.net/blocked"}}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(t.Context()))
	got, err := s.Run(t.Context(), r.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	require.Contains(t, got.Error, "source 2")
	require.Contains(t, got.Error, "authorized excerpt")
	require.Len(t, got.Evidence.Recovery, 1)
	require.Equal(t, "user_review", got.Evidence.Recovery[0].Action)
	require.Len(t, got.Evidence.Citations, 1)
	require.True(t, got.Evidence.Citations[0].Truncated)
	require.Empty(t, gateway.calls)
	input := RecoveryRequest{Sources: []BrowserSource{{URL: "https://example.net/alternate", RetrievedAt: "2026-05-01T12:00:00Z", Excerpt: "Tuesday"}}}
	hints, err := got.Handoff()
	require.NoError(t, err)
	require.Equal(t, 1, hints.Retained)
	require.Zero(t, hints.Remaining)
	s.research = func(context.Context, string, []string) (*ResearchEvidence, error) {
		t.Fatal("already pinned page fetched twice")
		return nil, nil
	}
	fresh, err := s.Recover(t.Context(), got.ID, input)
	require.NoError(t, err)
	require.Empty(t, fresh.Request.SourceURLs)
	require.True(t, fresh.Request.LocalOnly)
	require.False(t, fresh.Request.Research)
	require.NoError(t, s.next(t.Context()))
	final, err := s.Run(t.Context(), fresh.ID)
	require.NoError(t, err)
	require.Equal(t, "done", final.Status, final.Error)
	require.Len(t, final.Evidence.Citations, 2)
	require.Equal(t, got.Evidence.Citations[0], final.Evidence.Citations[0])
	require.Equal(t, []string{"https://example.org/page", "https://example.net/alternate"}, final.Sources)
	require.Empty(t, final.Evidence.Recovery)
	require.Equal(t, "page", final.Evidence.Citations[0].ReceiptID)
	require.Equal(t, "browser", final.Evidence.Citations[1].Origin)
}

func TestBrowserSources(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	s.research = func(context.Context, string, []string) (*ResearchEvidence, error) {
		t.Fatal("browser evidence must not cause a web request")
		return nil, nil
	}
	src := BrowserSource{URL: "https://example.org/updates", Title: "Schedule", RetrievedAt: "2026-01-04T08:15:00Z", Excerpt: "The workshop opens on Tuesday."}
	b := Brief{Situation: "email", Message: "Write a note", LocalOnly: true, Count: 1, BrowserSources: []BrowserSource{src}}
	for _, manual := range []bool{false, true} {
		if manual {
			b.Draft = "My edited note"
		}
		r, err := s.Submit(t.Context(), b, manual)
		require.NoError(t, err)
		if !manual {
			require.NoError(t, s.next(t.Context()))
		}
		got, err := s.Run(t.Context(), r.ID)
		require.NoError(t, err)
		require.Equal(t, "done", got.Status, got.Error)
		require.NotNil(t, got.Evidence)
		require.Equal(t, []ResearchCitation{{Origin: "browser", URL: src.URL, Title: src.Title, RetrievedAt: src.RetrievedAt, Excerpt: src.Excerpt}}, got.Evidence.Citations)
	}
	require.Len(t, gateway.calls, 1)
	require.Contains(t, gateway.calls[0].Query, src.Excerpt)
	require.Equal(t, "local_only", gateway.calls[0].Locality)
	for _, field := range []string{"excerpt", "url", "time", "duplicate"} {
		bad := src
		switch field {
		case "excerpt":
			bad.Excerpt = " "
		case "url":
			bad.URL = "https://user:pass@example.org"
		case "time":
			bad.RetrievedAt = "yesterday"
		case "duplicate":
			b.SourceURLs = []string{bad.URL}
			b.Research = true
		}
		b.BrowserSources = []BrowserSource{bad}
		require.Error(t, b.validateResearch(), field)
	}
}

func TestBrowserSourceAndRemoteResearchRemainSeparate(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	src := BrowserSource{URL: "https://example.org/workshop", RetrievedAt: "2026-01-04T08:15:00Z", Excerpt: "Workshop starts Tuesday."}
	b := Brief{Situation: "email", Message: "Internal brief", Research: true, ResearchQuery: "Public question", Count: 1, BrowserSources: []BrowserSource{src}}
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Equal(t, "Public question", q)
		require.Empty(t, urls)
		return &ResearchEvidence{Gaps: []string{"insufficient sources"}}, errors.New("abstained")
	}
	r, err := s.Submit(t.Context(), b, false)
	require.NoError(t, err)
	require.NoError(t, s.next(t.Context()))
	got, err := s.Run(t.Context(), r.ID)
	require.NoError(t, err)
	require.Equal(t, "failed", got.Status)
	require.Empty(t, gateway.calls)
	require.Empty(t, got.Evidence.Citations)
	require.Equal(t, []string{"insufficient sources"}, got.Evidence.Gaps)
	b.ResearchQuery = ""
	b.SourceURLs = []string{"https://example.net/news"}
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Empty(t, q)
		require.Equal(t, b.SourceURLs, urls)
		return &ResearchEvidence{Citations: []ResearchCitation{{URL: urls[0], ReceiptID: "receipt1", Excerpt: "Registration open."}}}, nil
	}
	r, err = s.Submit(t.Context(), b, false)
	require.NoError(t, err)
	require.NoError(t, s.next(t.Context()))
	got, err = s.Run(t.Context(), r.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status, got.Error)
	require.Len(t, got.Evidence.Citations, 2)
	require.Equal(t, "receipt1", got.Evidence.Citations[0].ReceiptID)
	require.Empty(t, got.Evidence.Citations[1].ReceiptID)
	require.Equal(t, "browser", got.Evidence.Citations[1].Origin)
	require.Contains(t, gateway.calls[0].Query, src.Excerpt)
	require.Contains(t, gateway.calls[0].Query, "Registration open.")
}

func TestRecoveryPrivacyAndLocalDraft(t *testing.T) {
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	calls := 0
	s.research = func(_ context.Context, q string, _ []string) (*ResearchEvidence, error) {
		calls++
		return &ResearchEvidence{Query: q, Recovery: []RecoveryStep{{URL: "https://example.org/page?private=yes#private", Action: "browser_review", Skill: "browser-agent-access", ReceiptID: "r1"}}}, errors.New("abstained")
	}
	ctx := t.Context()
	r, err := s.Submit(ctx, Brief{Message: "private instruction", Context: "private notes", Draft: "private draft", Research: true, Situation: "email", Count: 1}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	old, err := s.Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, "private instruction", old.Evidence.Query)
	handoff, err := old.Handoff()
	require.NoError(t, err)
	require.True(t, handoff.AcceptsExcerpt)
	require.Empty(t, handoff.Question)
	require.Equal(t, "https://example.org/page", handoff.Steps[0].URL)
	require.Contains(t, old.Evidence.Recovery[0].URL, "private")
	input := RecoveryRequest{Sources: []BrowserSource{{URL: "https://example.org/page", RetrievedAt: "2026-05-01T12:00:00Z", Excerpt: "The workshop opens on Tuesday."}}}
	s.skills = func(context.Context, []string) ([]string, error) {
		return nil, errors.New("simulated Prompt Manager restart")
	}
	fresh, err := s.Recover(ctx, old.ID, input)
	require.NoError(t, err)
	require.NotEqual(t, old.ID, fresh.ID)
	require.True(t, fresh.Request.LocalOnly)
	require.False(t, fresh.Request.Research)
	require.Equal(t, old.Request.Draft, fresh.Request.Draft)
	require.NoError(t, s.next(ctx))
	got, err := s.Run(ctx, fresh.ID)
	require.NoError(t, err)
	require.Equal(t, "done", got.Status, got.Error)
	require.Equal(t, r.ID, got.RecoveredFrom)
	require.Equal(t, old.Guidance, got.Guidance)
	require.Equal(t, 1, calls)
	require.Equal(t, "local_only", gateway.calls[0].Locality)
	require.Equal(t, "browser", got.Evidence.Citations[0].Origin)
	require.Empty(t, got.Evidence.Citations[0].ReceiptID)
	_, err = s.Recover(ctx, got.ID, input)
	require.Error(t, err)
	original, err := s.Run(ctx, r.ID)
	require.NoError(t, err)
	require.Equal(t, old, original)
	old.Evidence.Recovery[0].Action = "wait"
	require.NoError(t, s.persist(ctx, old))
	_, err = s.Recover(ctx, r.ID, input)
	require.Error(t, err)
}

func TestUnavailableDiscoveryHandoff(t *testing.T) {
	ctx := t.Context()
	stub := &researchStub{failure: connect.CodeUnavailable}
	_, handler := researchconnect.NewResearchServiceHandler(stub)
	server := httptest.NewServer(handler)
	defer server.Close()
	client := researchconnect.NewResearchServiceClient(server.Client(), server.URL)
	service, _ := newTestService(t)
	gateway := &storyGateway{}
	service.gateway = gateway
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return []string{"email guidance"}, nil }
	s.research = func(ctx context.Context, q string, urls []string) (*ResearchEvidence, error) {
		return gatherEvidence(ctx, client, q, urls)
	}
	first, err := s.Submit(ctx, Brief{Message: "private brief", Research: true, ResearchQuery: "public topic", Situation: "email", Count: 1}, false)
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	failed, err := s.Run(ctx, first.ID)
	require.NoError(t, err)
	h, err := failed.Handoff()
	require.NoError(t, err)
	require.Equal(t, "public topic", h.Question)
	require.True(t, h.AcceptsExcerpt)
	require.Len(t, h.Steps, 1)
	require.Equal(t, "source_discovery", h.Steps[0].Action)
	require.Empty(t, h.Steps[0].URL)
	require.Empty(t, h.Steps[0].ReceiptID)
	require.Empty(t, gateway.calls)
	next, err := s.Recover(ctx, first.ID, RecoveryRequest{Sources: []BrowserSource{{URL: "https://example.org/new", RetrievedAt: "2026-05-01T12:00:00Z", Excerpt: "An observed passage."}}})
	require.NoError(t, err)
	require.NoError(t, s.next(ctx))
	done, err := s.Run(ctx, next.ID)
	require.NoError(t, err)
	require.Equal(t, "done", done.Status)
	require.Equal(t, "local_only", gateway.calls[0].Locality)
	require.Equal(t, "browser", done.Evidence.Citations[0].Origin)
	require.Empty(t, done.Evidence.Summary)
	for _, code := range []connect.Code{connect.CodePermissionDenied, connect.CodeResourceExhausted, connect.CodeCanceled} {
		stub.failure = code
		e, err := gatherEvidence(ctx, client, "public topic", nil)
		require.Error(t, err)
		require.Empty(t, e.Recovery)
	}
}

func TestRecoveryFetchesOnlyUnreadSuffixAcrossFailures(t *testing.T) {
	service, _ := newTestService(t)
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	s.skills = func(context.Context, []string) ([]string, error) { return nil, nil }
	ctx := t.Context()
	pages := []string{"https://a.example/start", "https://b.example/one", "https://c.example/middle", "https://d.example/two"}
	var calls [][]string
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Empty(t, q)
		calls = append(calls, urls)
		require.Len(t, urls, 6-2*len(calls))
		return &ResearchEvidence{Citations: []ResearchCitation{{URL: urls[0], ReceiptID: "receipt-" + urls[0], PassageID: "passage", Excerpt: "Original excerpt", RetrievedAt: "2026-04-01T10:00:00Z"}}, Recovery: []RecoveryStep{{URL: "https://redirect.example/", Action: "user_review", Skill: "browser-agent-access"}}}, errors.New("restricted")
	}
	first, err := s.Submit(ctx, Brief{Message: "Draft", Situation: "email", Research: true, SourceURLs: pages, Count: 1}, false)
	require.NoError(t, err)
	finish := func(id string) Run {
		require.NoError(t, s.next(ctx))
		r, e := s.Run(ctx, id)
		require.NoError(t, e)
		return r
	}
	failed := finish(first.ID)
	h, err := failed.Handoff()
	require.NoError(t, err)
	require.Equal(t, 2, h.Remaining)
	input := RecoveryRequest{Sources: []BrowserSource{{URL: pages[1], RetrievedAt: "2026-05-01T12:00:00Z", Excerpt: "Observed first"}}}
	_, err = s.Recover(ctx, failed.ID, input)
	require.ErrorContains(t, err, "--retry-remaining")
	input.RetryRemaining = true
	next, err := s.Recover(ctx, failed.ID, input)
	require.NoError(t, err)
	second := finish(next.ID)
	require.Equal(t, [][]string{pages, pages[2:]}, calls)
	require.Empty(t, g.calls)
	h, err = second.Handoff()
	require.NoError(t, err)
	require.Equal(t, 2, h.Retained)
	require.Zero(t, h.Remaining)
	input.RetryRemaining = false
	input.Sources[0].URL = pages[0]
	_, err = s.Recover(ctx, second.ID, input)
	require.ErrorContains(t, err, "distinct")
	input.Sources[0].URL = pages[3]
	input.Sources[0].Excerpt = "Observed second"
	last, err := s.Recover(ctx, second.ID, input)
	require.NoError(t, err)
	done := finish(last.ID)
	require.Equal(t, "done", done.Status, done.Error)
	require.Len(t, calls, 2)
	require.Len(t, g.calls, 1)
	require.Equal(t, "local_only", g.calls[0].Locality)
	require.Len(t, done.Evidence.Citations, 4)
	require.Equal(t, second.Evidence.Citations, done.Evidence.Citations[:2])
	require.Equal(t, []string{pages[0], pages[2], pages[1], pages[3]}, done.Sources)
	require.Contains(t, g.calls[0].Query, "Observed first")
	require.Contains(t, g.calls[0].Query, "Observed second")
}

func TestRecoveryPermissionCoversOnlyUnreadPages(t *testing.T) {
	service, _ := newTestService(t)
	g := &storyGateway{}
	service.gateway = g
	s := NewStudio(service)
	ctx := t.Context()
	old := Run{ID: "partial", Status: "failed", Error: "research: unavailable", Situation: &Situation{ID: "email"}, Guidance: []string{"email"}, Request: Brief{Message: "Draft", Count: 1, Research: true, SourceURLs: []string{"https://a.example", "https://b.example"}}, Evidence: &ResearchEvidence{Recovery: []RecoveryStep{{Skill: "browser-agent-access", Action: "browser_review"}}}}
	require.NoError(t, s.persist(ctx, old))
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		require.Empty(t, q)
		require.Equal(t, []string{"https://b.example"}, urls)
		return &ResearchEvidence{Citations: []ResearchCitation{{URL: urls[0], ReceiptID: "b", PassageID: "b1", Excerpt: "B"}}}, nil
	}
	next, err := s.Recover(ctx, old.ID, RecoveryRequest{RetryRemaining: true, Sources: []BrowserSource{{URL: "https://a.example", Excerpt: "A", RetrievedAt: "2026-05-01T12:00:00Z"}}})
	require.NoError(t, err)
	require.True(t, next.Request.Research)
	require.NoError(t, s.next(ctx))
	require.Len(t, g.calls, 1)
	require.Equal(t, "local_only", g.calls[0].Locality)
}

func TestPreviewSourcesNeverInfersPrivateInput(t *testing.T) {
	service, _ := newTestService(t)
	s := NewStudio(service)
	calls := 0
	s.research = func(_ context.Context, q string, urls []string) (*ResearchEvidence, error) {
		calls++
		require.Empty(t, q)
		require.Equal(t, []string{"https://example.org/report"}, urls)
		return &ResearchEvidence{Citations: []ResearchCitation{{URL: urls[0], ReceiptID: "r", PassageID: "p", Excerpt: "checked"}}}, nil
	}
	for _, bad := range []PublicLookup{{}, {Query: " "}, {URLs: []string{"file:///notes"}}, {Query: "question", URLs: []string{"https://example.org"}}} {
		_, err := s.PreviewSources(t.Context(), bad)
		require.Error(t, err)
	}
	require.Zero(t, calls)
	result, err := s.PreviewSources(t.Context(), PublicLookup{URLs: []string{"https://example.org/report"}})
	require.NoError(t, err)
	require.Equal(t, "p", result.Citations[0].PassageID)
	require.Equal(t, 1, calls)
}
