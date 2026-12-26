// Package access identifies the library and work visible to one request.
// A home installation has one owner, including through its tunnel. On a
// shared installation the verified principal determines the partition.
package access

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/api-core/provenance"
)

const (
	Home       = "personal_local"
	MultiUser  = "local_multi_user"
	Remote     = "remote_vrooli"
	LocalOwner = "personal-local-owner"
	Read       = "image-tools:read"
	Write      = "image-tools:write"
)

var (
	ErrUnauthenticated  = errors.New("open Image Tools through a verified session")
	ErrPermissionDenied = errors.New("this identity cannot access that Image Tools resource")
	// Only a dedicated single-audience service token may name another app
	// on a shared install. App results never share a person's partition.
	AppRole = principalrole.NewRole("scenario-authenticator:image-tools", "image-tools:write", "image-tools", "-image-tools", "Image Tools client")
)

func Mode(value string) (string, error) {
	switch mode := strings.ToLower(strings.TrimSpace(value)); mode {
	case "", Home:
		return Home, nil
	case MultiUser, Remote:
		return mode, nil
	default:
		return "", fmt.Errorf("unknown VROOLI_AUTH_MODE %q", value)
	}
}

type Actor struct {
	Kind string
	App  string
}

type ownerKey struct{}
type actorKey struct{}
type guestKey struct{}

// WithOwner restores an owner from server-owned state. Never use a wire ID.
func WithOwner(ctx context.Context, owner string) context.Context {
	if owner == "" {
		owner = LocalOwner
	}
	return context.WithValue(ctx, ownerKey{}, owner)
}

// Owner defaults internal, unscoped work and pre-partition data to home.
// HTTP middleware always supplies an owner before entering the router.
func Owner(ctx context.Context) string {
	if value, ok := ctx.Value(ownerKey{}).(string); ok {
		return value
	}
	return LocalOwner
}

func Shared(ctx context.Context) bool { return Owner(ctx) != LocalOwner }

func WithCaller(ctx context.Context, actor Actor) context.Context {
	return context.WithValue(ctx, actorKey{}, actor)
}

func Caller(ctx context.Context) Actor {
	if a, ok := ctx.Value(actorKey{}).(Actor); ok && a.Kind != "" {
		return a
	}
	if provenance.FromContext(ctx).IsAgent() {
		return Actor{Kind: "agent"}
	}
	return Actor{Kind: "owner"}
}

func WithGuest(ctx context.Context) context.Context {
	return context.WithValue(ctx, guestKey{}, true)
}

func Guest(ctx context.Context) bool {
	guest, _ := ctx.Value(guestKey{}).(bool)
	return guest
}

// HumanOwner preserves the existing library identity format. Canonical
// subjects are linked by the identity provider, never by request parameters.
func HumanOwner(ctx context.Context, capability string) (string, error) {
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || p.Source == identity.SourceUIFailOpen || p.Source == identity.SourcePersonalLocal {
		return "", ErrUnauthenticated
	}
	if _, err := authn.RequireCapability(ctx, capability); err != nil {
		return "", ErrPermissionDenied
	}
	if linked := strings.TrimSpace(p.CanonicalSubject); linked != "" {
		return partition("canonical", linked), nil
	}
	subject := strings.TrimSpace(p.ProviderSubject)
	if subject == "" {
		subject = strings.TrimSpace(p.Subject)
	}
	source, issuer := strings.TrimSpace(string(p.Source)), strings.TrimSpace(p.Issuer)
	if source == "" || issuer == "" || subject == "" {
		return "", ErrUnauthenticated
	}
	return partition(source, issuer, subject), nil
}

func partition(parts ...string) string {
	digest := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(digest[:])
}

func capability(r *http.Request) string {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return Read
	}
	// Connect sends reads as POST. Unknown RPCs require a write grant.
	if strings.HasPrefix(r.URL.Path, "/vrooli.image_tools.v1.") {
		for _, prefix := range []string{"Get", "List", "Watch", "Wait", "Explain", "Select", "Suggest", "Doctor"} {
			if strings.HasPrefix(path.Base(r.URL.Path), prefix) {
				return Read
			}
		}
	}
	return Write
}

func (g *Gate) identify(r *http.Request) (context.Context, error) {
	ctx := r.Context()
	if g.mode == Home {
		actor := Caller(ctx)
		if app := strings.TrimSpace(r.Header.Get("X-Image-Tools-App")); app != "" {
			if len(app) > 100 {
				return nil, ErrPermissionDenied
			}
			actor = Actor{Kind: "app", App: app}
		}
		return WithCaller(WithOwner(ctx, LocalOwner), actor), nil
	}
	p, ok := identity.PrincipalFromContext(ctx)
	if ok && p.IsHuman() {
		owner, err := HumanOwner(ctx, capability(r))
		if err != nil {
			return nil, err
		}
		return WithCaller(WithOwner(ctx, owner), Actor{Kind: "owner"}), nil
	}
	// Verify the dedicated service audience independently of the optional
	// human provider. A service gets its own jobs and artifacts only.
	source, err := AppRole.VerifiedSource(ctx, g.verifier, r.Header)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	if !appRoute(r.URL.Path) {
		return nil, ErrPermissionDenied
	}
	return WithCaller(WithOwner(ctx, partition("app", source)), Actor{Kind: "app", App: source}), nil
}

// A service can run tools, consult the catalog and follow its own work.
// New RPCs stay closed until they opt in. In particular, installation,
// quarantine, safety settings and personal collections are not app resources.
func appRoute(p string) bool {
	for _, prefix := range []string{
		"/api/v1/ai/", "/api/v1/ops/", "/api/v1/blobs/", "/api/v1/diff/",
		"/api/v1/analysis/", "/api/v1/quality/", "/api/v1/video/", "/api/v1/selection/",
	} {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	switch p {
	case "/api/v1/tools", "/api/v1/safety/send", "/api/v1/safety/send/check", "/api/v1/jobs/telemetry/heavy":
		return true
	}
	service, rpc, ok := strings.Cut(strings.TrimPrefix(p, "/vrooli.image_tools.v1."), "/")
	if !ok || !strings.HasPrefix(p, "/vrooli.image_tools.v1.") {
		return false
	}
	switch service {
	case "jobs.JobsService":
		return rpc == "GetJob" || rpc == "WaitJob" || rpc == "WatchJob" || rpc == "ListJobs" || rpc == "CancelJob"
	case "ai.AIService":
		return rpc == "ListAIOperations" || rpc == "SubmitStoredAI" || rpc == "AssessRepair"
	case "preparation.PreparationService":
		return rpc == "CreatePhotograph" || rpc == "GetPhotograph" || rpc == "ListPhotographs" || rpc == "ReviewPhotograph"
	case "models.ModelsService":
		switch rpc {
		case "GetModel", "ListModels", "ListOperations", "SelectModel", "ListOperationModels",
			"ListDefaults", "ExplainResolution", "GetHostSummary", "GetModelStorage":
			return true
		}
	case "catalog.ToolService":
		return rpc == "RunTool" || rpc == "GetToolRun"
	case "catalog.CatalogService":
		return rpc == "GetOperationCatalog"
	case "analysis.AnalysisService":
		return rpc == "ListAnalysisOperations"
	case "ops.OpsService":
		return rpc == "ListOperations"
	case "diff.DiffService":
		return rpc == "ListDiffModes"
	}
	return false
}
