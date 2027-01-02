package cliutil

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// ownerGatedServer refuses every request without the owner credential, exactly
// as agent-manager's middleware refuses an unidentified caller: 401 plus the
// step-up marker. With the credential the operation succeeds.
func ownerGatedServer(t *testing.T, ownerCredential string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer "+ownerCredential {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"result":"projected"}`)
			return
		}
		w.Header().Set(OwnerStepUpHeader, OwnerStepUpRequired)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "verified operator required\n")
	}))
	t.Cleanup(server.Close)
	return server
}

func ownerClient(server *httptest.Server) *HTTPClient {
	return NewHTTPClient(HTTPClientOptions{BaseOptions: APIBaseOptions{Override: server.URL}})
}

// TestOwnerStepUpRetriesOnceWithThePromptedCredential is the acceptance path: a
// refused owner-gated call asks for the password once and succeeds on the retry.
func TestOwnerStepUpRetriesOnceWithThePromptedCredential(t *testing.T) {
	server := ownerGatedServer(t, "owner-credential")
	client := ownerClient(server)
	calls := 0
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		calls++
		return "owner-credential", nil
	})

	body, err := client.Do(http.MethodPost, "/agent_manager.v1.AgentManagerService/ReconcilePermissionPolicy", nil, map[string]any{"explicitlyAuthorized": true})
	if err != nil {
		t.Fatalf("owner-gated call failed after step-up: %v", err)
	}
	if !strings.Contains(string(body), "projected") {
		t.Fatalf("unexpected body %q", body)
	}
	if calls != 1 {
		t.Fatalf("step-up calls = %d, want exactly 1", calls)
	}
}

// TestOwnerStepUpRefusesWhenThePasswordIsWrong proves a failed step-up still
// refuses: the operator is not let in on a bad credential.
func TestOwnerStepUpRefusesWhenThePasswordIsWrong(t *testing.T) {
	server := ownerGatedServer(t, "owner-credential")
	client := ownerClient(server)
	calls := 0
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		calls++
		return "wrong-credential", nil
	})

	_, err := client.Do(http.MethodPost, "/agent_manager.v1.AgentManagerService/ReconcilePermissionPolicy", nil, map[string]any{"explicitlyAuthorized": true})
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong credential: err = %v, want 401 APIError", err)
	}
	if calls != 1 {
		t.Fatalf("step-up calls = %d, want exactly 1", calls)
	}
}

// TestOwnerStepUpDoesNotPromptWhenTheCallerIsAlreadyAuthorized keeps the
// operator's standing rule: a verified caller is never asked for a password.
func TestOwnerStepUpDoesNotPromptWhenTheCallerIsAlreadyAuthorized(t *testing.T) {
	server := ownerGatedServer(t, "configured-credential")
	client := ownerClient(server)
	client.SetToken("configured-credential")
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		t.Fatal("step-up was asked despite an already present credential")
		return "", nil
	})

	if _, err := client.Do(http.MethodPost, "/p.S/Op", nil, map[string]any{"x": 1}); err != nil {
		t.Fatalf("configured credential call failed: %v", err)
	}
}

// TestOwnerStepUpPromptsAfterAPresentedCredentialIsRefused is the operator's
// standing rule: when the server cannot verify the operator it says so with the
// step-up marker, and the CLI asks for a password even when it presented a
// credential the server refused. The password-derived owner credential then
// supersedes the refused one, so the operator is never dead-ended.
func TestOwnerStepUpPromptsAfterAPresentedCredentialIsRefused(t *testing.T) {
	server := ownerGatedServer(t, "owner-credential")
	client := ownerClient(server)
	client.SetToken("stale-credential")
	prompts := 0
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		prompts++
		return "owner-credential", nil
	})

	body, err := client.Do(http.MethodPost, "/p.S/Op", nil, map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("step-up after a refused credential failed: %v", err)
	}
	if !strings.Contains(string(body), "projected") {
		t.Fatalf("unexpected body %q", body)
	}
	if prompts != 1 {
		t.Fatalf("step-up prompts = %d, want exactly 1", prompts)
	}
}

// TestOwnerSignInStepUpAsksOnceAndVerifiesThePassword exercises the provider the
// CLI installs: it resolves the linked account, asks for the password once, and
// returns the credential on the correct password.
func TestOwnerSignInStepUpAsksOnceAndVerifiesThePassword(t *testing.T) {
	correct := "correct horse battery staple"
	var prompted bool
	var shown bytes.Buffer
	signIn := OwnerSignIn{
		Prompt:        &shown,
		IsInteractive: func() bool { return true },
		AccountEmail:  func(context.Context) (string, error) { return "owner@example.test", nil },
		BaseURL:       func() string { return "http://authenticator.invalid" },
		ReadSecret:    func() ([]byte, error) { prompted = true; return []byte(correct), nil },
		Login: func(_ context.Context, _ string, email, password, _, _ string) (OwnerLoginResult, error) {
			if email != "owner@example.test" {
				return OwnerLoginResult{}, fmt.Errorf("unexpected email %q", email)
			}
			if password != correct {
				return OwnerLoginResult{}, fmt.Errorf("operator sign-in failed: invalid email or password")
			}
			return OwnerLoginResult{AccessToken: "owner-credential"}, nil
		},
	}
	token, err := signIn.StepUp(context.Background())
	if err != nil || token != "owner-credential" {
		t.Fatalf("StepUp() = (%q, %v), want the owner credential", token, err)
	}
	if !prompted {
		t.Fatal("the operator was never asked for a password")
	}
	if got := strings.Count(shown.String(), "Password:"); got != 1 {
		t.Fatalf("password prompt shown %d times, want exactly 1 (shown=%q)", got, shown.String())
	}
}

