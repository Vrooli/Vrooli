package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts/accounts_v1connect"

	"github.com/vrooli/cli-core/cliapp"
)

// passwordLogin sends one password sign-in, asking for the second factor on the
// terminal when the account has one.
func (h *handlers) passwordLogin(request *accountsv1.LoginRequest) (*accountsv1.LoginResponse, error) {
	resp, err := h.client.Login(context.Background(), connect.NewRequest(request))
	if err == nil && resp.Msg.GetMfaRequired() {
		if resp.Msg.GetMfaChallenge() == "" || !h.password.isTerminal() {
			return nil, fmt.Errorf("multi-factor login requires a challenge and an interactive terminal")
		}
		fmt.Fprint(h.password.prompt, "Authenticator code: ")
		code, readErr := h.password.readSecret()
		defer clear(code)
		fmt.Fprintln(h.password.prompt)
		if readErr != nil || len(code) == 0 {
			return nil, fmt.Errorf("authenticator code unavailable")
		}
		request.MfaChallenge, request.TotpCode = resp.Msg.GetMfaChallenge(), string(code)
		resp, err = h.client.Login(context.Background(), connect.NewRequest(request))
	}
	if err != nil {
		return nil, cliapp.WrapAPIError("login", err, nil)
	}
	if resp.Msg.GetMfaRequired() || resp.Msg.Account == nil || resp.Msg.GetTokens().GetAccessToken() == "" {
		return nil, fmt.Errorf("server returned no account")
	}
	return resp.Msg, nil
}

// signInAtTerminal asks the person for their email and password and returns the
// session they make. It is the only way a command here changes anything without
// being handed a token: a program that does not know the password gets none.
func (h *handlers) signInAtTerminal() (string, error) {
	if !h.password.isTerminal() {
		return "", errors.New("--sign-in needs a terminal to ask for your password")
	}
	fmt.Fprint(h.password.prompt, "Email: ")
	email, err := h.password.line()
	if err != nil || email == "" {
		return "", errors.New("no email was given")
	}
	password, err := h.password.one(false)
	if err != nil {
		return "", err
	}
	defer clear(password)
	session, err := h.passwordLogin(&accountsv1.LoginRequest{Email: email, Password: string(password)})
	if err != nil {
		return "", err
	}
	return session.GetTokens().GetAccessToken(), nil
}

// SignIn is signInAtTerminal for the command groups beside this one.
func SignIn(client accountsconnect.AccountsServiceClient) (string, error) {
	return (&handlers{client: client, password: newPasswordSource()}).signInAtTerminal()
}

// changeToken is the session a change is made with: one handed over, or one the
// person signs in for now. The local exchange has no password and may change
// nothing.
func (h *handlers) changeToken(ctx cliapp.RunContext) (string, error) {
	token := strings.TrimSpace(ctx.Flag("access-token"))
	switch {
	case ctx.BoolFlag("sign-in") && token != "":
		return "", errors.New("use either --sign-in or --access-token")
	case ctx.BoolFlag("sign-in"):
		return h.signInAtTerminal()
	case token == "":
		return "", errors.New("provide --sign-in to type your password, or --access-token from a password sign-in")
	}
	return token, nil
}
