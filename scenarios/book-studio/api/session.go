package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"
)

const (
	sessionCookie  = "book_studio_session"
	reviewAudience = "scenario-authenticator:book-studio"
)

type accountLogin func(context.Context, *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error)

func managedLogin(ctx context.Context, req *connect.Request[accountsv1.LoginRequest]) (*connect.Response[accountsv1.LoginResponse], error) {
	base, err := discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
	if err != nil {
		return nil, err
	}
	transport := &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	return accountsconnect.NewAccountsServiceClient(client, base).Login(ctx, req)
}

func sessionHandler(login accountLogin) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Sign-in requires the Book Studio origin", http.StatusForbidden)
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			http.Error(w, "Expected application/json", http.StatusUnsupportedMediaType)
			return
		}
		var input struct {
			Email        string `json:"email"`
			Password     string `json:"password"`
			TOTPCode     string `json:"totp_code"`
			MFAChallenge string `json:"mfa_challenge"`
		}
		reader := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		reader.DisallowUnknownFields()
		if err := reader.Decode(&input); err != nil ||
			strings.TrimSpace(input.Email) == "" || input.Password == "" {
			http.Error(w, "Invalid sign-in input", http.StatusBadRequest)
			return
		}
		if err := reader.Decode(new(any)); !errors.Is(err, io.EOF) {
			http.Error(w, "Expected one sign-in request", http.StatusBadRequest)
			return
		}
		req := connect.NewRequest(&accountsv1.LoginRequest{
			Email: strings.TrimSpace(input.Email), Password: input.Password, Resource: "book-studio",
			TotpCode: input.TOTPCode, MfaChallenge: input.MFAChallenge,
		})
		result, err := login(r.Context(), req)
		if err != nil {
			switch connect.CodeOf(err) {
			case connect.CodeUnauthenticated, connect.CodePermissionDenied:
				http.Error(w, "Sign-in declined", http.StatusUnauthorized)
			case connect.CodeResourceExhausted:
				http.Error(w, "Try signing in again later", http.StatusTooManyRequests)
			default:
				http.Error(w, "Sign-in service unavailable", http.StatusBadGateway)
			}
			return
		}
		if result.Msg.GetMfaRequired() {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"mfa_challenge": result.Msg.GetMfaChallenge()})
			return
		}
		tokens := result.Msg.GetTokens()
		if tokens.GetAudience() == reviewAudience && tokens.GetAccessToken() != "" {
			upstream := (&http.Response{Header: result.Header()}).Cookies()
			for _, cookie := range upstream {
				if cookie.Name == "vrooli_access_token" && cookie.HttpOnly &&
					cookie.Value == tokens.GetAccessToken() && cookie.MaxAge > 0 {
					cookie.Name = sessionCookie
					cookie.Path = "/api"
					cookie.Domain = ""
					cookie.Secure = cookie.Secure || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
					http.SetCookie(w, cookie)
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		http.Error(w, "Sign-in service did not return a Book Studio session", http.StatusBadGateway)
	})
}
