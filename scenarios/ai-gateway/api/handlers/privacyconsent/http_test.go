package privacyconsent

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	store "ai-gateway/internal/privacyconsent"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

func consentHTTPFixture(t *testing.T) (*store.Store, http.Handler) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:consent-http?mode=memory&cache=shared")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	authority, err := store.New(db, func() time.Time { return time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC) })
	require.NoError(t, err)
	return authority, New(authority)
}

func TestConsentHTTPRequiresVerifiedHumanAndIgnoresCallerIdentity(t *testing.T) {
	_, handler := consentHTTPFixture(t)
	unauthenticated := httptest.NewRecorder()
	handler.ServeHTTP(unauthenticated, httptest.NewRequest(http.MethodPost, "/api/v1/ai/privacy-consent", strings.NewReader(`{"source":"own-key"}`)))
	require.Equal(t, http.StatusUnauthorized, unauthenticated.Code)

	serviceContext := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: "web-console", Verified: true})
	serviceRequest := httptest.NewRequest(http.MethodPost, "/api/v1/ai/privacy-consent", strings.NewReader(`{"source":"own-key"}`)).WithContext(serviceContext)
	serviceRecorder := httptest.NewRecorder()
	handler.ServeHTTP(serviceRecorder, serviceRequest)
	require.Equal(t, http.StatusUnauthorized, serviceRecorder.Code)

	spoof := httptest.NewRecorder()
	spoofRequest := httptest.NewRequest(http.MethodPost, "/api/v1/ai/privacy-consent", strings.NewReader(`{"source":"own-key","user_subject":"victim"}`)).WithContext(identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "verified-user", Verified: true}))
	handler.ServeHTTP(spoof, spoofRequest)
	require.Equal(t, http.StatusBadRequest, spoof.Code, "unexpected identity fields are rejected")
}

func TestConsentHTTPIssuesOnceListsAndRevokesOnlyOwnerGrant(t *testing.T) {
	authority, handler := consentHTTPFixture(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "alice", Verified: true})
	request := httptest.NewRequest(http.MethodPost, "/api/v1/ai/privacy-consent", bytes.NewBufferString(`{"source":"own-key","lifetime_days":2}`)).WithContext(ctx)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusCreated, response.Code)
	var body struct {
		Grant   store.Grant `json:"grant"`
		Receipt string      `json:"receipt"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.NotEmpty(t, body.Receipt)
	require.NoError(t, authority.Verify(ctx, body.Receipt, "own-key"))
	other := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "bob", Verified: true})
	require.ErrorIs(t, authority.Verify(other, body.Receipt, "own-key"), store.ErrInvalidGrant)

	list := httptest.NewRecorder()
	handler.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/v1/ai/privacy-consent", nil).WithContext(ctx))
	require.Equal(t, http.StatusOK, list.Code)
	require.Contains(t, list.Body.String(), body.Grant.ID)
	require.NotContains(t, list.Body.String(), body.Receipt, "list never re-reveals a bearer receipt")

	wrongOwner := httptest.NewRecorder()
	handler.ServeHTTP(wrongOwner, httptest.NewRequest(http.MethodDelete, "/api/v1/ai/privacy-consent/"+body.Grant.ID, nil).WithContext(other))
	require.Equal(t, http.StatusNotFound, wrongOwner.Code)
	require.NoError(t, authority.Verify(ctx, body.Receipt, "own-key"))

	revoke := httptest.NewRecorder()
	handler.ServeHTTP(revoke, httptest.NewRequest(http.MethodDelete, "/api/v1/ai/privacy-consent/"+body.Grant.ID, nil).WithContext(ctx))
	require.Equal(t, http.StatusNoContent, revoke.Code)
	require.ErrorIs(t, authority.Verify(ctx, body.Receipt, "own-key"), store.ErrInvalidGrant)
}

func TestConsentHTTPCookieMutationsRequireBrowserOrigin(t *testing.T) {
	_, handler := consentHTTPFixture(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "cookie-user", Verified: true})
	request := func(method, path, origin, authorization, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost:4000"+path, strings.NewReader(body)).WithContext(ctx)
		r.RemoteAddr = "127.0.0.1:5432"
		r.Header.Set("X-Forwarded-Host", "gateway.example.test")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if authorization != "" {
			r.Header.Set("Authorization", authorization)
		}
		r.AddCookie(&http.Cookie{Name: "__Host-access_token", Value: "test-cookie"})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	const path = "/api/v1/ai/privacy-consent"
	const body = `{"source":"audio-tools-openai-gpt-live","lifetime_days":7}`
	before := request(http.MethodGet, path, "", "", "")
	require.Equal(t, http.StatusOK, before.Code)
	require.JSONEq(t, `{"grants":[]}`, before.Body.String())
	require.Equal(t, http.StatusForbidden, request(http.MethodPost, path, "https://untrusted.example.test", "", body).Code)
	require.Equal(t, http.StatusForbidden, request(http.MethodPost, path, "", "", body).Code)
	issued := request(http.MethodPost, path, "https://gateway.example.test", "", body)
	require.Equal(t, http.StatusCreated, issued.Code)
	var result struct{ Grant store.Grant }
	require.NoError(t, json.Unmarshal(issued.Body.Bytes(), &result))
	require.Equal(t, 7*24*time.Hour, result.Grant.ExpiresAt.Sub(result.Grant.CreatedAt))
	grantPath := path + "/" + result.Grant.ID
	require.Equal(t, http.StatusForbidden, request(http.MethodDelete, grantPath, "https://untrusted.example.test", "", "").Code)
	require.Equal(t, http.StatusNoContent, request(http.MethodDelete, grantPath, "https://gateway.example.test", "", "").Code)
	require.Equal(t, http.StatusCreated, request(http.MethodPost, path, "", "Bearer test-explicit-token", body).Code)
	require.Equal(t, http.StatusBadRequest, request(http.MethodPost, path, "https://gateway.example.test", "", `{"source":"audio-tools-openai-gpt-live","lifetime_days":91}`).Code)
}

func TestConsentHTTPVerifyRequiresExactOwnerAndSourceWithoutEchoingReceipt(t *testing.T) {
	authority, handler := consentHTTPFixture(t)
	alice := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "alice", Verified: true})
	receipt, grant, err := authority.Grant(alice, "alice", "audio-tools-openai-gpt-live", time.Hour)
	require.NoError(t, err)
	verify := func(ctx context.Context, r, source string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"receipt": r, "source": source})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/ai/privacy-consent/verify", bytes.NewReader(body)).WithContext(ctx))
		return w
	}
	w := verify(alice, receipt, "audio-tools-openai-gpt-live")
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), receipt)
	bob := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "bob", Verified: true})
	require.Equal(t, http.StatusForbidden, verify(bob, receipt, "audio-tools-openai-gpt-live").Code)
	require.Equal(t, http.StatusForbidden, verify(alice, receipt, "own-key").Code)
	require.NoError(t, authority.Revoke(alice, "alice", grant.ID))
	require.Equal(t, http.StatusForbidden, verify(alice, receipt, "audio-tools-openai-gpt-live").Code)
}
