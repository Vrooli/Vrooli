package access

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"

	"source-ledger/internal/policy"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	facets "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/facets/facets_v1connect"
	files "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files/filesv1connect"
	forest "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/forest/forest_v1connect"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/journal/journal_v1connect"
	publications "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/publications/publications_v1connect"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	rulesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/rules"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
	vectors "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/vector/vector_v1connect"
)

const (
	RecallRevisionHeader    = "X-Source-Ledger-Recall-Revision"
	RevisionHeader          = "X-Source-Ledger-Policy-Revision"
	ExpectedRevisionHeader  = "X-Source-Ledger-Expected-Revision"
	ExpectedOperationHeader = "X-Source-Ledger-Expected-Operation"
	publicationPublish      = publications.PublicationsServicePublishProcedure
	publicationWithdraw     = publications.PublicationsServiceWithdrawProcedure
	publicationGet          = publications.PublicationsServiceGetCurrentProcedure
)

type gateKey struct{}
type revisionKey struct{}

type authorizationRevision struct {
	scope         string
	access, trust int64
	expiresAt     time.Time
}

func (r authorizationRevision) String() string {
	return strconv.FormatInt(r.access, 10) + "." + strconv.FormatInt(r.trust, 10)
}

// AuthorizedRevision identifies the access and trust snapshots admitted by the
// scope gate. A caller cannot set this value with request headers.
func AuthorizedRevision(ctx context.Context) (accessRevision, trustRevision int64, ok bool) {
	revision, ok := ctx.Value(revisionKey{}).(authorizationRevision)
	return revision.access, revision.trust, ok
}

type Gate struct {
	// OpenLocal permits ordinary installation operations without credentials. Team policies still require authorization.
	OpenLocal         bool
	SharedUnavailable bool
	Service           *Service
	IsPrivate         func(context.Context) bool
	IsPersonalBrowser func(context.Context) bool
	RecallRevision    func(context.Context, string) (string, error)
	TrustRevision     func(context.Context, string) (int64, error)
}

// Actor returns the authenticated submitter or the OS-private installation owner.
func Actor(ctx context.Context) string {
	if gate := FromContext(ctx); gate != nil && (gate.private(ctx) || gate.personalBrowser(ctx)) {
		return LocalOwner
	}
	if p, ok := identity.PrincipalFromContext(ctx); ok && p.IsVerified() && p.Source != identity.SourceUIFailOpen && p.Source != identity.SourcePersonalLocal {
		return p.Subject
	}
	return ""
}

func FromContext(ctx context.Context) *Gate {
	gate, _ := ctx.Value(gateKey{}).(*Gate)
	return gate
}

type operation struct {
	permission Permission
}

// Only corpus-scoped methods whose lookups and side effects are constrained
// by the authorized scope belong here. All other operations are installation
// operations reached through the OS-private ingress.
var shared = map[string]operation{
	publicationPublish:                                       {Manage},
	publicationWithdraw:                                      {Manage},
	journal.JournalServiceAppendEntryProcedure:               {Append},
	journal.JournalServiceGetEntryProcedure:                  {Read},
	journal.JournalServiceListEntriesProcedure:               {Read},
	journal.JournalServiceSetSourceTrustProcedure:            {Manage},
	journal.JournalServiceListSourceTrustProcedure:           {Audit},
	journal.JournalServiceListClassificationNoticesProcedure: {Read},
	journal.JournalServiceCountEntriesProcedure:              {Read},
	recall.RecallServiceRecallProcedure:                      {Read},
	recall.RecallServiceWakeProcedure:                        {Read},
	recall.RecallServiceZoomProcedure:                        {Read},
	recall.RecallServiceListSiblingEventsProcedure:           {Read},
	facets.FacetsServiceListFacetsProcedure:                  {Read},
	facets.FacetsServiceCountUnassignedProcedure:             {Read},
	forest.ForestServiceGetFrontierProcedure:                 {Read},
	forest.ForestServiceGetNodeProcedure:                     {Read},
	scopes.ScopesServiceGetPolicyProcedure:                   {Read},
}

func (g *Gate) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		if path == "/health" || path == "/api/v1/health" || path == "/ready" {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if database.IsTestMode(r.Context()) {
			if !g.private(r.Context()) {
				http.Error(w, "test routing requires private installation ingress", http.StatusForbidden)
				return
			}
			if strings.HasPrefix(path, "/"+files.FilesServiceName+"/") || strings.HasPrefix(path, "/"+vectors.VectorGenerationServiceName+"/") {
				http.Error(w, "operation requires an isolated process variant", http.StatusServiceUnavailable)
				return
			}
		}
		if g.SharedUnavailable && !g.private(r.Context()) && !g.personalBrowser(r.Context()) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"unavailable","message":"shared corpus authentication unavailable"}`))
			return
		}
		_, shareable := shared[path]
		if !shareable && path != publicationGet && path != scopes.ScopesServiceListScopesProcedure && !g.private(r.Context()) {
			// Protocol-aware refusal for Connect clients. The outer gate also
			// protects auxiliary REST routes and future handlers by default.
			if strings.HasPrefix(path, "/vrooli.source_ledger.") {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"code":"permission_denied","message":"private installation ingress required"}`))
			} else {
				http.Error(w, "private installation ingress required", http.StatusForbidden)
			}
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), gateKey{}, g)))
	})
}