// TestOwnerSignInStepUpRefusesWithoutATerminal makes an unattended run refuse
// rather than hang on a prompt it can never answer.
func TestOwnerSignInStepUpRefusesWithoutATerminal(t *testing.T) {
	signIn := OwnerSignIn{
		Prompt:        io.Discard,
		IsInteractive: func() bool { return false },
		ReadSecret:    func() ([]byte, error) { return nil, errors.New("should not be read") },
	}
	if _, err := signIn.StepUp(context.Background()); err == nil {
		t.Fatal("a step-up without a terminal must refuse")
	}
}

// TestOwnerStepUpStripsAmbientAgentProvenance proves the step-up presents a
// clean human proof: once the password-derived owner credential is held, the
// process's ambient agent-run provenance must not travel with it, or the server
// would (correctly) refuse a human credential carried behind agent attribution.
func TestOwnerStepUpStripsAmbientAgentProvenance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer owner-credential" {
			if got := r.Header.Get(HeaderAgentIdentityToken); got != "" {
				http.Error(w, "human credential carried behind agent provenance", http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, `{"result":"projected"}`)
			return
		}
		w.Header().Set(OwnerStepUpHeader, OwnerStepUpRequired)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, "verified agent caller required\n")
	}))
	t.Cleanup(server.Close)

	client := ownerClient(server)
	// Simulate the CLI's invocation headers: an ambient agent identity token
	// from an agent-run shell.
	client.SetHeaderSource(func() map[string]string {
		return map[string]string{HeaderAgentIdentityToken: "ambient-agent-token"}
	})
	prompts := 0
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		prompts++
		return "owner-credential", nil
	})

	if _, err := client.Do(http.MethodPost, "/p.S/Op", nil, map[string]any{"x": 1}); err != nil {
		t.Fatalf("step-up with ambient agent provenance failed: %v", err)
	}
	if prompts != 1 {
		t.Fatalf("step-up prompts = %d, want 1", prompts)
	}
}

// TestOwnerStepUpSurfacesASignInFailure reports a failed step-up plainly rather
// than the bare refusal, so the operator knows the password (or the terminal)
// was the problem.
func TestOwnerStepUpSurfacesASignInFailure(t *testing.T) {
	server := ownerGatedServer(t, "owner-credential")
	client := ownerClient(server)
	client.SetOwnerStepUp(func(context.Context) (string, error) {
		return "", errors.New("operator sign-in failed: invalid email or password")
	})
	_, err := client.Do(http.MethodPost, "/p.S/Op", nil, map[string]any{"x": 1})
	if err == nil || !strings.Contains(err.Error(), "invalid email or password") {
		t.Fatalf("err = %v, want the sign-in failure surfaced", err)
	}
}

// TestOwnerStepUpEndToEndRefusesAWrongPasswordAndSucceedsWithTheRightOne joins
// the provider and the HTTP client: the refused operation prompts, verifies, and
// proceeds only for the correct password.
func TestOwnerStepUpEndToEndRefusesAWrongPasswordAndSucceedsWithTheRightOne(t *testing.T) {
	server := ownerGatedServer(t, "owner-credential")
	correct := "correct horse battery staple"
	provider := OwnerSignIn{
		Prompt:        io.Discard,
		IsInteractive: func() bool { return true },
		AccountEmail:  func(context.Context) (string, error) { return "owner@example.test", nil },
		BaseURL:       func() string { return "http://authenticator.invalid" },
		Login: func(_ context.Context, _ string, _ string, password, _, _ string) (OwnerLoginResult, error) {
			if password != correct {
				return OwnerLoginResult{}, fmt.Errorf("operator sign-in failed: invalid email or password")
			}
			return OwnerLoginResult{AccessToken: "owner-credential"}, nil
		},
	}

	for _, tc := range []struct {
		name     string
		password string
		wantErr  bool
	}{
		{name: "correct password proceeds", password: correct},
		{name: "wrong password refuses", password: "not the password", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := ownerClient(server)
			client.SetOwnerStepUp(OwnerSignIn{
				Prompt:        provider.Prompt,
				IsInteractive: provider.IsInteractive,
				AccountEmail:  provider.AccountEmail,
				BaseURL:       provider.BaseURL,
				Login:         provider.Login,
				ReadSecret:    func() ([]byte, error) { return []byte(tc.password), nil },
			}.StepUp)

			_, err := client.Do(http.MethodPost, "/p.S/Op", nil, map[string]any{"x": 1})
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "sign-in failed") {
					t.Fatalf("wrong password: err = %v, want a sign-in failure", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("correct password: unexpected error %v", err)
			}
		})
	}
}
