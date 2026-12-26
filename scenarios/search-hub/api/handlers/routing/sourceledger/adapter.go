package sourceledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	aisearch "github.com/vrooli/ai-go/search"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	filesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files/filesv1connect"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"

	"search-hub/internal/providers"
	"search-hub/internal/routing"
)

const (
	ledgerScenario = "source-ledger"
	ledgerRecallID = "source-ledger.scopes"
	ledgerFilesID  = "source-ledger.research"
)

type ledgerProofKey struct{}

// WithProof carries only evidence that can be presented to the exact
// Source Ledger service. The destination verifies its own audience and grant.
// Native bearer proof can be addressed directly to Source Ledger, so the
// Search Hub relying-party audience cannot be required to match it.
func WithProof(ctx context.Context, headers http.Header) context.Context {
	if localhttp.IsOwner(ctx) {
		return ctx
	}
	proof := make(http.Header)
	// Presented agent proof owns this request. Only the previously verified
	// pair can cross the hop, and a simultaneous bearer cannot broaden it.
	if headers.Get(cliutil.HeaderAgentIdentityToken) != "" || headers.Get(cliutil.HeaderAgentOperationToken) != "" {
		token := provenance.ForwardedIdentityToken(ctx)
		if token == "" {
			return ctx
		}
		operationToken := provenance.ForwardedOperationToken(ctx)
		if provenance.OperationProofOffered(ctx) && operationToken == "" {
			return ctx
		}
		proof.Set(cliutil.HeaderAgentIdentityToken, token)
		if operationToken != "" {
			proof.Set(cliutil.HeaderAgentOperationToken, operationToken)
		}
		return context.WithValue(ctx, ledgerProofKey{}, proof)
	}
	if values := headers.Values("Authorization"); len(values) == 1 && len(values[0]) <= 64*1024 {
		value := strings.TrimSpace(values[0])
		scheme, token, ok := strings.Cut(value, " ")
		if ok && strings.EqualFold(scheme, "Bearer") && token != "" && !strings.ContainsAny(token, " ,\t\r\n") {
			proof.Set("Authorization", value)
		}
	}
	principal, _ := identity.PrincipalFromContext(ctx)
	if principal.IsVerified() && principal.Source == identity.SourceCloudflareAccess {
		if values := headers.Values("Cf-Access-Jwt-Assertion"); len(values) == 1 {
			proof.Set("Cf-Access-Jwt-Assertion", values[0])
		}
	}
	if len(proof) == 0 {
		return ctx
	}
	return context.WithValue(ctx, ledgerProofKey{}, proof)
}

func ledgerProof(ctx context.Context) http.Header {
	proof, _ := ctx.Value(ledgerProofKey{}).(http.Header)
	return proof
}

// Adapter owns Source Ledger provider access. It uses private owner ingress or
// a trusted loopback destination and never follows a registry-supplied URL.
type Adapter struct {
	files    filesconnect.FilesServiceClient
	owner    *http.Client
	shared   *http.Client
	resolver routing.URLResolver
}

func New(resolver routing.URLResolver) *Adapter {
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	owner := &http.Client{Transport: localhttp.NewScenarioTransport(ledgerScenario, false), CheckRedirect: noRedirect}
	return &Adapter{
		owner:    owner,
		files:    filesconnect.NewFilesServiceClient(owner, localhttp.BaseURL),
		shared:   &http.Client{Transport: &http.Transport{DialContext: (&net.Dialer{}).DialContext, IdleConnTimeout: 90 * time.Second}, CheckRedirect: noRedirect},
		resolver: resolver,
	}
}

func (a *Adapter) Handles(id string) bool { return id == ledgerRecallID || id == ledgerFilesID }

// The recall and files APIs have different selectors. Never turn a
// selector that one cannot represent into an unrestricted read.
func ledgerScope(id string, scope aisearch.Scope) (string, bool) {
	switch id {
	case ledgerRecallID:
		return scope.Value, scope.Kind == aisearch.ScopeGlobal || scope.Kind == aisearch.ScopeScenario
	case ledgerFilesID:
		if scope.Kind == aisearch.ScopeGlobal {
			return "", true
		}
		topic, ok := strings.CutPrefix(strings.TrimSuffix(scope.Value, "/"), "topics/")
		return topic, scope.Kind == aisearch.ScopePath && ok && topic != "." && fs.ValidPath(topic) && !strings.ContainsAny(topic, "/\\")
	}
	return "", false
}

