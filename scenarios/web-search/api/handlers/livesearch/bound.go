package livesearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/hostedsearch"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/cli-core/keycatalog"
	livesearchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
)

func (h *connectHandler) SearchBound(ctx context.Context, req *connect.Request[livesearchv1.SearchBoundRequest]) (*connect.Response[livesearchv1.SearchResponse], error) {
	if provenance.FromContext(ctx).IsAgent() || req.Header().Get(cliutil.HeaderAgentIdentityToken) != "" || req.Header().Get(cliutil.HeaderAgentOperationToken) != "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("independent owner required"))
	}
	assertion := strings.TrimSpace(req.Header().Get("Cf-Access-Jwt-Assertion"))
	if assertion == "" {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("owner assertion required"))
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 10
	}
	in := hostedsearch.BoundRequest{ID: req.Msg.GetConnection(), Connector: req.Msg.GetProvider(), Query: req.Msg.GetQuery(), Limit: limit}
	if !in.Valid() {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("expected connection, search provider, query and limit 1–20"))
	}
	if h.deps.ResolveHub == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("Integration Hub unavailable"))
	}
	return h.run(ctx, &livesearchv1.SearchRequest{Query: in.Query, Limit: int32(limit), Synthesize: req.Msg.GetSynthesize()}, boundProvider{h.deps.ResolveHub, assertion, in})
}

type boundProvider struct {
	resolve   func(context.Context) (string, error)
	assertion string
	in        hostedsearch.BoundRequest
}
type boundFailure struct {
	code    connect.Code
	message string
}

func (f *boundFailure) Error() string { return f.message }

func (p boundProvider) Search(ctx context.Context, query string, limit int) (hostedsearch.SearchPage, error) {
	var page hostedsearch.SearchPage
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	base, err := p.resolve(ctx)
	if err != nil || !keycatalog.SecureBase(base) {
		return page, errors.New("integration hub unavailable")
	}
	p.in.Query, p.in.Limit = query, limit
	body, err := json.Marshal(p.in)
	if err != nil {
		return page, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+"/bound-search", bytes.NewReader(body))
	if err != nil {
		return page, errors.New("invalid integration hub route")
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Cf-Access-Jwt-Assertion", p.assertion)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(r)
	if err != nil {
		return page, errors.New("integration hub request failed")
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401:
		return page, &boundFailure{connect.CodeUnauthenticated, "sign in to Integration Hub"}
	case 403:
		return page, &boundFailure{connect.CodePermissionDenied, "bind the connection to web-search with context live-search"}
	case 404:
		return page, &boundFailure{connect.CodeNotFound, "provider connection not found"}
	case 409, 503:
		return page, &boundFailure{connect.CodeFailedPrecondition, "check the saved key in Integration Hub"}
	case 200:
	default:
		return page, errors.New("bound search failed")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, (2<<20)+1))
	if err != nil || len(raw) > 2<<20 || json.Unmarshal(raw, &page) != nil || page.Results == nil || len(page.Results) > limit {
		return hostedsearch.SearchPage{}, errors.New("invalid search response")
	}
	for _, hit := range page.Results {
		if hit.Engine != p.in.Connector {
			return hostedsearch.SearchPage{}, errors.New("unexpected search provider")
		}
	}
	return page, nil
}
