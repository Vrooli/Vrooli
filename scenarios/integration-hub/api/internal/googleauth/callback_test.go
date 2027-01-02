package googleauth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type callbackSecrets struct{ vault *memoryVault }

func (s callbackSecrets) Verifier(_ context.Context, ref string) (string, error) {
	value, ok := s.vault.values[ref]
	if !ok {
		return "", errors.New("missing")
	}
	return value, nil
}
func (callbackSecrets) ClientSecret(context.Context, Profile) (string, error) { return "secret", nil }

type callbackExchange func(context.Context, Profile, string, string, string) (ExchangeResult, error)

func (f callbackExchange) Exchange(ctx context.Context, p Profile, secret, verifier, code string) (ExchangeResult, error) {
	return f(ctx, p, secret, verifier, code)
}

type candidateFixture struct {
	calls                   int
	owner, subject, refresh string
	scopes                  []string
}

func (c *candidateFixture) StageVerified(_ context.Context, owner, _, _ string, account GoogleIdentity, refresh string, scopes []string) (string, error) {
	c.calls++
	c.owner = owner
	c.subject = account.Subject
	c.refresh = refresh
	c.scopes = append([]string(nil), scopes...)
	return "candidate", nil
}

func TestCallbackBindsOwnerVerifiesNonceAndStagesOnce(t *testing.T) {
	now := time.Unix(1900000000, 0)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	store := &memoryAttempts{items: map[[32]byte]Attempt{}}
	vault := &memoryVault{values: map[string]string{}}
	profile := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback"}
	profiles := &fixtureProfiles{profile: profile}
	manager := AttemptManager{Attempts: store, Vault: vault, Profiles: profiles, Now: func() time.Time { return now }}
	started, err := manager.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := url.Parse(started.AuthorizationURL)
	if err != nil {
		t.Fatal(err)
	}
	state, nonce := authURL.Query().Get("state"), authURL.Query().Get("nonce")
	if _, err = manager.ClaimCallback(context.Background(), "other", state); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("wrong owner: %v", err)
	}
	transport := exchangeTransport(func(r *http.Request) (*http.Response, error) {
		jwks := fmt.Sprintf(`{"keys":[{"kid":"key","kty":"RSA","alg":"RS256","n":%q,"e":%q}]}`, base64.RawURLEncoding.EncodeToString(key.N.Bytes()), base64.RawURLEncoding.EncodeToString([]byte{1, 0, 1}))
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(jwks))}, nil
	})
	token := signedToken(t, key, map[string]any{"iss": "https://accounts.google.com", "sub": "google-sub", "email": "person@example.test", "email_verified": true, "aud": "client", "iat": now.Unix() - 1, "exp": now.Unix() + 600, "nonce": nonce})
	calls := 0
	exchanger := callbackExchange(func(_ context.Context, p Profile, secret, verifier, code string) (ExchangeResult, error) {
		calls++
		if p != profile || secret != "secret" || !validToken(verifier, 43, 128) || code != "code" {
			t.Fatal("incorrect exchange material")
		}
		return ExchangeResult{IDToken: token, RefreshToken: "refresh", GrantedScopes: []string{"openid", gmailReadScope}}, nil
	})
	candidates := &candidateFixture{}
	handler := CallbackHandler{Attempts: manager, Secrets: callbackSecrets{vault}, Exchange: exchanger, Verifiers: &GoogleVerifierFactory{Transport: transport, Now: func() time.Time { return now }}, Candidates: candidates}
	result, err := handler.Complete(context.Background(), "owner", state, "code")
	if err != nil || result.CandidateID != "candidate" || candidates.calls != 1 || candidates.owner != "owner" || candidates.subject != "google-sub" || candidates.refresh != "refresh" || len(vault.values) != 0 {
		t.Fatalf("result=%+v calls=%d err=%v", result, candidates.calls, err)
	}
	if _, err = handler.Complete(context.Background(), "owner", state, "code"); !errors.Is(err, ErrCallback) || calls != 1 {
		t.Fatalf("replay %v calls=%d", err, calls)
	}
}

