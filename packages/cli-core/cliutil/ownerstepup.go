// Responsibility: the local operator password step-up shared by scenario CLIs.
package cliutil

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// OwnerStepUpHeader is the response header the server sets on an owner-gated
// refusal it could not decide. It mirrors api-core authn.OwnerStepUpHeader; keep
// the two in lockstep.
const OwnerStepUpHeader = "X-Vrooli-Owner-Step-Up"

// OwnerStepUpRequired is the only value OwnerStepUpHeader carries.
const OwnerStepUpRequired = "required"

// scenarioAuthenticatorLoginProcedure is the AccountsService sign-in path. The
// step-up posts Connect JSON to it directly so cli-core keeps no dependency on
// the authenticator's generated client.
const scenarioAuthenticatorLoginProcedure = "/vrooli.scenario_authenticator.v1.accounts.AccountsService/Login"

// scenarioAuthenticatorExchangeProcedure resolves the account this computer is
// linked to, without a password, so only the password is ever prompted for.
const scenarioAuthenticatorExchangeProcedure = "/vrooli.scenario_authenticator.v1.accounts.AccountsService/ExchangeMachinePrincipal"

// OwnerLoginResult is the outcome of one sign-in attempt.
type OwnerLoginResult struct {
	AccessToken  string
	MFARequired  bool
	MFAChallenge string
}

// OwnerSignIn performs the operator password step-up: it asks the person at the
// terminal for the installation owner's password once, verifies it through
// scenario-authenticator's own sign-in, and returns the owner credential. Every
// seam is injectable so the flow is testable without a terminal or a live
// authenticator.
type OwnerSignIn struct {
	// Prompt is where prompts are written (stderr by default). It never receives
	// the password.
	Prompt io.Writer
	// IsInteractive reports whether a terminal is available to ask for a
	// password. When it is false the step-up refuses instead of hanging.
	IsInteractive func() bool
	// ReadSecret reads the password without echo.
	ReadSecret func() ([]byte, error)
	// ReadLine reads one typed line (the account email fallback).
	ReadLine func() (string, error)
	// ReadCode reads one typed line for a second factor.
	ReadCode func() (string, error)
	// AccountEmail resolves the linked operator account's email without a
	// password. An error or empty result makes the step-up ask for the email
	// once.
	AccountEmail func(ctx context.Context) (string, error)
	// BaseURL resolves the local authenticator API base, or "" when unknown.
	BaseURL func() string
	// Login sends the sign-in and returns its outcome. Nil uses the real
	// authenticator client.
	Login OwnerLoginFunc
}

// OwnerLoginFunc is one password sign-in attempt. An empty mfaChallenge/totpCode
// is the first attempt; the result may ask for a code.
type OwnerLoginFunc func(ctx context.Context, baseURL, email, password, mfaChallenge, totpCode string) (OwnerLoginResult, error)

// StepUp asks for the owner password once and returns the owner credential. It
// clears the password bytes as soon as it has used them and never writes the
// password or the returned credential to the prompt.
func (o OwnerSignIn) StepUp(ctx context.Context) (string, error) {
	prompt := o.Prompt
	if prompt == nil {
		prompt = os.Stderr
	}
	if o.IsInteractive == nil || !o.IsInteractive() {
		return "", errors.New("operator step-up needs an interactive terminal to ask for your password")
	}

	email := ""
	if o.AccountEmail != nil {
		if resolved, err := o.AccountEmail(ctx); err == nil {
			email = strings.TrimSpace(resolved)
		}
	}
	if email == "" {
		if o.ReadLine == nil {
			return "", errors.New("the operator account could not be identified; sign in with `scenario-authenticator auth login` first")
		}
		fmt.Fprint(prompt, "Owner email: ")
		typed, err := o.ReadLine()
		fmt.Fprintln(prompt)
		if err != nil || strings.TrimSpace(typed) == "" {
			return "", errors.New("no owner email was given")
		}
		email = strings.TrimSpace(typed)
	}

	login := o.Login
	if login == nil {
		login = loginOwnerSignIn
	}
	baseURL := ""
	if o.BaseURL != nil {
		baseURL = strings.TrimSpace(o.BaseURL())
	}
	if baseURL == "" {
		return "", errors.New("scenario-authenticator API base URL not discoverable")
	}
	if o.ReadSecret == nil {
		return "", errors.New("operator step-up is not configured")
	}
	fmt.Fprint(prompt, "Password: ")
	password, err := o.ReadSecret()
	fmt.Fprintln(prompt)
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	if len(password) == 0 {
		return "", errors.New("no password was given")
	}
	defer clearSecret(password)

	result, err := login(ctx, baseURL, email, string(password), "", "")
	if err != nil {
		return "", err
	}
	if result.MFARequired {
		if o.ReadCode == nil || strings.TrimSpace(result.MFAChallenge) == "" {
			return "", errors.New("this account has multi-factor authentication; sign in with `scenario-authenticator auth login`")
		}
		fmt.Fprint(prompt, "Authenticator code: ")
		code, codeErr := o.ReadCode()
		fmt.Fprintln(prompt)
		if codeErr != nil || strings.TrimSpace(code) == "" {
			return "", errors.New("no authenticator code was given")
		}
		result, err = login(ctx, baseURL, email, string(password), result.MFAChallenge, strings.TrimSpace(code))
		if err != nil {
			return "", err
		}
	}
	token := strings.TrimSpace(result.AccessToken)
	if result.MFARequired || token == "" {
		return "", errors.New("sign-in returned no credential")
	}
	return token, nil
}

