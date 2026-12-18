// Package hostedaccount owns server-side read-only account connections.
// Each scenario supplies its own verified owner and same-origin checks.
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
	locks                      [64]sync.Mutex
}

type hostedState struct {
	Disconnecting bool `json:",omitempty"`
	RequestID     string
	Reference     string `json:",omitempty"`
	Verifier      string
	Secret        string
	ExpiresAt     time.Time
}

// Only this projection crosses the server/browser boundary.
type View struct {
	Status      string                      `json:"status"`
	Reference   string                      `json:"reference,omitempty"`
	ApprovalURL string                      `json:"approval_url,omitempty"`
	ExpiresAt   *time.Time                  `json:"expires_at,omitempty"`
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
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF || (in.Action != "begin" && in.Action != "resume" && in.Action != "disconnect") {
		w.WriteHeader(400)
		return
	}
	view, err := f.Run(r.Context(), in.Workspace, in.Action)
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

func (f *Flow) Run(ctx context.Context, workspace, action string) (View, error) {
	var empty View
	if f.Owner == nil || f.Credentials == nil || f.Token == nil || f.Product == "" || lpbsidentity.HostedClientFromSource(f.Source) != f.Product || workspace == "" || (action != "begin" && action != "resume" && action != "disconnect") {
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
	key, _ := json.Marshal([]string{f.Authority, f.Source, owner, workspace})
	digest := sha256.Sum256(key)
	id := f.Product + "/hosted/" + hex.EncodeToString(digest[:])
	// Serialize one workspace's authorization transitions, including disconnect.
	lock := &f.locks[int(digest[0])%len(f.locks)]
	lock.Lock()
	defer lock.Unlock()
	if err := ctx.Err(); err != nil {
		return empty, err
	}
	var state hostedState
	status, err := f.Credentials.Status(ctx, id, hostedField)
	if err != nil || status.ProviderState != "available" {
		return empty, ErrUnavailable
	}
	remove := func() error { return f.Credentials.Delete(ctx, id, hostedField) }
	save := func() error {
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		_, err = f.Credentials.Provision(ctx, credentialclient.ProvisionRequest{Identity: id, Field: hostedField, Value: string(data)})
		return err
	}
	if status.Configured {
		raw, err := f.Credentials.Resolve(ctx, id, hostedField)
		if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
			return empty, ErrUnavailable
		}
		if !time.Now().Before(state.ExpiresAt) {
			return View{Status: "expired"}, remove()
		}
	}
	exchange := func(action string) (lpbsidentity.HostedResponse, error) {
		return f.Exchange(ctx, workspace, lpbsidentity.HostedRequest{Action: action, RequestID: state.RequestID, Verifier: state.Verifier, Secret: state.Secret})
	}
	// A session can be transferred, archived or closed while the issuer
	// responds. Check again before returning an approval link or private facts.
	present := func(view View) (View, error) {
		live, err := f.Owner(ctx, workspace)
		if err != nil {
			return empty, err
		}
		if live != owner {
			return empty, ErrOwner
		}
		if !time.Now().Before(state.ExpiresAt) {
			return View{Status: "expired"}, remove()
		}
		view.ExpiresAt = &state.ExpiresAt
		return view, nil
	}
	pending := func() (View, error) {
		raw, err := base64.RawURLEncoding.Strict().DecodeString(state.RequestID)
		if err != nil || len(raw) != 32 || len(state.RequestID) != 43 {
			return empty, ErrUnavailable
		}
		return present(View{Status: "pending", ApprovalURL: strings.TrimSuffix(f.Authority, "/") + "/auth/hosted#" + state.RequestID})
	}
	if !status.Configured {
		if action != "begin" {
			return View{Status: "disconnected"}, nil
		}
		pkce, err := credentialclient.NewPKCEChallenge()
		if err != nil {
			return empty, err
		}
		result, err := f.Exchange(ctx, workspace, lpbsidentity.HostedRequest{Action: "begin", Challenge: pkce.Challenge})
		if err != nil {
			return empty, err
		}
		if result.Status != "pending" || len(result.RequestID) != 43 || result.ExpiresAt == nil {
			return empty, ErrUnavailable
		}
		state = hostedState{RequestID: result.RequestID, Verifier: pkce.Verifier, ExpiresAt: *result.ExpiresAt}
		if err := save(); err != nil {
			_, _ = exchange("cancel")
			return empty, err
		}
		return pending()
	}
	// Persist intent before the upstream call. Even after process loss, the
	// only permitted use of this credential is to finish its revocation.
	if action == "disconnect" && !state.Disconnecting {
		state.Disconnecting = true
		if err := save(); err != nil {
			return empty, err
		}
	}
	if state.Disconnecting {
		op, want := "disconnect", "disconnected"
		if state.Secret == "" {
			op, want = "cancel", "canceled"
		}
		result, err := exchange(op)
		if err != nil && !errors.Is(err, errRejected) {
			return empty, err
		}
		if err == nil && result.Status != want {
			return empty, ErrUnavailable
		}
		return View{Status: "disconnected"}, remove()
	}
	if state.Secret == "" {
		if len(state.RequestID) != 43 {
			return empty, ErrUnavailable
		}
		result, err := exchange("resume")
		switch {
		case errors.Is(err, errRejected):
			return View{Status: "expired"}, remove()
		case errors.Is(err, errPending):
			return pending()
		case err != nil:
			return empty, err
		case result.Status == "pending":
			return pending()
		case result.Status == "denied":
			return View{Status: "denied"}, remove()
		case result.Status != "consumed" || len(result.Secret) != 43 || result.ExpiresAt == nil:
			return empty, ErrUnavailable
		}
		// Retain only the display reference already matched during consent.
		// The consumed request ID and verifier have no further use.
		state = hostedState{Secret: result.Secret, ExpiresAt: *result.ExpiresAt, Reference: state.RequestID[:8]}
		if err := save(); err != nil {
			_, _ = exchange("disconnect")
			return empty, err
		}
	}
	result, err := exchange("summary")
	if errors.Is(err, errRejected) {
		return View{Status: "revoked"}, remove()
	}
	if err != nil {
		return empty, err
	}
	if result.Status != "connected" || result.Summary == nil {
		return empty, ErrUnavailable
	}
	return present(View{Status: "connected", Summary: result.Summary, Reference: state.Reference})
}