func TestCallbackDoesNotStageFailedIdentity(t *testing.T) {
	now := time.Now()
	vault := &memoryVault{values: map[string]string{}}
	manager := AttemptManager{Attempts: &memoryAttempts{items: map[[32]byte]Attempt{}}, Vault: vault, Profiles: &fixtureProfiles{profile: Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}}, Now: func() time.Time { return now }}
	started, err := manager.StartWithPermissions(context.Background(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(started.AuthorizationURL)
	candidates := &candidateFixture{}
	exchanger := callbackExchange(func(context.Context, Profile, string, string, string) (ExchangeResult, error) {
		return ExchangeResult{IDToken: "invalid", RefreshToken: "refresh"}, nil
	})
	transport := exchangeTransport(func(*http.Request) (*http.Response, error) { t.Fatal("invalid token requested keys"); return nil, nil })
	handler := CallbackHandler{Attempts: manager, Secrets: callbackSecrets{vault}, Exchange: exchanger, Verifiers: &GoogleVerifierFactory{Transport: transport, Now: func() time.Time { return now }}, Candidates: candidates}
	if _, err = handler.Complete(context.Background(), "owner", u.Query().Get("state"), "code"); !errors.Is(err, ErrCallback) || candidates.calls != 0 || len(vault.values) != 0 {
		t.Fatalf("err=%v staged=%d remaining=%d", err, candidates.calls, len(vault.values))
	}
}

type consentVerifier struct{}

func (consentVerifier) Verify(context.Context, string, [32]byte) (GoogleIdentity, error) {
	return GoogleIdentity{Subject: "subject", Email: "owner@example.test"}, nil
}

type consentFactory struct{}

func (consentFactory) ForClient(string) (IdentityVerifier, error) { return consentVerifier{}, nil }
func TestCallbackRetainsOnlyExplicitlyRequestedSendScope(t *testing.T) {
	for _, tc := range []struct {
		name                                             string
		requestSend, providerSend, wantSend, wantFailure bool
	}{
		{"read-only-extra-scope", false, true, false, false}, {"send-consented", true, true, true, false}, {"send-not-granted", true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			vault := &memoryVault{values: map[string]string{}}
			manager := AttemptManager{Attempts: &memoryAttempts{items: map[[32]byte]Attempt{}}, Vault: vault, Profiles: &fixtureProfiles{profile: Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}}, Now: func() time.Time { return now }}
			var started StartResult
			var err error
			started, err = manager.StartWithPermissions(context.Background(), "owner", "profile", tc.requestSend, false, false)
			if err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(started.AuthorizationURL)
			if strings.Contains(u.Query().Get("scope"), gmailSendScope) != tc.requestSend {
				t.Fatalf("scope=%s", u.Query().Get("scope"))
			}
			c := &candidateFixture{}
			exchange := callbackExchange(func(context.Context, Profile, string, string, string) (ExchangeResult, error) {
				scopes := []string{"openid", gmailReadScope, "https://unrequested.example/scope"}
				if tc.providerSend {
					scopes = append(scopes, gmailSendScope)
				}
				return ExchangeResult{IDToken: "synthetic", RefreshToken: "synthetic", GrantedScopes: scopes}, nil
			})
			h := CallbackHandler{Attempts: manager, Secrets: callbackSecrets{vault}, Exchange: exchange, Verifiers: consentFactory{}, Candidates: c}
			_, err = h.Complete(context.Background(), "owner", u.Query().Get("state"), "code")
			if tc.wantFailure {
				if !errors.Is(err, ErrCallback) || c.calls != 0 {
					t.Fatalf("missing scope err=%v calls=%d", err, c.calls)
				}
				return
			}
			if err != nil || c.calls != 1 {
				t.Fatalf("err=%v calls=%d", err, c.calls)
			}
			gotSend := false
			for _, scope := range c.scopes {
				if scope == gmailSendScope {
					gotSend = true
				}
				if scope == "https://unrequested.example/scope" {
					t.Fatal("unrequested scope retained")
				}
			}
			if gotSend != tc.wantSend {
				t.Fatalf("scopes=%v", c.scopes)
			}
		})
	}
}