func ConnectOptions() []connect.HandlerOption {
	return []connect.HandlerOption{connect.WithInterceptors(connect.UnaryInterceptorFunc(intercept))}
}

func intercept(next connect.UnaryFunc) connect.UnaryFunc {
	return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
		gate := FromContext(ctx)
		if gate == nil {
			return next(ctx, req)
		}
		procedure := req.Spec().Procedure
		switch procedure {
		case publicationGet:
			selector, ok := req.Any().(interface{ GetPublicationId() string })
			if !ok || selector.GetPublicationId() == "" || gate.personalBrowser(ctx) {
				return nil, connectError(ErrDenied)
			}
			if gate.private(ctx) {
				return next(ctx, req)
			}
			target := "source-ledger:publication/" + selector.GetPublicationId()
			check := func() error {
				p, _ := identity.PrincipalFromContext(ctx)
				if !p.IsVerified() || p.Source == identity.SourceUIFailOpen || p.Source == identity.SourcePersonalLocal {
					return connectError(ErrIdentityRequired)
				}
				if _, err := authn.RequireOperation(ctx, "source-ledger:read", "ledger.read_publication", target); err != nil {
					return connectError(err)
				}
				return nil
			}
			if err := check(); err != nil {
				return nil, err
			}
			resp, err := next(ctx, req)
			if authErr := check(); authErr != nil {
				return nil, authErr
			}
			return resp, err
		case publicationPublish, publicationWithdraw:
			if !gate.private(ctx) {
				if _, err := authn.RequireIndependentHuman(ctx); err != nil {
					return nil, connectError(ErrDenied)
				}
			}
		case scopes.ScopesServiceGetCorpusAccessProcedure, scopes.ScopesServiceReplaceCorpusAccessProcedure:
			if !gate.private(ctx) {
				return nil, connectError(ErrDenied)
			}
			return next(ctx, req)
		}
		if procedure == scopes.ScopesServiceListScopesProcedure {
			p, _ := identity.PrincipalFromContext(ctx)
			if !gate.private(ctx) && !gate.personalBrowser(ctx) && (!p.IsVerified() || p.Source == identity.SourceUIFailOpen || p.Source == identity.SourcePersonalLocal) {
				return nil, connectError(ErrIdentityRequired)
			}
			return next(ctx, req)
		}
		op, shareable := shared[procedure]
		if entry, ok := req.Any().(*journalv1.GetEntryRequest); ok && entry.GetAudit() {
			op.permission = Audit
		}
		scope, scoped := requestScope(req.Any())
		if shareable && !scoped {
			return nil, connectError(ErrDenied)
		}
		if !shareable {
			if !gate.private(ctx) {
				return nil, connectError(ErrDenied)
			}
			if !scoped {
				return next(ctx, req)
			}
			op.permission = Manage
		}

		expected := req.Header().Get(ExpectedRevisionHeader)
		if check := req.Header().Get(ExpectedOperationHeader); check != "" {
			checked, ok := shared[check]
			if !ok || checked.permission != Read || procedure != scopes.ScopesServiceGetPolicyProcedure || expected == "" {
				return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid corpus revision check"))
			}
			revision, err := gate.revision(ctx, scope, check, Read)
			if err != nil {
				return nil, connectError(err)
			}
			if expected != revision.String() {
				return nil, revisionChanged()
			}
			resp := connect.NewResponse(&scopesv1.GetPolicyResponse{})
			if check == recall.RecallServiceRecallProcedure && gate.RecallRevision != nil {
				token, err := gate.RecallRevision(ctx, scope)
				if err != nil || token == "" {
					return nil, revisionChanged()
				}
				resp.Header().Set(RecallRevisionHeader, token)
			}
			resp.Header().Set(RevisionHeader, revision.String())
			return resp, nil
		}
		before, err := gate.revision(ctx, scope, procedure, op.permission)
		if err != nil {
			return nil, connectError(err)
		}
		if procedure == publicationPublish {
			readable, err := gate.authorize(ctx, scope, procedure, Read)
			if err != nil {
				return nil, connectError(err)
			}
			if readable.Revision != before.access {
				return nil, revisionChanged()
			}
			before.expiresAt = earliestExpiry(before.expiresAt, readable.authorizationExpiresAt)
		}
		if expected != "" && expected != before.String() {
			return nil, revisionChanged()
		}
		resp, handlerErr := next(context.WithValue(ctx, revisionKey{}, before), req)
		after, err := gate.revision(ctx, scope, procedure, op.permission)
		if err != nil {
			return nil, connectError(err)
		}
		if before.access != after.access || before.trust != after.trust {
			if procedure != journal.JournalServiceSetSourceTrustProcedure || before.access != after.access {
				return nil, revisionChanged()
			}
		}
		if handlerErr == nil {
			// An idempotent append can release an earlier observation. Its
			// permission to read must still be live even when append remains
			// valid past a time-bounded read grant.
			if replay, ok := resp.Any().(*journalv1.AppendEntryResponse); ok && replay.GetExisting() && replay.GetEntry().GetBody() != "" {
				read, readErr := gate.revision(ctx, scope, journal.JournalServiceGetEntryProcedure, Read)
				if readErr != nil {
					replay.Entry = &journalv1.Entry{Id: replay.GetEntry().GetId()}
				} else if read != after {
					return nil, revisionChanged()
				}
			}
			resp.Header().Set(RevisionHeader, after.String())
		}
		return resp, handlerErr
	}
}