// DefaultOwnerSignInStepUp wires the step-up to the live terminal and the local
// scenario-authenticator. NewScenarioApp installs it so every owner-gated CLI
// operation can ask for a password instead of dead-ending.
func DefaultOwnerSignInStepUp() func(ctx context.Context) (string, error) {
	signIn := OwnerSignIn{
		Prompt:        os.Stderr,
		IsInteractive: func() bool { return isTerminalFD(int(os.Stdin.Fd())) },
		ReadSecret:    func() ([]byte, error) { return readSecretFromTerminal(int(os.Stdin.Fd())) },
		ReadLine:      func() (string, error) { return bufio.NewReader(os.Stdin).ReadString('\n') },
		ReadCode:      func() (string, error) { return bufio.NewReader(os.Stdin).ReadString('\n') },
		AccountEmail:  linkedOwnerEmail,
		BaseURL:       scenarioAuthenticatorBaseURL,
	}
	return signIn.StepUp
}

// scenarioAuthenticatorBaseURL resolves the local authenticator API base.
func scenarioAuthenticatorBaseURL() string {
	return DetermineAPIBase(APIBaseOptions{
		EnvVars:      []string{"SCENARIO_AUTHENTICATOR_API_BASE", "SCENARIO_AUTHENTICATOR_API_URL", "VROOLI_AUTH_API_BASE"},
		PortEnvVars:  []string{"SCENARIO_AUTHENTICATOR_API_PORT", "VROOLI_AUTH_PORT"},
		PortDetector: DetectPortFromVrooli("scenario-authenticator", "API_PORT"),
	})
}

// loginOwnerSignIn posts one Connect JSON sign-in and returns its outcome. The
// password is passed only to the request body and never logged.
func loginOwnerSignIn(ctx context.Context, baseURL, email, password, mfaChallenge, totpCode string) (OwnerLoginResult, error) {
	request := map[string]any{"email": email, "password": password}
	if strings.TrimSpace(mfaChallenge) != "" {
		request["mfaChallenge"] = mfaChallenge
	}
	if strings.TrimSpace(totpCode) != "" {
		request["totpCode"] = totpCode
	}
	var response struct {
		Tokens struct {
			AccessToken string `json:"accessToken"`
		} `json:"tokens"`
		MFARequired  bool   `json:"mfaRequired"`
		MFAChallenge string `json:"mfaChallenge"`
	}
	if err := postConnectJSON(ctx, baseURL, scenarioAuthenticatorLoginProcedure, request, &response); err != nil {
		return OwnerLoginResult{}, stepUpLoginError(err)
	}
	return OwnerLoginResult{AccessToken: strings.TrimSpace(response.Tokens.AccessToken), MFARequired: response.MFARequired, MFAChallenge: strings.TrimSpace(response.MFAChallenge)}, nil
}

// stepUpLoginError keeps a refusal reportable without ever echoing the
// credential.
func stepUpLoginError(err error) error {
	var refusal *connectJSONError
	if errors.As(err, &refusal) {
		return fmt.Errorf("operator sign-in failed: %s", refusal.Message)
	}
	return fmt.Errorf("operator sign-in failed: %w", err)
}

// connectJSONError is a Connect error response reduced to its human message.
type connectJSONError struct {
	StatusCode int
	Message    string
}

func (e *connectJSONError) Error() string { return e.Message }

// postConnectJSON posts one Connect unary request as JSON. It is deliberately
// hand-rolled so cli-core needs no generated authenticator client and no new
// module dependency.
func postConnectJSON(ctx context.Context, baseURL, procedure string, request any, response any) error {
	endpoint := strings.TrimRight(baseURL, "/") + procedure
	payload, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var parsed struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		}
		_ = json.Unmarshal(data, &parsed)
		message := strings.TrimSpace(parsed.Message)
		if message == "" {
			message = strings.TrimSpace(parsed.Code)
		}
		if message == "" {
			message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return &connectJSONError{StatusCode: resp.StatusCode, Message: message}
	}
	if err := json.Unmarshal(data, response); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// linkedOwnerEmail asks the local authenticator for the account this computer is
// linked to, without a password, so only the password is ever prompted for. It
// refuses nothing silently: the caller falls back to asking for the email.
func linkedOwnerEmail(ctx context.Context) (string, error) {
	socket := strings.TrimSpace(os.Getenv("VROOLI_AUTH_SOCKET"))
	if socket == "" {
		socket = defaultLocalAuthenticatorSocket()
	}
	if _, err := os.Stat(socket); err != nil {
		return "", err
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		return "", errors.New("resolve machine id")
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	payload, err := json.Marshal(map[string]string{"machineId": host})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://local-authenticator"+scenarioAuthenticatorExchangeProcedure, bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Transport: transport, Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("local exchange refused (HTTP %d)", resp.StatusCode)
	}
	var parsed struct {
		Account struct {
			Email string `json:"email"`
		} `json:"account"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Account.Email), nil
}

// defaultLocalAuthenticatorSocket mirrors api-core
// authn.DefaultLocalAuthenticatorSocket for the default namespace, so the CLI
// and the authenticator agree on the path without cli-core importing api-core.
func defaultLocalAuthenticatorSocket() string {
	name := "vrooli-scenario-authenticator-scenario-authenticator"
	canonical := filepath.Join(os.TempDir(), name+".sock")
	if len(canonical) <= maxUnixSocketPath() {
		return canonical
	}
	sum := sha256.Sum256([]byte(name))
	return filepath.Join(os.TempDir(), "vrooli-auth-"+hex.EncodeToString(sum[:6])+".sock")
}

func maxUnixSocketPath() int {
	switch runtime.GOOS {
	case "darwin", "freebsd", "netbsd", "openbsd", "dragonfly":
		return 103
	default:
		return 107
	}
}

func clearSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}