func TestCallbackModifyConsentIsIndependent(t *testing.T) {
	for _, tc := range []struct {
		name                                             string
		send, modify, providerSend, providerModify, fail bool
	}{
		{"extra scopes filtered", false, false, true, true, false},
		{"modify only", false, true, true, true, false},
		{"both", true, true, true, true, false},
		{"missing modify", false, true, false, false, true},
		{"missing send", true, true, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now()
			vault := &memoryVault{values: map[string]string{}}
			store := &memoryAttempts{items: map[[32]byte]Attempt{}}
			manager := AttemptManager{Attempts: store, Vault: vault, Profiles: &fixtureProfiles{profile: Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}}, Now: func() time.Time { return now }}
			started, err := manager.StartWithPermissions(context.Background(), "owner", "profile", tc.send, tc.modify, true)
			if err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(started.AuthorizationURL)
			query := u.Query()
			if strings.Contains(query.Get("scope"), gmailSendScope) != tc.send || strings.Contains(query.Get("scope"), gmailModifyScope) != tc.modify || query.Get("prompt") != "consent" {
				t.Fatalf("unexpected consent %v", query)
			}
			// Persisted flags are convenience values. Only the profile digest
			// commits the requested permissions at callback time.
			for key, attempt := range store.items {
				attempt.AllowSend, attempt.AllowModify = !tc.send, !tc.modify
				store.items[key] = attempt
			}
			c := &candidateFixture{}
			exchange := callbackExchange(func(context.Context, Profile, string, string, string) (ExchangeResult, error) {
				scopes := []string{"openid", gmailReadScope}
				if tc.providerSend {
					scopes = append(scopes, gmailSendScope)
				}
				if tc.providerModify {
					scopes = append(scopes, gmailModifyScope)
				}
				return ExchangeResult{IDToken: "synthetic", RefreshToken: "synthetic", GrantedScopes: scopes}, nil
			})
			h := CallbackHandler{Attempts: manager, Secrets: callbackSecrets{vault}, Exchange: exchange, Verifiers: consentFactory{}, Candidates: c}
			_, err = h.Complete(context.Background(), "owner", query.Get("state"), "code")
			if tc.fail {
				if !errors.Is(err, ErrCallback) || c.calls != 0 {
					t.Fatalf("err=%v calls=%d", err, c.calls)
				}
				return
			}
			if err != nil || c.calls != 1 {
				t.Fatalf("err=%v calls=%d", err, c.calls)
			}
			scopes := strings.Join(c.scopes, " ")
			if strings.Contains(scopes, gmailSendScope) != tc.send || strings.Contains(scopes, gmailModifyScope) != tc.modify {
				t.Fatalf("scopes=%v", c.scopes)
			}
		})
	}
}

func TestMissingRefreshRequiresFreshConsentWithoutStaging(t *testing.T) {
	vault := &memoryVault{values: map[string]string{}}
	manager := AttemptManager{Attempts: &memoryAttempts{items: map[[32]byte]Attempt{}}, Vault: vault, Profiles: &fixtureProfiles{profile: Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}}, Now: time.Now}
	started, err := manager.StartWithPermissions(t.Context(), "owner", "profile", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(started.AuthorizationURL)
	candidates := &candidateFixture{}
	exchange := callbackExchange(func(context.Context, Profile, string, string, string) (ExchangeResult, error) {
		return ExchangeResult{IDToken: "synthetic", GrantedScopes: []string{"openid", gmailReadScope}}, nil
	})
	h := CallbackHandler{Attempts: manager, Secrets: callbackSecrets{vault}, Exchange: exchange, Verifiers: consentFactory{}, Candidates: candidates}
	for _, want := range []error{ErrReauthorizationRequired, ErrCallback} {
		_, err = h.Complete(t.Context(), "owner", u.Query().Get("state"), "code")
		if !errors.Is(err, want) || candidates.calls != 0 || len(vault.values) != 0 {
			t.Fatalf("got %v want %v, staged %d, retained %d", err, want, candidates.calls, len(vault.values))
		}
	}
}