func requestScope(msg any) (string, bool) {
	switch req := msg.(type) {
	case interface{ GetScope() string }:
		return string(policy.NormalizeScope(req.GetScope())), true
	case *rulesv1.CreateRuleRequest:
		return string(policy.NormalizeScope(req.GetRule().GetScope())), true
	default:
		return "", false
	}
}

func (g *Gate) private(ctx context.Context) bool {
	return g.OpenLocal || g.IsPrivate(ctx)
}

func (g *Gate) personalBrowser(ctx context.Context) bool {
	return g.IsPersonalBrowser != nil && g.IsPersonalBrowser(ctx)
}

func (g *Gate) authorize(ctx context.Context, scope, procedure string, permission Permission) (Snapshot, error) {
	if g.OpenLocal || !g.personalBrowser(ctx) {
		return g.Service.Authorize(ctx, scope, procedure, permission, g.private(ctx))
	}
	if permission != Read && permission != Append {
		return Snapshot{}, ErrDenied
	}
	snapshot, err := g.Service.Current(ctx, scope)
	if errors.Is(err, ErrUnknownScope) || (err == nil && snapshot.Mode != Local) {
		return Snapshot{}, ErrDenied
	}
	return snapshot, err
}

func (g *Gate) revision(ctx context.Context, scope, procedure string, permission Permission) (authorizationRevision, error) {
	snapshot, err := g.authorize(ctx, scope, procedure, permission)
	if err != nil {
		return authorizationRevision{}, err
	}
	var trust int64
	if g.TrustRevision != nil {
		trust, err = g.TrustRevision(ctx, scope)
		if err != nil {
			return authorizationRevision{}, err
		}
	}
	return authorizationRevision{scope: scope, access: snapshot.Revision, trust: trust, expiresAt: snapshot.authorizationExpiresAt}, nil
}

// Discoverable is used before loading or returning corpus metadata.
func (g *Gate) Discoverable(ctx context.Context, scope string) bool {
	_, err := g.authorize(ctx, scope, scopes.ScopesServiceListScopesProcedure, Read)
	return err == nil
}

// CanReadEntry determines whether append replay can include the stored body.
func CanReadEntry(ctx context.Context, scope string) bool {
	gate := FromContext(ctx)
	if gate == nil {
		return true
	}
	_, err := gate.authorize(ctx, scope, journal.JournalServiceGetEntryProcedure, Read)
	return err == nil
}

func revisionChanged() error {
	return connect.NewError(connect.CodeAborted, errors.New("corpus policy changed during request"))
}

func connectError(err error) error {
	switch {
	case errors.Is(err, ErrIdentityRequired):
		return connect.NewError(connect.CodeUnauthenticated, ErrIdentityRequired)
	case errors.Is(err, ErrDenied):
		return connect.NewError(connect.CodePermissionDenied, ErrDenied)
	case errors.Is(err, authn.ErrCapability):
		return connect.NewError(connect.CodePermissionDenied, ErrDenied)
	case errors.Is(err, authn.ErrOperation):
		return connect.NewError(connect.CodePermissionDenied, err)
	case errors.Is(err, ErrExpired):
		return connect.NewError(connect.CodeUnavailable, ErrExpired)
	default:
		return connect.NewError(connect.CodeUnavailable, errors.New("corpus policy unavailable"))
	}
}
