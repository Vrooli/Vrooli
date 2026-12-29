package prose

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	researchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research/research_v1connect"
)

// BrowserSource deliberately has no receipt fields. An observation is provided
// by the writer and is never a substitute for a Web Search verification.
type BrowserSource struct {
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	RetrievedAt string `json:"retrievedAt"`
	Excerpt     string `json:"excerpt"`
}

func (r *Run) attachBrowserSources() {
	if len(r.Request.BrowserSources) == 0 || (r.Request.RevisionOf != "" && r.Evidence != nil) {
		return
	}
	if r.Evidence == nil {
		r.Evidence = &ResearchEvidence{}
	}
	for _, b := range r.Request.BrowserSources {
		r.Evidence.Citations = append(r.Evidence.Citations, ResearchCitation{Origin: "browser", URL: b.URL, Title: b.Title, RetrievedAt: b.RetrievedAt, Excerpt: b.Excerpt})
		r.Sources = append(r.Sources, b.URL)
	}
}

type ResearchCitation struct {
	Origin      string `json:"origin,omitempty"`
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	RetrievedAt string `json:"retrievedAt,omitempty"`
	ReceiptID   string `json:"receiptId,omitempty"`
	PassageID   string `json:"passageId,omitempty"`
	Excerpt     string `json:"excerpt,omitempty"`
	Truncated   bool   `json:"truncated,omitempty"`
}
type RecoveryStep struct {
	URL         string `json:"url,omitempty"`
	Reason      string `json:"reason"`
	Action      string `json:"action"`
	Instruction string `json:"instruction"`
	Skill       string `json:"skill,omitempty"`
	ReceiptID   string `json:"receiptId,omitempty"`
	HTTPStatus  int32  `json:"httpStatus,omitempty"`
}

func (e *ResearchEvidence) addRecovery(steps ...*researchv1.SourceRecovery) {
	for _, step := range steps {
		if step == nil {
			continue
		}
		e.Recovery = append(e.Recovery, RecoveryStep{URL: step.GetUrl(), Reason: step.GetReason(), Action: step.GetAction(), Instruction: step.GetInstruction(), Skill: step.GetSkill(), ReceiptID: step.GetReceiptId(), HTTPStatus: step.GetHttpStatus()})
	}
}

type ResearchEvidence struct {
	Recovery  []RecoveryStep     `json:"recovery,omitempty"`
	Query     string             `json:"query,omitempty"`
	Summary   string             `json:"summary,omitempty"`
	Citations []ResearchCitation `json:"citations,omitempty"`
	Gaps      []string           `json:"gaps,omitempty"`
}

func sourceHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	return strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
}

func (b Brief) validateResearch() error {
	q := strings.TrimSpace(b.ResearchQuery)
	if !b.Research && (len(b.SourceURLs) > 0 || q != "") {
		return errors.New("enable research to supply a query or source URLs")
	}
	if len(q) > 1000 {
		return errors.New("use a shorter research question (maximum 1000 bytes)")
	}
	if len(b.SourceURLs) > 0 && q != "" {
		return errors.New("choose a research question or specific URLs")
	}
	return b.validateSources()
}

func (b Brief) validateSources() error {
	if len(b.SourceURLs) > 4 {
		return errors.New("select up to four source URLs")
	}
	seen := map[string]bool{}
	for _, raw := range b.SourceURLs {
		if len(raw) > 2048 || sourceHost(raw) == "" || seen[raw] {
			return errors.New("supply distinct HTTP or HTTPS source URLs without credentials")
		}
		seen[raw] = true
	}
	if len(b.BrowserSources)+len(b.SourceURLs) > 4 {
		return errors.New("choose up to four browser excerpts and exact URLs combined")
	}
	for _, src := range b.BrowserSources {
		if err := src.validate(seen); err != nil {
			return err
		}
	}
	return nil
}

