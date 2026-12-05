// Package ledgerclient is the only source-ledger dependency of vrooli-memory.
// The memory scenario owns the harness projection/status state; the durable
// journal and all derived memory engines live behind this client.
package ledgerclient

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliutil"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	sourcefacetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets/facets_v1connect"
	sourceforest "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/forest"
	sourceforestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/forest/forest_v1connect"
	sourcejournalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
	sourcerecallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	sourcerulesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/rules/rules_v1connect"
	sourcescopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	sourcescopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

const (
	DefaultScope            = "agent-memory"
	RevisionHeader          = "X-Source-Ledger-Policy-Revision"
	ExpectedRevisionHeader  = "X-Source-Ledger-Expected-Revision"
	ExpectedOperationHeader = "X-Source-Ledger-Expected-Operation"
)

// Client holds Connect clients created once during startup. The private path
// reaches the socket directly. Shared requests use the cached scenario resolver
// so a port change or a delayed start can recover without restarting Memory.
type Client struct {
	BaseURL string
	Journal sourcejournalconnect.JournalServiceClient
	Facets  sourcefacetsconnect.FacetsServiceClient
	Forest  sourceforestconnect.ForestServiceClient
	Recall  sourcerecallconnect.RecallServiceClient
	Rules   sourcerulesconnect.ClassificationRulesServiceClient
	Scopes  sourcescopesconnect.ScopesServiceClient
}

func New() *Client {
	return newAt(localhttp.BaseURL, &ingressClient{
		private: privateHTTPClient(), browser: directHTTPClient(localhttp.NewScenarioBrowserTransport("source-ledger")),
		resolveShared: resolveLedger, network: directHTTPClient(nil),
	})
}

func resolveLedger(ctx context.Context) (*url.URL, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	baseURL, err := discovery.ResolveScenarioURLDefault(ctx, "source-ledger")
	if err != nil {
		return nil, err
	}
	shared, err := url.Parse(baseURL)
	if err != nil || (shared.Scheme != "http" && shared.Scheme != "https") || shared.Host == "" || shared.User != nil || shared.RawQuery != "" || shared.Fragment != "" {
		return nil, errors.New("invalid shared endpoint URL")
	}
	return shared, nil
}

// NewPrivate is reserved for installation work and owner-only handlers.
func NewPrivate() *Client {
	return newAt(localhttp.BaseURL, privateHTTPClient())
}

func privateHTTPClient() connect.HTTPClient {
	return privateLedgerHTTP{directHTTPClient(localhttp.NewScenarioTransport("source-ledger", false))}
}

func directHTTPClient(transport http.RoundTripper) *http.Client {
	return &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

type ingressClient struct {
	private, browser, network connect.HTTPClient
	resolveShared             func(context.Context) (*url.URL, error)
}

type privateLedgerHTTP struct{ *http.Client }

func (c privateLedgerHTTP) Do(req *http.Request) (*http.Response, error) {
	if database.IsTestMode(req.Context()) {
		req = req.Clone(req.Context())
		req.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
	}
	return c.Client.Do(req)
}

func (c *ingressClient) Do(req *http.Request) (*http.Response, error) {
	if localhttp.IsOwner(req.Context()) {
		return c.private.Do(req)
	}
	if localhttp.IsPersonalBrowser(req.Context()) {
		return c.browser.Do(req)
	}
	shared, err := c.resolveShared(req.Context())
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("source-ledger shared endpoint unavailable"))
	}
	request := req.Clone(req.Context())
	request.Host = ""
	request.URL.Scheme, request.URL.Host = shared.Scheme, shared.Host
	request.URL.Path = strings.TrimRight(shared.Path, "/") + req.URL.Path
	request.URL.RawPath = ""
	return c.network.Do(request)
}

func NewAt(baseURL string) *Client {
	return newAt(baseURL, directHTTPClient(nil))
}

func newAt(baseURL string, httpClient connect.HTTPClient) *Client {
	baseURL = strings.TrimRight(baseURL, "/")
	return &Client{
		BaseURL: baseURL,
		Journal: sourcejournalconnect.NewJournalServiceClient(httpClient, baseURL),
		Facets:  sourcefacetsconnect.NewFacetsServiceClient(httpClient, baseURL),
		Forest:  sourceforestconnect.NewForestServiceClient(httpClient, baseURL),
		Recall:  sourcerecallconnect.NewRecallServiceClient(httpClient, baseURL),
		Rules:   sourcerulesconnect.NewClassificationRulesServiceClient(httpClient, baseURL),
		Scopes:  sourcescopesconnect.NewScopesServiceClient(httpClient, baseURL),
	}
}

// NewWithClients is intended for focused tests of outage and projection
// behavior. Production code should use New so discovery is resolved once.
func NewWithClients(journal sourcejournalconnect.JournalServiceClient, facets sourcefacetsconnect.FacetsServiceClient, forest sourceforestconnect.ForestServiceClient, recall sourcerecallconnect.RecallServiceClient, rules sourcerulesconnect.ClassificationRulesServiceClient, scopes sourcescopesconnect.ScopesServiceClient) *Client {
	return &Client{Journal: journal, Facets: facets, Forest: forest, Recall: recall, Rules: rules, Scopes: scopes}
}

// UnavailableError is used below the transport boundary so projection and
// maintenance can distinguish a source-ledger outage from a bad request.
type UnavailableError struct {
	Operation string
	Err       error
}

