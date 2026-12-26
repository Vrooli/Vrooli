package livesearch

import (
	"context"
	"errors"
	"log"
	"math"

	"connectrpc.com/connect"

	livesearchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/shared"

	internallivesearch "web-search/internal/livesearch"
)

// Deps wires the seams the Connect live-search handler needs. The service owns
// the SearXNG client, cache, governor, and synthesizer; this handler only
// translates wire <-> domain.
type Deps struct {
	ResolveHub func(context.Context) (string, error)
	Service    *internallivesearch.Service
	Logger     *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler constructs the Connect live-search handler.
func NewConnectHandler(d Deps) *connectHandler {
	if d.Logger == nil {
		d.Logger = log.Default()
	}
	return &connectHandler{deps: d}
}

// Search runs the L0 live web search (and optional L1 synthesis) and projects
// the domain outcome onto the wire response. A degraded outcome (budget
// exhausted) is a successful response with degraded=true and empty results —
// not a Connect error — so callers can fall back gracefully.
func (h *connectHandler) Search(ctx context.Context, req *connect.Request[livesearchv1.SearchRequest]) (*connect.Response[livesearchv1.SearchResponse], error) {
	return h.run(ctx, req.Msg, nil)
}

func (h *connectHandler) run(ctx context.Context, req *livesearchv1.SearchRequest, provider internallivesearch.Provider) (*connect.Response[livesearchv1.SearchResponse], error) {
	in := internallivesearch.SearchInput{
		Query:      req.GetQuery(),
		Limit:      int(req.GetLimit()),
		Synthesize: req.GetSynthesize(),
	}
	var outcome internallivesearch.SearchOutcome
	var err error
	if provider != nil {
		outcome, err = h.deps.Service.SearchBound(ctx, in, provider)
	} else {
		outcome, err = h.deps.Service.Search(ctx, in)
	}
	if err != nil {
		var failure *boundFailure
		if errors.As(err, &failure) {
			return nil, connect.NewError(failure.code, failure)
		}
		h.deps.Logger.Printf("livesearch.Search: %v", err)
		if errors.Is(err, context.Canceled) {
			return nil, connect.NewError(connect.CodeCanceled, errors.New("live search request canceled"))
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, errors.New("live search request timed out"))
		}
		// Keep transport details in the service log. The public RPC only needs
		// to tell callers that its upstream is unavailable; returning the raw
		// error can disclose internal URLs and socket details.
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("live search upstream unavailable"))
	}

	resp := &livesearchv1.SearchResponse{
		Results:         make([]*sharedv1.SearchResult, 0, len(outcome.Results)),
		Cached:          outcome.Cached,
		Degraded:        outcome.Degraded,
		DegradedReason:  outcome.DegradedReason,
		DegradedEngines: engineIssuesToProto(outcome.DegradedEngines),
	}
	for _, r := range outcome.Results {
		resp.Results = append(resp.Results, resultToProto(r))
	}
	if outcome.Synthesis != nil {
		resp.Synthesis = synthesisToProto(outcome.Synthesis)
	}
	response := connect.NewResponse(resp)
	if provider != nil {
		response.Header().Set("Cache-Control", "no-store")
	}
	return response, nil
}

// engineIssuesToProto maps the per-query engine-degradation signal onto the
// wire shape (nil-safe: empty input yields nil, not an empty slice).
func engineIssuesToProto(issues []internallivesearch.EngineIssue) []*sharedv1.EngineIssue {
	if len(issues) == 0 {
		return nil
	}
	out := make([]*sharedv1.EngineIssue, 0, len(issues))
	for _, issue := range issues {
		out = append(out, &sharedv1.EngineIssue{Engine: issue.Engine, Reason: issue.Reason})
	}
	return out
}

func resultToProto(r internallivesearch.Result) *sharedv1.SearchResult {
	return &sharedv1.SearchResult{
		Url:      r.URL,
		Title:    r.Title,
		Snippet:  r.Snippet,
		Engine:   r.Engine,
		Score:    r.Score,
		Category: r.Category,
	}
}

func synthesisToProto(s *internallivesearch.Synthesis) *livesearchv1.Synthesis {
	out := &livesearchv1.Synthesis{
		Text:      s.Text,
		Abstained: s.Abstained,
		Citations: make([]*livesearchv1.Citation, 0, len(s.Citations)),
	}
	for _, c := range s.Citations {
		if c.ResultIndex < 0 || c.ResultIndex > math.MaxInt32 {
			continue
		}
		out.Citations = append(out.Citations, &livesearchv1.Citation{
			ResultIndex: int32(c.ResultIndex),
			Url:         c.URL,
			Title:       c.Title,
		})
	}
	return out
}
