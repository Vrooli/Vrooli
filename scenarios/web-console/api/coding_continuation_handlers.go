// Responsibility: browser endpoints for the plan-limit continuation offer, its one-tap continue and funding.
package main

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

// continuationReturnPath is the LPBS page a completed purchase lands on. It
// tells the buyer they can return to the app, which continues on its own.
const continuationReturnPath = "/thank-you?type=credits&origin=app"
const continuationCancelPath = "/pricing"

// ownedContinuationSession resolves a session the signed-in owner may act on.
func (s *Server) ownedContinuationSession(w http.ResponseWriter, r *http.Request, operation, sessionID string) (sessionstore.Metadata, bool) {
	owner := codingBackupOwner(r.Context())
	if owner == "" {
		writeRequestCatalogError(w, r, operation, "unauthorized", "Sign in to continue this session")
		return sessionstore.Metadata{}, false
	}
	if strings.TrimSpace(sessionID) == "" {
		writeRequestCatalogError(w, r, operation, "invalid_argument", "A session is required")
		return sessionstore.Metadata{}, false
	}
	if s.sessionStore == nil {
		writeRequestCatalogError(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable")
		return sessionstore.Metadata{}, false
	}
	row, err := s.sessionStore.Get(r.Context(), sessionID)
	if errors.Is(err, sql.ErrNoRows) || err == nil && row.Owner != owner {
		writeRequestCatalogError(w, r, operation, "session_not_found", "Session unavailable")
		return sessionstore.Metadata{}, false
	}
	if err != nil {
		writeRequestCatalogFailure(w, r, operation, "dependency_unavailable", "Session storage is temporarily unavailable", err)
		return sessionstore.Metadata{}, false
	}
	return row, true
}

func (s *Server) continuationOffer(ctx context.Context, row sessionstore.Metadata) (continuationOffer, continuationFacts) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	facts := s.gatherContinuationFacts(ctx, row)
	return planContinuation(facts, continuationRules), facts
}

func (s *Server) codingContinuationOfferHandler(w http.ResponseWriter, r *http.Request) {
	const operation = "coding_backup.offer"
	if !webConsoleSameOrigin(w, r) {
		return
	}
	row, ok := s.ownedContinuationSession(w, r, operation, r.URL.Query().Get("session_id"))
	if !ok {
		return
	}
	offer, _ := s.continuationOffer(r.Context(), row)
	writeNoStoreJSON(w, http.StatusOK, offer)
}

type continueRequest struct {
	SessionID  string `json:"session_id"`
	RouteID    string `json:"route_id"`
	CapCredits int64  `json:"cap_credits,omitempty"`
	Automatic  *bool  `json:"automatic,omitempty"`
}

// codingContinuationContinueHandler runs one route from a freshly composed
// offer. The browser names a route; the server re-derives its eligibility, so a
// stale or forged route cannot start a paid session.
func (s *Server) codingContinuationContinueHandler(w http.ResponseWriter, r *http.Request) {
	const operation = "coding_backup.continue"
	if !webConsoleSameOrigin(w, r) {
		return
	}
	var req continueRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decodeJSON(w, r, operation, &req) {
		return
	}
	row, ok := s.ownedContinuationSession(w, r, operation, req.SessionID)
	if !ok {
		return
	}
	// Reading the offer and recording consent are one decision; the launch
	// re-checks that consent under the same lock in preparePaidCodingSession,
	// so the lock is released before the session starts.
	route, facts, ok := s.decideContinuation(w, r, operation, row, req)
	if !ok {
		return
	}
	created, err := s.startContinuation(r.Context(), row, route, facts.Limit)
	if err != nil {
		code := "session_state_conflict"
		if errors.Is(err, errContinuationUnavailable) {
			code = "dependency_unavailable"
		}
		writeRequestCatalogFailure(w, r, operation, code, "The new session could not be started. Your conversation is unchanged.", err)
		return
	}
	s.forgetFunding(codingBackupOwner(r.Context()), row.ID)
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"id": created.ID, "name": created.DisplayLabel, "route_id": route.ID})
}

func (s *Server) decideContinuation(w http.ResponseWriter, r *http.Request, operation string, row sessionstore.Metadata, req continueRequest) (continuationRoute, continuationFacts, bool) {
	s.codingBackupOperations.Lock()
	defer s.codingBackupOperations.Unlock()
	offer, facts := s.continuationOffer(r.Context(), row)
	route, found := offer.route(req.RouteID)
	if !found || route.Kind == routeWait {
		writeRequestCatalogError(w, r, operation, "session_state_conflict", "That way to continue is no longer available. Reopen the options to see what is.")
		return route, facts, false
	}
	if route.Kind == routeCredits || route.Kind == routeHandoff {
		if code, message, err := s.ensureContinuationConsent(r.Context(), route, offer, facts, req); code != "" {
			writeRequestCatalogFailure(w, r, operation, code, message, err)
			return route, facts, false
		}
	}
	return route, facts, true
}

