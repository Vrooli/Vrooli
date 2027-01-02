package browsersession

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
)

// The door's answers. A page asks before and after a sign-in, and shows the
// button or the reason it names.
const (
	// Proven: this browser may do what only an owner may.
	Proven = "proven"
	// SignedOut: a sign-in would help.
	SignedOut = "signed_out"
	// NotOwner: signed in, as someone who does not run this installation.
	NotOwner = "not_owner"
	// CodeNeeded: the password was right and a second factor is wanted.
	CodeNeeded = "code_needed"
	// Unavailable: the sign-in app does not answer. Looking still works.
	Unavailable = "unavailable"
	// NoAccount: nobody has an account yet, so the owner makes one here.
	NoAccount = "no_account"
)

// DoorPath is where a Door is mounted.
const DoorPath = "/api/v1/auth/"

// Door is an app's own sign-in for its owner: GET or POST session, POST
// sign-in, POST sign-out, POST account (make the first one) and POST password
// (a forgotten one) below DoorPath. Session renews an expired sign-in.
type Door struct {
	Edge *Edge
	// Auth verifies what the browser presents. See authn.Config.WithOwnerSignIn.
	Auth authn.Config
	// Capability is what an Access identity must be granted to count.
	Capability string
	// Authenticator is where scenario-authenticator answers. Nil discovers it.
	Authenticator func(context.Context) (string, error)
}

// State is what the page is told.
type State struct {
	State string `json:"state"`
	// By is sign_in, local_app or access, when proven.
	By        string     `json:"by,omitempty"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	// Challenge goes back with the code.
	Challenge string `json:"challenge,omitempty"`
	Error     string `json:"error,omitempty"`
	// NewPassword is true when this request proves the owner without a
	// password, so a new one may be set. Email is the account it was set for.
	NewPassword bool   `json:"new_password,omitempty"`
	Email       string `json:"email,omitempty"`
	// Forgot says what to do about a forgotten password.
	Forgot string `json:"forgot,omitempty"`
}

// NewDoor signs owners in for the whole installation.
func NewDoor(auth authn.Config, capability string) *Door {
	return &Door{Edge: New(""), Auth: auth, Capability: capability}
}

func (d *Door) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	action := strings.TrimPrefix(r.URL.Path, DoorPath)
	if len(r.Header.Values("X-Agent-Identity-Token")) != 0 {
		answer(w, http.StatusForbidden, State{State: SignedOut, Error: "an agent cannot sign in as a person"})
		return
	}
	// A JSON body cannot be sent from another site without its permission.
	if r.Method == http.MethodPost && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		answer(w, http.StatusUnsupportedMediaType, State{State: SignedOut, Error: "send JSON"})
		return
	}
	switch {
	case action == "account" && r.Method == http.MethodPost:
		d.account(w, r)
	case action == "password" && r.Method == http.MethodPost:
		d.password(w, r)
	case action == "session" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		d.session(w, r)
	case action == "sign-in" && r.Method == http.MethodPost:
		d.signIn(w, r)
	case action == "sign-out" && r.Method == http.MethodPost:
		// The cookies are cleared whether or not the provider confirms.
		_ = d.Edge.SignOut(r.Context(), r.Header, w.Header())
		answer(w, http.StatusOK, State{State: SignedOut})
	default:
		http.NotFound(w, r)
	}
}

func (d *Door) session(w http.ResponseWriter, r *http.Request) {
	state, known := d.judge(r)
	if !known && r.Method == http.MethodPost && d.Edge.HasSession(r.Header) {
		outcome, err := d.Edge.Renew(r.Context(), r.Header, w.Header())
		if err == nil {
			state, known = d.judge(with(r, outcome.AccessToken))
		}
	}
	if !known {
		has, err := d.hasAccount(r.Context())
		switch {
		case err != nil:
			state = State{State: Unavailable}
		case !has:
			state = State{State: NoAccount}
		default:
			state.Forgot = forgot
		}
	}
	answer(w, http.StatusOK, state)
}

func (d *Door) signIn(w http.ResponseWriter, r *http.Request) {
	var sent struct {
		Email        string `json:"email"`
		Password     string `json:"password"`
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
		Challenge    string `json:"challenge"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&sent); err != nil {
		answer(w, http.StatusBadRequest, State{State: SignedOut, Error: ErrInvalidInput.Error()})
		return
	}
	d.enter(w, r, Credentials{Email: sent.Email, Password: sent.Password, TOTPCode: sent.Code, RecoveryCode: sent.RecoveryCode, MFAChallenge: sent.Challenge})
}