func ledgerCanSearch(ctx context.Context, id string, scope aisearch.Scope) bool {
	return localhttp.IsOwner(ctx) || (id == ledgerRecallID && scope.Kind == aisearch.ScopeScenario && len(ledgerProof(ctx)) > 0)
}

func (a *Adapter) BeginQuery(ctx context.Context, _ string) context.Context {
	return context.WithValue(ctx, ledgerReadSetKey{}, &ledgerReadSet{})
}

func (a *Adapter) AllowAutomatic(ctx context.Context, id, scope string) bool {
	parsed, err := aisearch.ParseScope(scope)
	_, supported := ledgerScope(id, parsed)
	return err == nil && supported && ledgerCanSearch(ctx, id, parsed)
}

func ledgerProviderPath(id string) string {
	if id == ledgerRecallID {
		return recallconnect.RecallServiceRecallProcedure
	}
	return filesconnect.FilesServiceSearchProcedure
}

func localLedgerBase(value string) (string, error) {
	endpoint, err := url.Parse(strings.TrimSpace(value))
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" ||
		endpoint.ForceQuery || endpoint.Fragment != "" || (endpoint.Path != "" && endpoint.Path != "/") ||
		!cliutil.TrustedIdentityDestination(&http.Request{URL: endpoint}) ||
		(endpoint.Scheme != "http" && endpoint.Scheme != "https") {
		return "", errors.New("Source Ledger endpoint is not a trusted loopback origin")
	}
	return strings.TrimRight(endpoint.String(), "/"), nil
}