// ensureContinuationConsent reuses matching saved consent or records the new
// bounded consent that the one-tap action states on screen.
func (s *Server) ensureContinuationConsent(ctx context.Context, route continuationRoute, offer continuationOffer, facts continuationFacts, req continueRequest) (string, string, error) {
	now := time.Now()
	if c := facts.Consent; c != nil && c.Valid(now) && c.Harness == route.Harness && c.Model == route.Model {
		return "", "", nil
	}
	terms := offer.Credits
	if terms == nil || terms.State != fundingReady || terms.Account == nil {
		if terms != nil && terms.State == fundingSignedOut {
			return "subscription_sign_in_required", "Sign in to Vrooli to continue with credits", nil
		}
		return "credits_required", "Add credits to continue on Vrooli credits", nil
	}
	cap := terms.DefaultCap
	if req.CapCredits != 0 {
		if !slices.ContainsFunc(terms.Caps, func(c creditCap) bool { return c.Credits == req.CapCredits }) {
			return "invalid_argument", "Choose one of the offered spending caps", nil
		}
		cap = req.CapCredits
	}
	automatic := terms.AutomaticDefault
	if req.Automatic != nil {
		automatic = *req.Automatic
	}
	consent := cliutil.CodingBackupConsent{Harness: route.Harness, Account: terms.Account.ID, Model: route.Model, MaxCredits: cap, ExpiresAt: now.Add(time.Duration(terms.ConsentHours) * time.Hour), Automatic: automatic}
	return s.grantCodingBackup(ctx, codingBackupOwner(ctx), consent)
}

var errContinuationUnavailable = errors.New("session service unavailable")

// startContinuation starts the replacement session for a route. The original
// session and transcript stay available; the new one begins from a bounded
// summary and never claims to resume a provider thread.
func (s *Server) startContinuation(ctx context.Context, row sessionstore.Metadata, route continuationRoute, limit cliutil.CodingLimit) (sessionsH.Session, error) {
	if s.desktopCreateSession == nil {
		return sessionsH.Session{}, errContinuationUnavailable
	}
	in := sessionsH.CreateInput{AgentLaunch: &sessionsH.AgentLaunch{AgentID: route.Harness}, Shell: row.Shell, Cols: int(row.Cols), Rows: int(row.Rows), Backend: string(row.Backend), LaunchCommand: route.Harness, ExecuteLaunchCommand: true, AgentType: route.Harness, Origin: "ui", Owner: row.Owner, TargetID: "local", WorkingDir: row.CWD, DisplayLabel: route.HarnessName}
	in.RestartSummary = s.codingRestartSummary(ctx, row)
	in.IdempotencyKey = "coding-continuation:" + row.ID + ":" + route.ID
	launch := codingBackupLaunch{Subscription: true}
	switch route.Kind {
	case routeSubscription:
	case routeCredits, routeHandoff:
		launch = codingBackupLaunch{Grant: s.backupGrant(ctx, route.Harness)}
		if launch.Grant == nil {
			return sessionsH.Session{}, errors.New("credit consent is unavailable or expired")
		}
		// Exhaustion evidence belongs to the original harness; a handoff carries it.
		limit.Harness = route.Harness
		if cliutil.CodingBackupDecision(time.Now(), limit, &launch.Grant.Consent, "live", true) != "credits" {
			return sessionsH.Session{}, errors.New("a current limit and unexpired consent are required")
		}
		in = backupCreateInput(in, launch.Grant)
		in.IdempotencyKey += ":" + launch.Grant.Device.ID
	case routeLocal, routeOwnKey, routeHosted:
		in.AgentLaunch.Provider, in.AgentLaunch.Model = route.Source, route.Model
		in.DisplayLabel = route.HarnessName + " · " + firstNonEmpty(route.SourceLabel, route.Source)
	default:
		return sessionsH.Session{}, errors.New("route has no session action")
	}
	return s.desktopCreateSession(context.WithValue(ctx, codingBackupContextKey{}, launch), in)
}

type fundingRequest struct {
	SessionID   string `json:"session_id"`
	RouteID     string `json:"route_id"`
	PriceID     string `json:"price_id"`
	AmountCents int64  `json:"amount_cents,omitempty"`
}