func (d *Door) enter(w http.ResponseWriter, r *http.Request, credentials Credentials) {
	outcome, err := d.Edge.SignIn(r.Context(), r.Header, w.Header(), credentials)
	switch {
	case errors.Is(err, ErrUnavailable):
		answer(w, http.StatusServiceUnavailable, State{State: Unavailable, Error: err.Error()})
	case errors.Is(err, ErrRateLimited):
		answer(w, http.StatusTooManyRequests, State{State: SignedOut, Error: err.Error()})
	case err != nil:
		answer(w, http.StatusUnauthorized, State{State: SignedOut, Error: err.Error()})
	case outcome.MFARequired:
		answer(w, http.StatusOK, State{State: CodeNeeded, Challenge: outcome.MFAChallenge})
	default:
		state, _ := d.judge(with(r, outcome.AccessToken))
		answer(w, http.StatusOK, state)
	}
}

const forgot = "Forgot it? Open this page through your tunnel address or in the desktop app, which prove it is you, and set a new one. Being on this computer is not enough."

// account makes the first account, which owns the installation, and signs in.
func (d *Door) account(w http.ResponseWriter, r *http.Request) {
	var sent struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&sent); err != nil {
		answer(w, http.StatusBadRequest, State{State: NoAccount, Error: ErrInvalidInput.Error()})
		return
	}
	has, err := d.hasAccount(r.Context())
	if err != nil {
		answer(w, http.StatusServiceUnavailable, State{State: Unavailable})
		return
	}
	if has {
		answer(w, http.StatusConflict, State{State: SignedOut, Error: "there is already an account: sign in", Forgot: forgot})
		return
	}
	if err := d.Edge.Register(r.Context(), r.Header, Credentials{Email: sent.Email, Password: sent.Password}); err != nil {
		answer(w, http.StatusBadRequest, State{State: NoAccount, Error: err.Error()})
		return
	}
	// Registering attests no typed password; signing in does.
	d.enter(w, r, Credentials{Email: sent.Email, Password: sent.Password})
}

// password passes a new password on with the proof this request already
// carries; scenario-authenticator checks that proof itself.
func (d *Door) password(w http.ResponseWriter, r *http.Request) {
	state, _ := d.judge(r)
	if !state.NewPassword {
		answer(w, http.StatusForbidden, State{State: state.State, Error: "a new password needs proof other than the old one", Forgot: forgot})
		return
	}
	var sent struct {
		Password string `json:"password"`
	}
	var got struct {
		Email string `json:"email"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&sent); err != nil {
		state.Error = ErrInvalidInput.Error()
		answer(w, http.StatusBadRequest, state)
		return
	}
	status, err := d.ask(r.Context(), http.MethodPost, "/api/v1/owner/password", sent, r.Header, &got)
	switch {
	case err != nil:
		state.Error = ErrUnavailable.Error()
		answer(w, http.StatusServiceUnavailable, state)
	case status != http.StatusOK:
		state.Error = got.Error
		answer(w, status, state)
	default:
		state.Email = got.Email
		answer(w, http.StatusOK, state)
	}
}

func (d *Door) hasAccount(ctx context.Context) (bool, error) {
	var got struct {
		HasAccount *bool `json:"has_account"`
	}
	status, err := d.ask(ctx, http.MethodGet, "/api/v1/owner", nil, nil, &got)
	if err != nil || status != http.StatusOK || got.HasAccount == nil {
		return false, ErrUnavailable
	}
	return *got.HasAccount, nil
}

// ask calls scenario-authenticator, carrying only the caller's own proof.
func (d *Door) ask(ctx context.Context, method, path string, sent any, proof http.Header, got any) (int, error) {
	resolve := d.Authenticator
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "scenario-authenticator")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return 0, err
	}
	raw, err := json.Marshal(sent)
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, bytes.NewReader(raw))
	if err != nil {
		return 0, err
	}
	request.Header.Set("Content-Type", "application/json")
	forwardOwnerProof(request.Header, proof)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	return response.StatusCode, json.NewDecoder(io.LimitReader(response.Body, 1<<16)).Decode(got)
}

// judge says what the presented proof amounts to, and whether there was one.
func (d *Door) judge(r *http.Request) (State, bool) {
	p, err := d.Auth.Authenticate(r.Context(), r)
	if err != nil || !p.Verified || !p.IsHuman() {
		return State{State: SignedOut}, false
	}
	if !authn.ProvenOwner(p, d.Capability) {
		// A token without a typed password, or without the role.
		return State{State: NotOwner}, true
	}
	state := State{State: Proven, By: "sign_in"}
	switch p.Source {
	case identity.SourcePersonalLocal:
		state.By, state.NewPassword = "local_app", true
	case identity.SourceCloudflareAccess:
		state.By, state.NewPassword = "access", true
	}
	if !p.ExpiresAt.IsZero() {
		state.ExpiresAt = &p.ExpiresAt
	}
	return state, true
}

// with is the request as the browser would send it holding a new session.
func with(r *http.Request, access string) *http.Request {
	next := r.Clone(r.Context())
	next.Header.Del("Cookie")
	next.Header.Del("Cf-Access-Jwt-Assertion")
	next.Header.Set("Authorization", "Bearer "+access)
	return next
}

func answer(w http.ResponseWriter, status int, state State) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(state)
}
