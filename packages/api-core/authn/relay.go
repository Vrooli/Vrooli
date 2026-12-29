package authn

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
)

// RelayRoute allows one exact procedure of another local app to be called at
// this app's own address, so a browser needs only one origin.
type RelayRoute struct {
	// Target is the scenario that owns the procedure.
	Target string
	// Procedure is its full path, for example "/pkg.Service/Method".
	Procedure string
	// Capability is what a signed-in caller must hold at the target.
	Capability string
	// Look marks a read that needs no sign-in on the person's own computer.
	// MayLook decides about each one, whatever proof it carries.
	Look bool
	// Free marks a change that costs nothing by itself, so the person at this
	// computer may make it without signing in. Whatever it leads to that costs
	// money asks for proof where it is paid. With a sign-in it takes the owner's:
	// a granted capability does not count.
	Free bool
}

// Relay forwards listed unary calls with the caller's own proof. The target
// authenticates that proof itself. A server credential is never added, and an
// agent is never relayed, because it would arrive looking like this app.
type Relay struct {
	Auth    Config
	Routes  []RelayRoute
	Resolve func(context.Context, string) (string, error)
	// MayLook applies this app's own rule to every Look call. The target sees
	// the call come from this computer, so a proof that is good for something
	// else must not let a person elsewhere see what is shown here. Nil refuses.
	MayLook func(*http.Request) error
	// MayChange does the same for a Free call. The target sees such a call come
	// from this computer, so this must say that it really does.
	MayChange func(*http.Request) error
	Client    *http.Client
	// MaxBytes bounds a request body. Zero means 1 MiB.
	MaxBytes int64
}

// Paths lists what to mount.
func (l *Relay) Paths() []string {
	out := make([]string, 0, len(l.Routes))
	for _, route := range l.Routes {
		out = append(out, route.Procedure)
	}
	return out
}

func (l *Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	refuse := connect.NewErrorWriter()
	route, ok := l.route(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	client, err := l.client(r, route)
	if err != nil {
		code := connect.CodeUnavailable
		switch {
		default:
			// A person reads this, and the cause is one for the log.
			slog.WarnContext(r.Context(), "an app cannot be reached", "app", route.Target, "error", err)
			err = errors.New(route.Target + " is not running")
		case errors.Is(err, ErrHumanRequired):
			code = connect.CodeUnauthenticated
		case errors.Is(err, ErrCapability):
			code = connect.CodePermissionDenied
		}
		_ = refuse.Write(w, r, connect.NewError(code, err))
		return
	}
	limit := l.MaxBytes
	if limit <= 0 {
		limit = 1 << 20
	}
	out, err := http.NewRequestWithContext(r.Context(), http.MethodPost, client.BaseURL()+route.Procedure, http.MaxBytesReader(w, r.Body, limit))
	if err != nil {
		_ = refuse.Write(w, r, connect.NewError(connect.CodeInternal, err))
		return
	}
	for _, key := range []string{"Content-Type", "Content-Encoding", "Accept-Encoding", "Connect-Protocol-Version", "Connect-Timeout-Ms", "X-Request-Id"} {
		if value := r.Header.Get(key); value != "" {
			out.Header.Set(key, value)
		}
	}
	response, err := client.Do(out)
	if err != nil {
		slog.WarnContext(r.Context(), "an app does not answer", "app", route.Target, "error", err)
		_ = refuse.Write(w, r, connect.NewError(connect.CodeUnavailable, errors.New(route.Target+" is not answering")))
		return
	}
	defer response.Body.Close()
	for _, key := range []string{"Content-Type", "Content-Encoding"} {
		if value := response.Header.Get(key); value != "" {
			w.Header().Set(key, value)
		}
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(w, response.Body)
}

func (l *Relay) route(r *http.Request) (RelayRoute, bool) {
	if r.Method != http.MethodPost || r.URL.RawPath != "" || r.URL.RawQuery != "" {
		return RelayRoute{}, false
	}
	for _, route := range l.Routes {
		if route.Procedure == r.URL.Path {
			return route, true
		}
	}
	return RelayRoute{}, false
}

type relayClient interface {
	BaseURL() string
	Do(*http.Request) (*http.Response, error)
}

func (l *Relay) client(r *http.Request, route RelayRoute) (relayClient, error) {
	if len(r.Header.Values(cliutil.HeaderAgentIdentityToken)) != 0 || len(r.Header.Values(cliutil.HeaderAgentOperationToken)) != 0 {
		return nil, ErrHumanRequired
	}
	if route.Look && (l.MayLook == nil || l.MayLook(r) != nil) {
		return nil, ErrHumanRequired
	}
	proven, err := l.Auth.localClientFor(r, route.Target, route.Procedure, route.Capability, route.Free, l.Resolve)
	if err == nil {
		return proven, nil
	}
	if !l.unsigned(r, route, err) {
		return nil, err
	}
	address, err := l.Resolve(r.Context(), route.Target)
	if err != nil {
		return nil, err
	}
	client := l.Client
	if client == nil {
		client = &http.Client{Timeout: time.Minute}
	}
	return bareClient{base: strings.TrimRight(address, "/"), client: client}, nil
}

// unsigned says whether a call whose proof was refused may go on without any.
func (l *Relay) unsigned(r *http.Request, route RelayRoute, refused error) bool {
	switch {
	case route.Free:
		// Whoever did sign in is known not to be the owner. Leaving the proof out
		// would turn them into the person at this computer.
		if who, err := l.Auth.Authenticate(r.Context(), r); err == nil && who.Verified {
			return false
		}
		return errors.Is(refused, ErrHumanRequired) && l.MayChange != nil && l.MayChange(r) == nil
	case route.Look:
		// Signing in as someone who may not change things takes nothing away from
		// what this computer shows anyone.
		return errors.Is(refused, ErrHumanRequired) || errors.Is(refused, ErrCapability)
	}
	return false
}

// bareClient carries no proof, so the target decides what anyone may see.
type bareClient struct {
	base   string
	client *http.Client
}

func (c bareClient) BaseURL() string                            { return c.base }
func (c bareClient) Do(r *http.Request) (*http.Response, error) { return c.client.Do(r) }
