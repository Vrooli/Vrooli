package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	"landing-page-business-suite-api/internal/fixtureseed"
)

// Fixture commands are deliberately HTTP-visible only on a local development
// authority. They seed the real commerce tables so offline validation exercises
// the same subscription and wallet reads as production.
type fixtureSeedRequest struct {
	Email         string `json:"email"`
	Tier          string `json:"tier"`
	CreditBalance int64  `json:"credit_balance"`
	BundleKey     string `json:"bundle_key"`
}

type fixtureEmailRequest struct {
	Email string `json:"email"`
}

type fixtureSignInCode struct {
	Code      string
	ExpiresAt time.Time
}

var fixtureSignInCodes = struct {
	sync.Mutex
	values map[string]fixtureSignInCode
}{values: make(map[string]fixtureSignInCode)}

func registerFixtureRoutes(s *Server) {
	s.router.HandleFunc("/api/v1/dev/fixtures/seed", fixtureOnly(s, s.fixtureSeed)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/dev/fixtures/token", fixtureOnly(s, s.fixtureToken)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/dev/fixtures/balance", fixtureOnly(s, s.fixtureBalance)).Methods(http.MethodGet)
	s.router.HandleFunc("/api/v1/dev/fixtures/zero", fixtureOnly(s, s.fixtureZero)).Methods(http.MethodPost)
	s.router.HandleFunc("/api/v1/dev/fixtures/sign-in-code", fixtureOnly(s, s.fixtureSignInCode)).Methods(http.MethodPost)
}

func captureFixtureSignInCode(email, code string) {
	if !fixtureRequestCaptureEnabled() {
		return
	}
	fixtureSignInCodes.Lock()
	defer fixtureSignInCodes.Unlock()
	now := time.Now().UTC()
	for key, value := range fixtureSignInCodes.values {
		if value.ExpiresAt.Before(now) {
			delete(fixtureSignInCodes.values, key)
		}
	}
	if len(fixtureSignInCodes.values) >= 128 {
		for key := range fixtureSignInCodes.values {
			delete(fixtureSignInCodes.values, key)
			break
		}
	}
	fixtureSignInCodes.values[NormalizeEmail(email)] = fixtureSignInCode{Code: strings.TrimSpace(code), ExpiresAt: now.Add(15 * time.Minute)}
}

func fixtureRequestCaptureEnabled() bool {
	return !isProductionEnvironment() && !strings.EqualFold(strings.TrimSpace(resolveConfig("LPBS_FIXTURE_MODE")), "false")
}

func fixtureOnly(s *Server, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !fixtureRequestAllowed(r) {
			writeJSONError(w, http.StatusForbidden, "fixture commands are restricted to a local development authority", ApiErrorTypeForbidden)
			return
		}
		next(w, r)
	}
}

func fixtureRequestAllowed(r *http.Request) bool {
	if isProductionEnvironment() || strings.EqualFold(strings.TrimSpace(resolveConfig("LPBS_FIXTURE_MODE")), "false") {
		return false
	}
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.Host))
	if err != nil {
		host = strings.TrimSpace(r.Host)
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

func (s *Server) fixtureDB() (*database.RoutedDB, error) {
	if s.routedDB == nil {
		return nil, errors.New("fixture database routing is unavailable")
	}
	return s.routedDB, nil
}

func (s *Server) fixtureSeed(w http.ResponseWriter, r *http.Request) {
	var request fixtureSeedRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid fixture seed payload", ApiErrorTypeValidation)
		return
	}
	request.Email = NormalizeEmail(request.Email)
	request.Tier = strings.ToLower(strings.TrimSpace(request.Tier))
	request.BundleKey = strings.TrimSpace(request.BundleKey)
	if request.Email == "" || request.Tier == "" || request.BundleKey == "" || request.CreditBalance < 0 {
		writeJSONError(w, http.StatusBadRequest, "email, tier, bundle_key, and non-negative credit_balance are required", ApiErrorTypeValidation)
		return
	}
	if !fixtureTier(request.Tier) {
		writeJSONError(w, http.StatusBadRequest, "unsupported fixture tier", ApiErrorTypeValidation)
		return
	}

	ctx := r.Context()
	db, err := s.fixtureDB()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error(), ApiErrorTypeServerError)
		return
	}
	leaseBundleKey := strings.TrimSpace(resolveConfig("BUNDLE_KEY"))
	if leaseBundleKey == "" {
		leaseBundleKey = "business_suite"
	}
	fixtureID, err := fixtureseed.New(db).Seed(ctx, fixtureseed.SeedRequest{
		Email: request.Email, Tier: request.Tier, CreditBalance: request.CreditBalance,
		BundleKey: request.BundleKey, LeaseBundleKey: leaseBundleKey,
	})
	if err != nil {
		message := "seed fixture failed"
		if errors.Is(err, fixtureseed.ErrDatabaseUnavailable) {
			message = fixtureseed.ErrDatabaseUnavailable.Error()
		} else if errors.Is(err, fixtureseed.ErrUser) {
			message = fixtureseed.ErrUser.Error()
		} else if errors.Is(err, fixtureseed.ErrSubscription) {
			message = fixtureseed.ErrSubscription.Error()
		} else if errors.Is(err, fixtureseed.ErrWallet) {
			message = fixtureseed.ErrWallet.Error()
		} else if errors.Is(err, fixtureseed.ErrTierLimit) {
			message = fixtureseed.ErrTierLimit.Error()
		} else if errors.Is(err, fixtureseed.ErrWorkflowLimit) {
			message = fixtureseed.ErrWorkflowLimit.Error()
		} else if errors.Is(err, fixtureseed.ErrCommit) {
			message = fixtureseed.ErrCommit.Error()
		}
		status := http.StatusInternalServerError
		if errors.Is(err, fixtureseed.ErrDatabaseUnavailable) {
			status = http.StatusServiceUnavailable
		}
		writeJSONError(w, status, message, ApiErrorTypeServerError)
		return
	}
	writeJSON(w, map[string]any{"email": request.Email, "tier": request.Tier, "credit_balance": request.CreditBalance, "bundle_key": request.BundleKey, "subscription_id": fixtureID, "idempotent": true})
}