func (e *UnavailableError) Error() string {
	return fmt.Sprintf("source-ledger %s unavailable: %v", e.Operation, e.Err)
}
func (e *UnavailableError) Unwrap() error { return e.Err }

func IsUnavailable(err error) bool {
	var unavailable *UnavailableError
	return errors.As(err, &unavailable) || connect.CodeOf(err) == connect.CodeUnavailable
}

func NormalizeError(operation string, err error) error {
	if err == nil {
		return nil
	}
	if connect.CodeOf(err) == connect.CodeUnavailable {
		return &UnavailableError{Operation: operation, Err: err}
	}
	return err
}

// Translate copies the wire-compatible source-ledger/memory protobuf shapes
// without coupling the public memory package to source-ledger package types.
// DiscardUnknown is deliberate: source-ledger may add response fields while
// preserving the older vrooli-memory public contract.
func Translate(in, out proto.Message) error {
	b, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(in)
	if err != nil {
		return err
	}
	return (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(b, out)
}

func TranslateWithScope(in, out proto.Message, scope string) error {
	if err := Translate(in, out); err != nil {
		return err
	}
	scope = NormalizeScope(scope)
	fields := out.ProtoReflect().Descriptor().Fields()
	field := fields.ByName(protoreflect.Name("scope"))
	if field != nil && field.Kind() == protoreflect.StringKind {
		out.ProtoReflect().Set(field, protoreflect.ValueOfString(scope))
	}
	return nil
}

// ScopeOf preserves an explicitly supplied scope when proxying a request to
// source-ledger. Requests without a scope use the same default as the ledger.
func ScopeOf(message proto.Message) string {
	if message != nil {
		field := message.ProtoReflect().Descriptor().Fields().ByName("scope")
		if field != nil && field.Kind() == protoreflect.StringKind {
			return NormalizeScope(message.ProtoReflect().Get(field).String())
		}
	}
	return DefaultScope
}

func NormalizeScope(scope string) string {
	if strings.TrimSpace(scope) == "" {
		return DefaultScope
	}
	return strings.TrimSpace(scope)
}

func ForwardHeaders(from, to http.Header) {
	// Source Ledger verifies each presented credential. Proxy, cookie, transport,
	// and owner markers are never copied from the caller to the backend.
	for _, key := range []string{"Authorization", "Cf-Access-Jwt-Assertion", "X-Correlation-Id", cliutil.HeaderAgentIdentityToken, cliutil.HeaderAgentOperationToken} {
		for _, value := range from.Values(key) {
			to.Add(key, value)
		}
	}
}

// VerifyRead asks Ledger to authorize release against the exact access and
// trust revisions from the response whose content is being assembled.
func VerifyRead(ctx context.Context, client sourcescopesconnect.ScopesServiceClient, scope, procedure, revision string, headers http.Header) error {
	if revision == "" {
		return connect.NewError(connect.CodeUnavailable, errors.New("source-ledger response has no policy revision"))
	}
	req := connect.NewRequest(&sourcescopes.GetPolicyRequest{Scope: NormalizeScope(scope)})
	ForwardHeaders(headers, req.Header())
	req.Header().Set(ExpectedRevisionHeader, revision)
	req.Header().Set(ExpectedOperationHeader, procedure)
	resp, err := client.GetPolicy(ctx, req)
	if err != nil {
		return RPCError("verify read policy", err)
	}
	if resp.Header().Get(RevisionHeader) != revision {
		return connect.NewError(connect.CodeAborted, errors.New("source-ledger policy changed during request"))
	}
	return nil
}

func RPCError(operation string, err error) error {
	if err == nil {
		return nil
	}
	err = NormalizeError(operation, err)
	if IsUnavailable(err) {
		return connect.NewError(connect.CodeUnavailable, err)
	}
	if code := connect.CodeOf(err); code != connect.CodeUnknown {
		return err
	}
	return connect.NewError(connect.CodeInternal, err)
}

type CompactionResult struct{ CompactedCount, EligibleFrontierBefore, EligibleFrontierAfter, Target int }

func (c *Client) ListScopes(ctx context.Context) ([]string, error) {
	resp, err := c.Scopes.ListScopes(ctx, connect.NewRequest(&sourcescopes.ListScopesRequest{}))
	if err != nil {
		return nil, NormalizeError("list scopes", err)
	}
	scopes := make([]string, 0, len(resp.Msg.GetScopes()))
	for _, scope := range resp.Msg.GetScopes() {
		if scope != nil && strings.TrimSpace(scope.GetId()) != "" {
			scopes = append(scopes, NormalizeScope(scope.GetId()))
		}
	}
	sort.Strings(scopes)
	return scopes, nil
}

func (c *Client) RunBounded(ctx context.Context, scope string, maxClusters int) (CompactionResult, error) {
	resp, err := c.Forest.RunCompactionPass(ctx, connect.NewRequest(&sourceforest.RunCompactionPassRequest{Scope: NormalizeScope(scope), MaxClusters: int32(maxClusters)}))
	if err != nil {
		return CompactionResult{}, NormalizeError("compaction", err)
	}
	return CompactionResult{CompactedCount: int(resp.Msg.GetCompactedCount()), EligibleFrontierBefore: int(resp.Msg.GetEligibleFrontierBefore()), EligibleFrontierAfter: int(resp.Msg.GetEligibleFrontierAfter()), Target: int(resp.Msg.GetTarget())}, nil
}