// codingContinuationFundingHandler opens an LPBS purchase for the selected
// account and remembers the route, so the session continues once the
// credits land. Prices and bounds come from the live catalog only.
func (s *Server) codingContinuationFundingHandler(w http.ResponseWriter, r *http.Request) {
	const operation = "coding_backup.funding"
	if !webConsoleSameOrigin(w, r) {
		return
	}
	var req fundingRequest
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !decodeJSON(w, r, operation, &req) {
		return
	}
	row, ok := s.ownedContinuationSession(w, r, operation, req.SessionID)
	if !ok {
		return
	}
	offer, facts := s.continuationOffer(r.Context(), row)
	route, found := offer.route(req.RouteID)
	if !found || route.Kind != routeCredits && route.Kind != routeHandoff || offer.Credits == nil {
		writeRequestCatalogError(w, r, operation, "session_state_conflict", "Credits are not offered for this session right now")
		return
	}
	terms := offer.Credits
	if terms.Account == nil {
		if terms.State == fundingSignedOut {
			writeRequestCatalogError(w, r, operation, "subscription_sign_in_required", "Sign in to Vrooli to add credits")
			return
		}
		writeRequestCatalogError(w, r, operation, "subscription_authority_unavailable", "Vrooli credits are temporarily unavailable")
		return
	}
	choice, err := fundingSelection(*terms, req.PriceID, req.AmountCents)
	if errors.Is(err, errOfferGone) {
		writeRequestCatalogError(w, r, operation, "session_state_conflict", "That offer is no longer available. Reopen the options to see current prices.")
		return
	}
	if err != nil {
		writeRequestCatalogError(w, r, operation, "invalid_argument", "Choose an amount within the offered range")
		return
	}
	access, err := s.subscriptionResolver.Resolve(r.Context())
	if err != nil {
		writeRequestCatalogFailure(w, r, operation, codingBackupAuthorityErrorCode(err), "Sign in to Vrooli to add credits", err)
		return
	}
	client := lpbsconnect.NewLandingPagePaymentsServiceClient(http.DefaultClient, strings.TrimRight(s.subscriptionResolver.LPBSBaseURL, "/"), connect.WithInterceptors(bearerInterceptor(access.AccessToken)))
	request := &lpbsv1.CreateCheckoutSessionRequest{PriceId: req.PriceID, BusinessAccountId: terms.Account.ID, SessionKind: choice.Kind, SuccessUrl: continuationReturnPath, CancelUrl: continuationCancelPath, LandingPath: "/web-console/plan-limit"}
	if choice.Variable {
		request.AmountCents = choice.Cents
	}
	response, err := client.CreateCheckoutSession(r.Context(), connect.NewRequest(request))
	if err != nil {
		writeRequestCatalogFailure(w, r, operation, "subscription_authority_unavailable", "The secure payment page could not be opened. Nothing was charged.", err)
		return
	}
	destination, err := url.Parse(response.Msg.GetSession().GetUrl())
	if err != nil || destination.Scheme != "https" && !(destination.Scheme == "http" && isLoopbackHost(destination.Hostname())) || destination.User != nil {
		writeRequestCatalogFailure(w, r, operation, "upstream_failed", "The secure payment page could not be opened. Nothing was charged.", errors.New("LPBS returned an unusable payment URL"))
		return
	}
	s.rememberFunding(continuationFunding{Owner: codingBackupOwner(r.Context()), SessionID: row.ID, RouteID: route.ID, BalanceBefore: facts.Credits.Balance.Credits, HoldBefore: facts.Credits.Balance.OnHold, Cents: choice.Cents, Currency: choice.Currency, CreatedAt: time.Now()})
	writeNoStoreJSON(w, http.StatusOK, map[string]any{"url": destination.String(), "route_id": route.ID})
}

// fundingChoice is a catalog entry the owner chose to pay for.
type fundingChoice struct {
	Kind     lpbsv1.SessionKind
	Cents    int64
	Currency string
	// Variable is true when the owner chose the amount; only then is it sent.
	Variable bool
}

var errOfferGone = errors.New("that offer is no longer available")

// fundingSelection validates a choice against the offered catalog entries.
func fundingSelection(terms creditTerms, priceID string, amount int64) (fundingChoice, error) {
	for _, option := range terms.TopUps {
		if option.PriceID != priceID {
			continue
		}
		if option.Variable == nil {
			if amount != 0 && amount != option.Cents {
				return fundingChoice{}, errors.New("that amount is not offered")
			}
			return fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, Cents: option.Cents, Currency: option.Currency}, nil
		}
		if !option.Variable.Accepts(amount) {
			return fundingChoice{}, errors.New("choose an amount within the offered range")
		}
		return fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP, Cents: amount, Currency: option.Currency, Variable: true}, nil
	}
	for _, plan := range terms.Plans {
		if plan.PriceID == priceID {
			return fundingChoice{Kind: lpbsv1.SessionKind_SESSION_KIND_SUBSCRIPTION, Cents: plan.Cents, Currency: plan.Currency}, nil
		}
	}
	return fundingChoice{}, errOfferGone
}

func bearerInterceptor(token string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			req.Header().Set("Authorization", "Bearer "+token)
			return next(ctx, req)
		}
	}
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