func (a *Adapter) Search(ctx context.Context, d *registryv1.ProviderDescriptor, query string, limit int32, scope string) *routingv1.ProviderResultGroup {
	start := time.Now()
	id := d.GetProviderId()
	group := &routingv1.ProviderResultGroup{ProviderId: id}
	defer func() { group.LatencyMs = time.Since(start).Milliseconds() }()
	path := ledgerProviderPath(id)
	endpoint := d.GetEndpoint().GetHttpJson()
	if endpoint.GetScenarioId() != ledgerScenario || endpoint.GetPath() != path || providers.HTTPMethod(endpoint.GetMethod()) != http.MethodPost {
		return ledgerDegraded(group, "provider_configuration_invalid", "Source Ledger search registration is invalid.", false)
	}
	parsed, err := aisearch.ParseScope(scope)
	if err != nil || !ledgerCanSearch(ctx, id, parsed) {
		return ledgerDegraded(group, "corpus_access_required", "Source Ledger search needs private owner ingress or caller proof for an explicit scenario scope.", false)
	}

	selector, supported := ledgerScope(id, parsed)
	if !supported {
		return ledgerDegraded(group, "corpus_scope_unsupported", "Source Ledger cannot search this corpus within the requested scope.", false)
	}
	client, base := a.owner, localhttp.BaseURL
	private := localhttp.IsOwner(ctx)
	if !private {
		client = a.shared
		resolved, resolveErr := a.resolver.ResolveScenarioURL(ctx, ledgerScenario)
		if resolveErr != nil {
			return ledgerDegraded(group, "provider_unavailable", "Source Ledger shared ingress is unavailable.", true)
		}
		base, err = localLedgerBase(resolved)
		if err != nil {
			return ledgerDegraded(group, "provider_configuration_invalid", "Source Ledger shared ingress is unavailable.", false)
		}
	}
	// Distribution of access is owned by Source Ledger. Only its declared
	// read operations can use this bridge, with a request built independently
	// of registry headers or templates.
	payload := struct {
		Query string `json:"query"`
		Limit int32  `json:"limit"`
		Scope string `json:"scope,omitempty"`
		Topic string `json:"topic,omitempty"`
	}{Query: query, Limit: limit}
	if id == ledgerRecallID {
		payload.Scope = selector
	} else {
		payload.Topic = selector
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ledgerDegraded(group, "request_invalid", "Source Ledger query could not be encoded.", false)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, base+path, bytes.NewReader(body))
	if err != nil {
		return ledgerDegraded(group, "provider_configuration_invalid", "Source Ledger search request could not be created.", false)
	}
	if !private {
		request.Header = ledgerProof(ctx).Clone()
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			interrupted := routing.InterruptedProvider(ctx, id)
			*group = *interrupted
			return group
		}
		return ledgerDegraded(group, "provider_unavailable", "Source Ledger search ingress is unavailable.", true)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
		return ledgerDegraded(group, "corpus_access_denied", "Source Ledger did not grant access to the requested scope.", false)
	case http.StatusConflict, http.StatusPreconditionFailed, http.StatusServiceUnavailable:
		return ledgerDegraded(group, "corpus_access_unavailable", "Source Ledger could not confirm current corpus access.", true)
	default:
		return ledgerDegraded(group, "provider_unavailable", "Source Ledger search could not complete.", true)
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, routing.MaxProviderResponseBytes+1))
	if err != nil || len(responseBody) > routing.MaxProviderResponseBytes {
		return ledgerDegraded(group, "provider_response_invalid", "Source Ledger search response is unavailable.", true)
	}
	if id == ledgerRecallID {
		reads, _ := ctx.Value(ledgerReadSetKey{}).(*ledgerReadSet)
		if reads != nil {
			revision := singleRevision(response.Header, ledgerRevisionHeader)
			projection := singleRevision(response.Header, ledgerRecallRevisionHeader)
			if revision == "" || projection == "" {
				return ledgerDegraded(group, "corpus_revision_unavailable", "Source Ledger did not confirm both corpus access and recall revisions.", true)
			}
			reads.record(ledgerRead{client: client, base: base, scope: payload.Scope, revision: revision, projection: projection})
		}
	}
	mapped := routing.MapProviderGroup(group, d, responseBody, limit)
	expectedScope := payload.Scope
	if id == ledgerRecallID && expectedScope == "" {
		// Source Ledger normalizes an omitted selector to personal memory.
		expectedScope = "agent-memory"
	}
	for _, hit := range mapped.GetHits() {
		if expectedScope != "" && hit.GetMetadata().GetFields()["scope"].GetStringValue() != expectedScope ||
			payload.Topic != "" && (!fs.ValidPath(hit.GetId()) || !strings.HasPrefix(hit.GetId(), "topics/"+payload.Topic+"/")) {
			return ledgerDegraded(&routingv1.ProviderResultGroup{ProviderId: id}, "corpus_scope_mismatch", "Source Ledger could not confirm the requested scope.", false)
		}
	}
	return mapped
}

func ledgerDegraded(group *routingv1.ProviderResultGroup, reason, detail string, retryable bool) *routingv1.ProviderResultGroup {
	group.Degraded = true
	group.Note = detail
	group.Degradations = []*routingv1.ProviderDegradation{{Reason: reason, Leg: "access", Detail: detail, Retryable: retryable}}
	return group
}

func (a *Adapter) Finalize(ctx context.Context, groups []*routingv1.ProviderResultGroup) []routing.ProviderFinalization {
	reads, _ := ctx.Value(ledgerReadSetKey{}).(*ledgerReadSet)
	var invalid []routing.ProviderFinalization
	for _, g := range groups {
		id := g.GetProviderId()
		switch id {
		case ledgerRecallID:
			if g.GetDegraded() && len(g.GetHits()) == 0 && g.GetCount() == 0 && g.GetCoverage() == nil && g.GetNextCursor() == "" {
				continue
			}
			if reads != nil && reads.released(ctx) {
				continue
			}
		case ledgerFilesID:
			if len(g.GetHits()) == 0 || a.filesCurrent(ctx, g) {
				continue
			}
		default:
			continue
		}
		const reason = "corpus_revision_changed"
		g.Reset()
		g.ProviderId = id
		ledgerDegraded(g, reason, "Source Ledger could not confirm the corpus revision at release.", true)
		invalid = append(invalid, routing.ProviderFinalization{ProviderID: id, Reason: reason})
	}
	return invalid
}

func (a *Adapter) PreserveGrouping(id string) bool { return a.Handles(id) }

func (a *Adapter) AllowTelemetry(id string) bool { return !a.Handles(id) }

var _ routing.ProviderExtension = (*Adapter)(nil)
