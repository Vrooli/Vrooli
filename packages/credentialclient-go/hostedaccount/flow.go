// Package hostedaccount owns server-side hosted account approvals: a one-hour
// read-only account view (account:read) and, for products that run metered
// work, connecting the machine itself to the customer account
// (account:connect). Both use one approval protocol. Each scenario supplies
// its own verified owner, same-origin check and, for connect, its machine
// session store.
package hostedaccount

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/lpbsidentity"
	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

const hostedField = "session"

// Flow is shared across requests for one registered installation. Owner must
// authorize the live workspace and return an opaque local owner identifier.
type Flow struct {
	Product, Source, Authority string
	Owner                      func(context.Context, string) (string, error)
	SameOrigin                 func(*http.Request) bool
	Token                      func(context.Context) (string, error)
	Credentials                credentialclient.Client
	Transport                  http.RoundTripper
	// Machine receives an approved account:connect session. Without it the
	// flow offers only account:read.
	Machine Machine
	locks   [64]sync.Mutex
}

// Machine is the machine-wide customer session a connect approval installs.
// Implementations keep the refresh token in the credential authority (for
// example through credentialclient.ConsumerSessionResolver) and never return
// it to a browser.
type Machine interface {
	SignedIn(context.Context) (bool, error)
	// Connect must refuse to replace a session that is already present.
	Connect(ctx context.Context, refreshToken string) error
	SignOut(context.Context) error
}

// PollSeconds is the issuer's minimum interval between approval polls.
const PollSeconds = 5

type hostedState struct {
	Disconnecting bool `json:",omitempty"`
	// SignOut records that a connect withdrawal also signs the machine out.
	SignOut   bool `json:",omitempty"`
	RequestID string
	Reference string `json:",omitempty"`
	Verifier  string
	Secret    string
	ExpiresAt time.Time
}

// Only this projection crosses the server/browser boundary.
type View struct {
	Status      string                      `json:"status"`
	Scope       string                      `json:"scope,omitempty"`
	Reference   string                      `json:"reference,omitempty"`
	ApprovalURL string                      `json:"approval_url,omitempty"`
	ExpiresAt   *time.Time                  `json:"expires_at,omitempty"`
	PollAfter   int                         `json:"poll_after_seconds,omitempty"`
	Summary     *lpbsidentity.HostedSummary `json:"summary,omitempty"`
}

var ErrOwner = errors.New("verified workspace owner required")
var ErrUnavailable = errors.New("hosted account service unavailable")
var errPending = errors.New("wait before polling again")
var errRejected = errors.New("approval unavailable")

// Only a server-owned flow calls this method. Never proxy a browser body or
// serialize the returned credential into the browser response.
func (c *Flow) Exchange(ctx context.Context, sessionID string, in lpbsidentity.HostedRequest) (lpbsidentity.HostedResponse, error) {
	var empty lpbsidentity.HostedResponse
	principal, err := c.Owner(ctx, sessionID)
	if err != nil {
		return empty, err
	}
	issuer, err := url.Parse(c.Authority)
	if err != nil || issuer.Scheme != "https" || issuer.Hostname() == "" || issuer.User != nil || issuer.RawQuery != "" || issuer.Fragment != "" || (issuer.Path != "" && issuer.Path != "/") {
		return empty, ErrUnavailable
	}
	in.Principal = principal
	in.Workspace = sessionID
	data, err := json.Marshal(in)
	if err != nil {
		return empty, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token, err := c.Token(ctx)
	if err != nil || token == "" {
		return empty, ErrUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, issuer.JoinPath(lpbsidentity.HostedAccountPath).String(), bytes.NewReader(data))
	if err != nil {
		return empty, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Transport: c.Transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return empty, ErrUnavailable
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 409:
		return empty, errRejected
	case 429:
		return empty, errPending
	case 200:
		var result lpbsidentity.HostedResponse
		if json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result) == nil && result.Status != "" {
			return result, nil
		}
	}
	return empty, ErrUnavailable
}