func (s *Server) fixtureToken(w http.ResponseWriter, r *http.Request) {
	var request fixtureEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid fixture token payload", ApiErrorTypeValidation)
		return
	}
	user, err := s.userAuthService.GetUserByEmail(r.Context(), NormalizeEmail(request.Email))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeJSONError(w, http.StatusNotFound, "fixture account not found", ApiErrorTypeNotFound)
			return
		}
		writeJSONError(w, http.StatusInternalServerError, "load fixture account failed", ApiErrorTypeServerError)
		return
	}
	tokenPair, err := s.userAuthService.CreateSession(r.Context(), user, "127.0.0.1", "vrooli-local-fixture")
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "mint fixture token failed", ApiErrorTypeServerError)
		return
	}
	writeJSON(w, map[string]any{
		"access_token":  tokenPair.AccessToken,
		"refresh_token": tokenPair.RefreshToken,
		"token_type":    tokenPair.TokenType,
		"expires_at":    tokenPair.ExpiresAt.UTC(),
		"email":         user.Email,
	})
}

func (s *Server) fixtureBalance(w http.ResponseWriter, r *http.Request) {
	email := NormalizeEmail(r.URL.Query().Get("email"))
	if email == "" {
		writeJSONError(w, http.StatusBadRequest, "email is required", ApiErrorTypeValidation)
		return
	}
	db, err := s.fixtureDB()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error(), ApiErrorTypeServerError)
		return
	}
	balance, err := fixtureseed.New(db).Balance(r.Context(), email)
	if err != nil {
		writeJSONError(w, http.StatusInternalServerError, "read fixture balance failed", ApiErrorTypeServerError)
		return
	}
	writeJSON(w, map[string]any{"email": email, "credit_balance": balance})
}

func (s *Server) fixtureZero(w http.ResponseWriter, r *http.Request) {
	var request fixtureEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid fixture zero payload", ApiErrorTypeValidation)
		return
	}
	email := NormalizeEmail(request.Email)
	if email == "" {
		writeJSONError(w, http.StatusBadRequest, "email is required", ApiErrorTypeValidation)
		return
	}
	db, err := s.fixtureDB()
	if err != nil {
		writeJSONError(w, http.StatusServiceUnavailable, err.Error(), ApiErrorTypeServerError)
		return
	}
	if err := fixtureseed.New(db).ZeroBalance(r.Context(), email); err != nil {
		writeJSONError(w, http.StatusInternalServerError, "zero fixture balance failed", ApiErrorTypeServerError)
		return
	}
	writeJSON(w, map[string]any{"email": email, "credit_balance": 0})
}

func (s *Server) fixtureSignInCode(w http.ResponseWriter, r *http.Request) {
	var request fixtureEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeJSONError(w, http.StatusBadRequest, "invalid fixture sign-in code payload", ApiErrorTypeValidation)
		return
	}
	email := NormalizeEmail(request.Email)
	fixtureSignInCodes.Lock()
	entry, ok := fixtureSignInCodes.values[email]
	if ok && entry.ExpiresAt.Before(time.Now().UTC()) {
		delete(fixtureSignInCodes.values, email)
		ok = false
	}
	fixtureSignInCodes.Unlock()
	if !ok {
		writeJSONError(w, http.StatusNotFound, "no current fixture sign-in code", ApiErrorTypeNotFound)
		return
	}
	writeJSON(w, map[string]any{"email": email, "code": entry.Code, "expires_at": entry.ExpiresAt})
}

func fixtureTier(tier string) bool {
	switch tier {
	case "free", "solo", "pro", "studio", "business":
		return true
	default:
		return false
	}
}