func (src BrowserSource) validate(seen map[string]bool) error {
	if len(src.URL) > 2048 || sourceHost(src.URL) == "" || seen[src.URL] || strings.ContainsAny(src.URL, " \t\r\n\\") {
		return errors.New("supply a distinct HTTP or HTTPS address without credentials for each browser excerpt")
	}
	seen[src.URL] = true
	if _, err := time.Parse(time.RFC3339, src.RetrievedAt); err != nil {
		return errors.New("browser excerpts need the retrieval time in RFC3339 format")
	}
	if strings.TrimSpace(src.Excerpt) == "" || len(src.Excerpt) > 6000 || len(src.Title) > 512 {
		return errors.New("include a browser excerpt of up to 6000 bytes and optional title of up to 512 bytes")
	}
	return nil
}

// No publisher has been checked on an unavailable query service. Do not
// invent a URL, receipt or permission, or expose the fallback writing brief.
func discoveryUnavailable(query string) *ResearchEvidence {
	return &ResearchEvidence{Query: query, Recovery: []RecoveryStep{{Reason: "live_research_unavailable", Action: "source_discovery", Skill: "browser-agent-access", Instruction: "Search is unavailable. Use an authorized browser in the current harness to locate permitted primary sources for the public question. Keep source and date constraints. Respect denials and retry windows. Return the final URLs, visible passages and times checked. Report gaps separately."}}}
}

var errSearchOffline = errors.New("Web Search is unavailable. Check the integration in Settings, or paste an excerpt and its source in the brief.")

func researchAnswer(ctx context.Context, query string, urls []string) (*ResearchEvidence, error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "web-search")
	if err != nil {
		if ctx.Err() == nil && len(urls) == 0 {
			return discoveryUnavailable(query), errSearchOffline
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errSearchOffline
	}
	return gatherEvidence(ctx, researchconnect.NewResearchServiceClient(http.DefaultClient, base), query, urls)
}

// Web Search owns destination checks, retrieval, retention and evidence policy.
// A failed synthesis never silently turns into a less rigorous search.
func gatherEvidence(ctx context.Context, client researchconnect.ResearchServiceClient, query string, urls []string) (*ResearchEvidence, error) {
	e := &ResearchEvidence{Query: query}
	if len(urls) > 0 {
		for i, raw := range urls {
			if err := e.pinSource(ctx, client, raw, i+1); err != nil {
				return e, err
			}
		}
		return e, nil
	}
	res, err := client.Answer(ctx, connect.NewRequest(&researchv1.AnswerRequest{Query: query, Effort: "l2", TopN: 5, MinimumSources: 2}))
	if err != nil {
		if ctx.Err() == nil && connect.CodeOf(err) == connect.CodeUnavailable {
			return discoveryUnavailable(query), err
		}
		return e, err
	}
	return e, e.acceptAnswer(res.Msg)
}

func (e *ResearchEvidence) pinSource(ctx context.Context, client researchconnect.ResearchServiceClient, raw string, position int) error {
	res, err := client.PinSourcePassages(ctx, connect.NewRequest(&researchv1.PinSourcePassagesRequest{Url: raw, MaxPassageBytes: 3000}))
	if err != nil {
		return fmt.Errorf("read source %d: %w", position, err)
	}
	a := res.Msg
	e.addRecovery(a.GetRecovery())
	if a.GetAccessStatus() != researchv1.SourceAccessStatus_SOURCE_ACCESS_STATUS_READABLE || len(a.GetPassages()) == 0 {
		if next := a.GetRecovery(); next != nil {
			return fmt.Errorf("source %d could not be read. %s", position, next.GetInstruction())
		}
		return fmt.Errorf("source %d could not be read (%s). Replace it or supply the text as background", position, a.GetAccessStatus())
	}
	p := a.GetPassages()[0]
	if strings.TrimSpace(p.GetContent()) == "" || p.GetReceiptId() == "" || p.GetReceiptId() != a.GetReceipt().GetReceiptId() || p.GetPassageId() == "" {
		return fmt.Errorf("source %d has no traceable passage", position)
	}
	e.Citations = append(e.Citations, ResearchCitation{URL: raw, RetrievedAt: a.GetReceipt().GetRetrievedAt(), ReceiptID: p.GetReceiptId(), PassageID: p.GetPassageId(), Excerpt: p.GetContent(), Truncated: a.GetPassageTruncated()})
	return nil
}

