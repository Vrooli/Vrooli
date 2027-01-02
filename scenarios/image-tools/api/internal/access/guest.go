package access

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"image-tools/internal/httpx"
	"image-tools/internal/module"

	"github.com/vrooli/api-core/authn"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

const accessPath = "/api/v1/access"

var Endpoints = []module.EndpointDescriptor{
	{ID: "access_view", Path: accessPath, Method: "GET", Summary: "Check Guest view", Description: "Read the installation mode and whether the current library is limited to Guest view.", Category: "access", RESTException: module.BrowserRESTException("Used before the browser loads personal information."), Response: &module.Schema{Type: "object", Properties: map[string]string{"mode": "string", "guest": "boolean"}}},
	{ID: "access_guest", Path: accessPath + "/guest", Method: "POST", Summary: "Change Guest view", Description: "Set a temporary code to enter Guest view, or present the same code to leave it.", Category: "access", RESTException: module.BrowserRESTException("The owner controls Guest view from the browser."), Request: &module.Schema{Type: "object", Properties: map[string]string{"guest": "boolean", "code": "string"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"mode": "string", "guest": "boolean"}}},
}

type Database interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type Gate struct {
	mode     string
	db       Database
	verifier authn.TokenVerifier
	mu       sync.Mutex
}

func New(db Database, mode string) *Gate {
	return &Gate{db: db, mode: mode, verifier: AppRole.NewVerifierWithJWKSURL(os.Getenv("VROOLI_AUTH_SCENARIO_JWKS_URL"))}
}

// Handler covers Connect, REST, blob streams and development-only routes.
// Apply UIAvailabilityFallback only on the loopback-bound home installation.
func (g *Gate) Handler(next http.Handler) http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if r.Method == http.MethodGet && (p == "/health" || p == "/api/v1/health") {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, "Open Image Tools directly.")
			return
		}
		ctx, err := g.identify(r)
		if err != nil {
			status, code := http.StatusUnauthorized, httpx.CodeUnauthenticated
			if errors.Is(err, ErrPermissionDenied) {
				status, code = http.StatusForbidden, httpx.CodeForbidden
			}
			httpx.WriteError(w, status, code, err.Error())
			return
		}
		if p == accessPath+"/guest" && r.Method == http.MethodPost {
			g.change(w, r.WithContext(ctx))
			return
		}
		var locked bool
		if err := g.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM guest_lock WHERE owner_key=?)", Owner(ctx)).Scan(&locked); err != nil {
			httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "Cannot check Guest view.")
			return
		}
		if p == accessPath && r.Method == http.MethodGet {
			g.state(w, locked)
			return
		}
		if locked {
			if r.Method != http.MethodGet || !(p == "/api/v1/library/libraries" || strings.HasPrefix(p, "/api/v1/library/libraries/")) {
				httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, "Leave Guest view to do this.")
				return
			}
			ctx = WithGuest(ctx)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
	if g.mode == Home {
		return authn.UIAvailabilityFallback(h)
	}
	return h
}

func (g *Gate) state(w http.ResponseWriter, locked bool) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"mode": g.mode, "guest": locked})
}

var codePattern = regexp.MustCompile("^[0-9]{6,12}$")

// Lock state is keyed by owner, so clearing cookies or opening another tab
// cannot drop the restriction. Only state transitions need serialization.
func (g *Gate) change(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if Caller(ctx).Kind != "owner" {
		httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, "Only the owner can change Guest view.")
		return
	}
	var req struct {
		Guest *bool  `json:"guest"`
		Code  string `json:"code"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(&struct{}{}) != io.EOF || req.Guest == nil || !codePattern.MatchString(req.Code) {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Use a code with 6 to 12 digits.")
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	owner := Owner(ctx)
	var salt, expected []byte
	var failures int
	var retryAfter int64
	err := g.db.QueryRowContext(ctx, "SELECT salt,verifier,failures,retry_after FROM guest_lock WHERE owner_key=?", owner).Scan(&salt, &expected, &failures, &retryAfter)
	locked := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "Cannot check Guest view.")
		return
	}
	if locked == *req.Guest {
		httpx.WriteError(w, http.StatusConflict, httpx.CodeConflict, "Guest view is already in that state.")
		return
	}
	now := time.Now().Unix()
	if retryAfter > now {
		w.Header().Set("Retry-After", strconv.FormatInt(retryAfter-now, 10))
		httpx.WriteError(w, http.StatusTooManyRequests, httpx.CodeRateLimited, "Too many attempts. Try again in a moment.")
		return
	}
	if !locked {
		salt = make([]byte, 16)
		_, _ = rand.Read(salt)
	}
	key, err := pbkdf2.Key(sha256.New, req.Code, salt, 600000, 32)
	if err == nil {
		switch {
		case !locked:
			_, err = g.db.ExecContext(ctx, "INSERT INTO guest_lock (owner_key,salt,verifier) VALUES (?,?,?)", owner, salt, key)
		case subtle.ConstantTimeCompare(key, expected) == 1:
			_, err = g.db.ExecContext(ctx, "DELETE FROM guest_lock WHERE owner_key=? AND verifier=?", owner, expected)
		default:
			if failures >= 4 {
				retryAfter = now + int64(min(3600, 30<<min(failures-4, 7)))
			}
			_, err = g.db.ExecContext(ctx, "UPDATE guest_lock SET failures=failures+1,retry_after=? WHERE owner_key=?", retryAfter, owner)
			if err == nil {
				httpx.WriteError(w, http.StatusForbidden, httpx.CodeForbidden, "That code did not match.")
				return
			}
		}
	}
	if err != nil {
		httpx.WriteError(w, http.StatusServiceUnavailable, httpx.CodeUnavailable, "Guest view could not be changed.")
		return
	}
	g.state(w, *req.Guest)
}
