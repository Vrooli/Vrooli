package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
)

func TestSessionUsesBookAudienceAndKeepsTokensOutOfResponseBody(t *testing.T) {
	for _, audience := range []string{reviewAudience, "scenario-authenticator:other"} {
		t.Run(audience, func(t *testing.T) {
			handler := sessionHandler(func(_ context.Context, req *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
				if req.Msg.GetResource() != "book-studio" || req.Msg.GetTotpCode() != "123456" ||
					req.Msg.GetMfaChallenge() != "challenge" {
					t.Fatal("incorrect resource or challenge forwarding")
				}
				result := connect.NewResponse(&accountsv1.LoginResponse{
					Tokens: &accountsv1.TokenPair{Audience: audience, AccessToken: "access-fixture", RefreshToken: "refresh-fixture"},
				})
				result.Header().Add("Set-Cookie", "vrooli_access_token=access-fixture; HttpOnly; Path=/; Max-Age=120; SameSite=Lax")
				result.Header().Add("Set-Cookie", "vrooli_refresh_token=refresh-fixture; HttpOnly; Path=/; Max-Age=3600")
				return result, nil
			})
			req := httptest.NewRequest("POST", "https://book.test/api/session",
				strings.NewReader(`{"email":"reviewer@example.test","password":"fixture","totp_code":"123456","mfa_challenge":"challenge"}`))
			req.Header.Set("Content-Type", "application/json")
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, req)
			cookies := res.Result().Cookies()
			if audience != reviewAudience {
				if res.Code != http.StatusBadGateway || len(cookies) != 0 {
					t.Fatal("issued a cookie for another audience")
				}
				return
			}
			if res.Code != http.StatusNoContent || res.Body.Len() != 0 || len(cookies) != 1 {
				t.Fatalf("status=%d body=%q cookie count=%d", res.Code, res.Body, len(cookies))
			}
			cookie := cookies[0]
			if cookie.Name != sessionCookie || cookie.Value != "access-fixture" ||
				!cookie.HttpOnly || !cookie.Secure || cookie.Path != "/api" {
				t.Fatal("access cookie scope or flags differ")
			}
		})
	}
}

func TestSessionReturnsMFAChallengeWithoutCookie(t *testing.T) {
	handler := sessionHandler(func(context.Context, *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
		return connect.NewResponse(&accountsv1.LoginResponse{MfaRequired: true, MfaChallenge: "fixture"}), nil
	})
	req := httptest.NewRequest("POST", "/api/session", strings.NewReader(`{"email":"reviewer@example.test","password":"fixture"}`))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), `"mfa_challenge":"fixture"`) || res.Header().Get("Set-Cookie") != "" {
		t.Fatalf("unexpected MFA response: %d %s", res.Code, res.Body)
	}
}