func (f *Flow) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" || !strings.HasPrefix(r.Header.Get("Origin"), "https://") || f.SameOrigin == nil || !f.SameOrigin(r) || r.Method != http.MethodPost {
		w.WriteHeader(403)
		return
	}
	var in struct {
		Action    string `json:"action"`
		Workspace string `json:"workspace"`
		Scope     string `json:"scope"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if in.Scope == "" {
		in.Scope = lpbsidentity.HostedScopeRead
	}
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || !validAction(in.Scope, in.Action) {
		w.WriteHeader(400)
		return
	}
	view, err := f.RunScope(r.Context(), in.Workspace, in.Scope, in.Action)
	switch {
	case errors.Is(err, ErrOwner):
		w.WriteHeader(403)
	case errors.Is(err, errRejected):
		w.WriteHeader(409)
	case err != nil:
		w.WriteHeader(503)
	default:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(view)
	}
}

// validAction is the browser action set per scope. cancel withdraws a pending
// machine connection without signing the machine out.
func validAction(scope, action string) bool {
	switch scope {
	case lpbsidentity.HostedScopeRead:
		return action == "begin" || action == "resume" || action == "disconnect"
	case lpbsidentity.HostedScopeConnect:
		return action == "begin" || action == "resume" || action == "cancel" || action == "disconnect"
	}
	return false
}

// Run drives the read-only account view.
func (f *Flow) Run(ctx context.Context, workspace, action string) (View, error) {
	return f.RunScope(ctx, workspace, lpbsidentity.HostedScopeRead, action)
}

// RunScope drives one workspace's approval for scope.
func (f *Flow) RunScope(ctx context.Context, workspace, scope, action string) (View, error) {
	var empty View
	connect := scope == lpbsidentity.HostedScopeConnect
	if f.Owner == nil || f.Credentials == nil || f.Token == nil || f.Product == "" || lpbsidentity.HostedClientFromSource(f.Source) != f.Product || workspace == "" || !validAction(scope, action) || !lpbsidentity.HostedScopeAllowed(f.Product, scope) || (connect && f.Machine == nil) {
		return empty, ErrUnavailable
	}
	if _, ok := lpbsidentity.HostedAccount.SourceOf(lpbsidentity.HostedAccount.Principal(f.Source)); !ok {
		return empty, ErrUnavailable
	}
	owner, err := f.Owner(ctx, workspace)
	if err != nil {
		return empty, err
	}
	if owner == "" {
		return empty, ErrOwner
	}
	parts := []string{f.Authority, f.Source, owner, workspace}
	if connect {
		// Read-only state keeps its original key so live views survive upgrade.
		parts = append(parts, scope)
	}
	key, _ := json.Marshal(parts)
	digest := sha256.Sum256(key)
	g := &grant{flow: f, ctx: ctx, workspace: workspace, owner: owner, id: f.Product + "/hosted/" + hex.EncodeToString(digest[:])}
	if connect {
		g.scope = scope
	}
	// Serialize one workspace's authorization transitions, including disconnect.
	lock := &f.locks[int(digest[0])%len(f.locks)]
	lock.Lock()
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	status, err := f.Credentials.Status(ctx, g.id, hostedField)
	if err != nil || status.ProviderState != "available" {
		return empty, ErrUnavailable
	}
	expired := false
	if status.Configured {
		raw, err := f.Credentials.Resolve(ctx, g.id, hostedField)
		if err != nil || json.Unmarshal([]byte(raw), &g.state) != nil {
			return empty, ErrUnavailable
		}
		if !time.Now().Before(g.state.ExpiresAt) {
			if err := g.remove(); err != nil || !connect {
				return View{Status: "expired"}, err
			}
			// A lapsed machine request must not block a fresh start or sign-out.
			status.Configured, expired, g.state = false, true, hostedState{}
		}
	}
	if connect {
		return g.connect(action, status.Configured, expired)
	}
	return g.read(action, status.Configured)
}

// grant is one serialized transition of a workspace's stored approval state.
type grant struct {
	flow                        *Flow
	ctx                         context.Context
	workspace, owner, id, scope string
	state                       hostedState
}

func (g *grant) remove() error { return g.flow.Credentials.Delete(g.ctx, g.id, hostedField) }

func (g *grant) save() error {
	data, err := json.Marshal(g.state)
	if err != nil {
		return err
	}
	_, err = g.flow.Credentials.Provision(g.ctx, credentialclient.ProvisionRequest{Identity: g.id, Field: hostedField, Value: string(data)})
	return err
}

func (g *grant) exchange(action string) (lpbsidentity.HostedResponse, error) {
	return g.flow.Exchange(g.ctx, g.workspace, lpbsidentity.HostedRequest{Action: action, Scope: g.scope, RequestID: g.state.RequestID, Verifier: g.state.Verifier, Secret: g.state.Secret})
}

// stillOwned rechecks the workspace. A session can be transferred, archived or
// closed while the issuer responds; check again before returning an approval
// link or private facts, or before changing the machine's sign-in.
func (g *grant) stillOwned() error {
	live, err := g.flow.Owner(g.ctx, g.workspace)
	if err != nil {
		return err
	}
	if live != g.owner {
		return ErrOwner
	}
	return nil
}

func (g *grant) present(view View) (View, error) {
	if err := g.stillOwned(); err != nil {
		return View{}, err
	}
	view.Scope = g.scope
	if !time.Now().Before(g.state.ExpiresAt) {
		return View{Status: "expired", Scope: g.scope}, g.remove()
	}
	view.ExpiresAt = &g.state.ExpiresAt
	return view, nil
}

func (g *grant) pending() (View, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(g.state.RequestID)
	if err != nil || len(raw) != 32 || len(g.state.RequestID) != 43 {
		return View{}, ErrUnavailable
	}
	return g.present(View{Status: "pending", Reference: g.state.RequestID[:8], PollAfter: PollSeconds, ApprovalURL: strings.TrimSuffix(g.flow.Authority, "/") + "/auth/hosted#" + g.state.RequestID})
}

// begin asks the issuer for a new approval and keeps the PKCE verifier on the
// server, in the credential authority, until the approval is redeemed.
func (g *grant) begin() (View, error) {
	pkce, err := credentialclient.NewPKCEChallenge()
	if err != nil {
		return View{}, err
	}
	result, err := g.flow.Exchange(g.ctx, g.workspace, lpbsidentity.HostedRequest{Action: "begin", Scope: g.scope, Challenge: pkce.Challenge})
	if err != nil {
		return View{}, err
	}
	if result.Status != "pending" || len(result.RequestID) != 43 || result.ExpiresAt == nil {
		return View{}, ErrUnavailable
	}
	g.state = hostedState{RequestID: result.RequestID, Verifier: pkce.Verifier, ExpiresAt: *result.ExpiresAt}
	if err := g.save(); err != nil {
		_, _ = g.exchange("cancel")
		return View{}, err
	}
	return g.pending()
}

// withdraw persists intent before the upstream call. Even after process loss,
// the only permitted use of the stored credential is to finish withdrawing it.
func (g *grant) withdraw(action string) error {
	if (action == "disconnect" || action == "cancel") && !g.state.Disconnecting {
		g.state.Disconnecting = true
		g.state.SignOut = action == "disconnect"
		if err := g.save(); err != nil {
			return err
		}
	}
	if !g.state.Disconnecting {
		return nil
	}
	op, want := "disconnect", "disconnected"
	if g.state.Secret == "" {
		op, want = "cancel", "canceled"
	}
	result, err := g.exchange(op)
	if err != nil && !errors.Is(err, errRejected) {
		return err
	}
	if err == nil && result.Status != want {
		return ErrUnavailable
	}
	return g.remove()
}

// redeem polls a pending approval. It returns a terminal view, or the issuer's
// consumed response for the caller to install.
func (g *grant) redeem() (*View, lpbsidentity.HostedResponse, error) {
	var none lpbsidentity.HostedResponse
	if len(g.state.RequestID) != 43 {
		return nil, none, ErrUnavailable
	}
	terminal := func(view View, err error) (*View, lpbsidentity.HostedResponse, error) {
		return &view, none, err
	}
	result, err := g.exchange("resume")
	switch {
	case errors.Is(err, errRejected):
		return terminal(View{Status: "expired", Scope: g.scope}, g.remove())
	case errors.Is(err, errPending), err == nil && result.Status == "pending":
		return terminal(g.pending())
	case err != nil:
		return nil, none, err
	case result.Status == "denied":
		return terminal(View{Status: "denied", Scope: g.scope}, g.remove())
	case result.Status != "consumed" || result.ExpiresAt == nil:
		return nil, none, ErrUnavailable
	}
	return nil, result, nil
}

func (g *grant) read(action string, configured bool) (View, error) {
	var empty View
	if !configured {
		if action != "begin" {
			return View{Status: "disconnected"}, nil
		}
		return g.begin()
	}
	if action == "disconnect" || g.state.Disconnecting {
		if err := g.withdraw(action); err != nil {
			return empty, err
		}
		return View{Status: "disconnected"}, nil
	}
	if g.state.Secret == "" {
		view, result, err := g.redeem()
		if view != nil || err != nil {
			if view == nil {
				return empty, err
			}
			return *view, err
		}
		if len(result.Secret) != 43 || result.RefreshToken != "" {
			return empty, ErrUnavailable
		}
		// Retain only the display reference already matched during consent.
		// The consumed request ID and verifier have no further use.
		g.state = hostedState{Secret: result.Secret, ExpiresAt: *result.ExpiresAt, Reference: g.state.RequestID[:8]}
		if err := g.save(); err != nil {
			_, _ = g.exchange("disconnect")
			return empty, err
		}
	}
	result, err := g.exchange("summary")
	if errors.Is(err, errRejected) {
		return View{Status: "revoked"}, g.remove()
	}
	if err != nil {
		return empty, err
	}
	if result.Status != "connected" || result.Summary == nil {
		return empty, ErrUnavailable
	}
	return g.present(View{Status: "connected", Summary: result.Summary, Reference: g.state.Reference})
}

// machineView reports whether this machine holds a customer session. It is
// the state once no approval is pending, whoever signed the machine in.
func (g *grant) machineView() (View, error) {
	on, err := g.flow.Machine.SignedIn(g.ctx)
	if err != nil {
		return View{}, ErrUnavailable
	}
	if err := g.stillOwned(); err != nil {
		return View{}, err
	}
	if on {
		return View{Status: "connected", Scope: g.scope}, nil
	}
	return View{Status: "disconnected", Scope: g.scope}, nil
}

// connect installs an approved machine session. The refresh token goes from
// the issuer straight into the credential authority through Machine.Connect;
// the view carries only status and the matched reference.
func (g *grant) connect(action string, configured, expired bool) (View, error) {
	var empty View
	signOut := func() (View, error) {
		if err := g.stillOwned(); err != nil {
			return empty, err
		}
		if err := g.flow.Machine.SignOut(g.ctx); err != nil {
			return empty, ErrUnavailable
		}
		return View{Status: "disconnected", Scope: g.scope}, nil
	}
	if !configured {
		switch action {
		case "disconnect":
			return signOut()
		case "begin":
			if on, err := g.flow.Machine.SignedIn(g.ctx); err != nil {
				return empty, ErrUnavailable
			} else if !on {
				return g.begin()
			}
		case "resume":
			if expired {
				return View{Status: "expired", Scope: g.scope}, nil
			}
		}
		return g.machineView()
	}
	if action == "disconnect" || action == "cancel" || g.state.Disconnecting {
		if err := g.withdraw(action); err != nil {
			return empty, err
		}
		if g.state.SignOut {
			return signOut()
		}
		return g.machineView()
	}
	view, result, err := g.redeem()
	if view != nil || err != nil {
		if view == nil {
			return empty, err
		}
		return *view, err
	}
	reference := g.state.RequestID[:8]
	// The approval is spent either way. Never keep its verifier, and never
	// install a session for a workspace that changed hands meanwhile.
	if err := g.remove(); err != nil {
		return empty, err
	}
	if result.RefreshToken == "" || result.Secret != "" {
		return empty, ErrUnavailable
	}
	if err := g.stillOwned(); err != nil {
		return empty, err
	}
	if err := g.flow.Machine.Connect(g.ctx, result.RefreshToken); err != nil {
		return empty, ErrUnavailable
	}
	view2, err := g.machineView()
	view2.Reference = reference
	return view2, err
}