func (e *ResearchEvidence) acceptAnswer(a *researchv1.AnswerResponse) error {
	e.addRecovery(a.GetRecovery()...)
	e.Gaps = a.GetGaps()
	if a.GetAbstained() || strings.TrimSpace(a.GetBrief().GetSummary()) == "" {
		if len(e.Recovery) == 1 && e.Recovery[0].URL == "" {
			return fmt.Errorf("web search could not establish the claim (%s). %s", a.GetReason(), e.Recovery[0].Instruction)
		}
		return fmt.Errorf("web search could not establish the claim (%s). Try a narrower question or provide exact source URLs", a.GetReason())
	}
	hosts := map[string]bool{}
	for _, c := range a.GetBrief().GetCitations() {
		host := sourceHost(c.GetUrl())
		if host == "" {
			return errors.New("unusable research citation")
		}
		hosts[host] = true
		e.Citations = append(e.Citations, ResearchCitation{URL: c.GetUrl(), Title: c.GetTitle(), RetrievedAt: c.GetRetrievedAt()})
	}
	if len(hosts) < 2 {
		return errors.New("research requires citations from at least two hosts")
	}
	e.Summary = a.GetBrief().GetSummary()
	return nil
}

// collectResearch carries a recovered prefix of pinned passages across a
// second failure, keeping the next failed index relative to the full set.
func (s *Studio) collectResearch(ctx context.Context, r *Run) error {
	b := r.Request
	if b.Research {
		if err := s.lookUpEvidence(ctx, r); err != nil {
			return err
		}
	}
	if r.Evidence != nil && b.RevisionOf == "" {
		for _, citation := range r.Evidence.Citations {
			r.Sources = append(r.Sources, citation.URL)
		}
	}
	return nil
}

func (s *Studio) lookUpEvidence(ctx context.Context, r *Run) error {
	b := r.Request
	query := strings.TrimSpace(b.ResearchQuery)
	if query == "" && len(b.SourceURLs) == 0 {
		query = b.Message
	}
	pages := b.SourceURLs
	var pins []ResearchCitation
	if r.RecoveredFrom != "" && r.Evidence != nil {
		pins = r.Evidence.Citations
		if len(pins) >= len(pages) {
			return errors.New("missing unread page in recovery request")
		}
		pages = pages[len(pins):]
	}
	evidence, err := s.research(ctx, query, pages)
	if len(pins) > 0 {
		if evidence == nil {
			evidence = &ResearchEvidence{}
		}
		evidence.Citations = append(pins, evidence.Citations...)
	}
	r.Evidence = evidence
	if err != nil {
		return fmt.Errorf("research: %w", err)
	}
	return nil
}

// PublicLookup deliberately has no manuscript, project identifier or implicit
// fallback. The caller reviews the public input before requesting a lookup.
type PublicLookup struct {
	Query string   `json:"query"`
	URLs  []string `json:"urls"`
}

func (s *Studio) PreviewSources(ctx context.Context, input PublicLookup) (*ResearchEvidence, error) {
	q := strings.TrimSpace(input.Query)
	if q == "" && len(input.URLs) == 0 {
		return nil, errors.New("provide a public question or at least one URL")
	}
	if err := (Brief{Research: true, ResearchQuery: q, SourceURLs: input.URLs}).validateResearch(); err != nil {
		return nil, err
	}
	result, err := s.research(ctx, q, input.URLs)
	if err != nil {
		return nil, err
	}
	if result == nil || len(result.Citations) == 0 {
		return nil, errors.New("no sources returned. Try an exact public URL")
	}
	return result, nil
}
