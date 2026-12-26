package ai

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"connectrpc.com/connect"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type consentKey struct{}

type consent struct {
	source  string
	grant   string
	ceiling int64
}

// PrivacyConsentContextMiddleware parses the selection once. AI Gateway
// verifies the signed identity, grant scope, expiry and revocation before
// forwarding a request to an online provider.
func PrivacyConsentContextMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const sourceHeader = "X-Vrooli-AI-Consent-Source"
		const grantHeader = "X-Vrooli-AI-Consent-Grant"
		const ceilingHeader = "X-Vrooli-AI-Max-Cost-Micros"
		c := consent{source: strings.TrimSpace(r.Header.Get(sourceHeader)), grant: strings.TrimSpace(r.Header.Get(grantHeader))}
		if values := r.Header.Values(ceilingHeader); len(values) > 0 {
			var err error
			c.ceiling, err = strconv.ParseInt(values[0], 10, 64)
			if len(values) != 1 || err != nil || c.ceiling <= 0 {
				http.Error(w, "Invalid inference cost limit", http.StatusBadRequest)
				return
			}
		}
		if len(r.Header.Values(sourceHeader)) > 1 || len(r.Header.Values(grantHeader)) > 1 ||
			len(c.grant) > 16384 || strings.ContainsAny(c.grant, "\r\n") {
			http.Error(w, "Invalid AI consent headers", http.StatusBadRequest)
			return
		}
		switch c.source {
		case "", "local":
			c.grant = ""
		case "own-key", "vrooli-credits":
		default:
			http.Error(w, "Unknown AI consent source", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), consentKey{}, c)))
	})
}

// GatewayRoute describes one browser request. A stored API key, a login
// and a previous consent grant never select a remote source on their own.
type GatewayRoute struct {
	Source        string
	Profile       sharedv1.Profile
	AccessToken   string
	Grant         string
	MaxCostMicros int64
}

func ResolveGatewayRoute(ctx context.Context, requested string) (GatewayRoute, error) {
	c, _ := ctx.Value(consentKey{}).(consent)
	requested = strings.ToLower(strings.TrimSpace(requested))
	switch requested {
	case "local":
		return GatewayRoute{Source: "local", Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY}, nil
	case "":
	case "own-key", "vrooli-credits":
		if c.source != requested {
			return GatewayRoute{}, connect.NewError(connect.CodePermissionDenied, errors.New("the requested inference source needs matching consent"))
		}
	default:
		return GatewayRoute{}, connect.NewError(connect.CodeInvalidArgument, errors.New("unsupported AI source"))
	}
	if c.source == "" || c.source == "local" {
		return GatewayRoute{Source: "local", Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY}, nil
	}
	token := monetization.AccessTokenFromContext(ctx)
	if token == "" || c.grant == "" {
		return GatewayRoute{}, connect.NewError(connect.CodePermissionDenied, errors.New("online inference requires a signed session and a matching consent grant"))
	}
	if c.source == "vrooli-credits" && !CanUseBrowserCredits(ctx) {
		return GatewayRoute{}, connect.NewError(connect.CodePermissionDenied, errors.New("browser AI credits require Device Control AI access for the signed account"))
	}
	return GatewayRoute{Source: c.source, Profile: sharedv1.Profile_PROFILE_REMOTE_ONLY, AccessToken: token, Grant: c.grant, MaxCostMicros: c.ceiling}, nil
}

// CanUseBrowserCredits checks the server-verified application feature.
// The Gateway and LPBS still own allowance, reservation and settlement.
func CanUseBrowserCredits(ctx context.Context) bool {
	ent := monetization.SnapshotFromContext(ctx)
	return ent.AllowsFeatureForApp("device-control", monetization.FeatureAI)
}

// OnlineOnly keeps local browser actions independent of account services.
// Parse consent before applying this middleware.
func OnlineOnly(account func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		online := account(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c, _ := r.Context().Value(consentKey{}).(consent)
			if c.grant != "" && (c.source == "own-key" || c.source == "vrooli-credits") {
				online.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
