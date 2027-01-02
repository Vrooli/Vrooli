package monetization

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// Signing in is for the computer, not for one app, and the person signs in on
// the website. There are two ways, with one session at the end of both:
//
//   - from any device: the computer shows a short code, the person approves it
//     on the website, the computer collects its session (RFC 8628);
//   - in a browser on this computer: the website sends that browser back to an
//     address that exists only here, only for this attempt.
//
// Either way the refresh token goes straight into credential authority.
// Nothing here logs a password, token, code or email.

const (
	signInFor      = 10 * time.Minute
	signInExchange = 20 * time.Second
	signInPath     = "/signed-in"
	// devicePause is the least time between two asks of the website.
	devicePause = 5 * time.Second
)

// SignInState is where one attempt stands.
type SignInState int

const (
	SignInWaiting SignInState = iota + 1
	SignInDone
	SignInRefused
	SignInExpired
)

// SignInAttempt is what the app shows while it waits. With a Code, URL may be
// opened on any device and the person types the code there. Without one, URL
// works in a browser on this computer only.
type SignInAttempt struct {
	ID        string
	URL       string
	Code      string
	ExpiresAt time.Time
}

// Standing is who this computer is signed in as. Trouble says why that could
// not be confirmed, or why a sign-in ended.
type Standing struct {
	SignedIn bool
	Email    string
	Trouble  string
}

// Account signs this computer in and out. There is at most one attempt at a
// time: a new one replaces the one before it.
type Account struct {
	// Session is the computer's one customer session.
	Session *SessionModule
	// ClientID names the asking app to the website.
	ClientID string
	// Computer is what the approval page calls this computer. The host name
	// when nil or empty.
	Computer func(context.Context) string
	// OnSignedIn runs once a sign-in is kept.
	OnSignedIn func(context.Context)
	Now        func() time.Time

	// pause waits between two asks; nil is time.After.
	pause func(time.Duration) <-chan time.Time

	mu      sync.Mutex
	attempt *signIn
	// keeping orders storing a session against signing out.
	keeping sync.Mutex
}

type signIn struct {
	SignInAttempt
	state SignInState
	// used is set while the attempt is being turned into a session.
	used bool
	// stop ends the attempt's listener or its asking. It may be called twice.
	stop func()
}

// Account signs in on the same session this record is checked against, and
// fetches the record as soon as someone is signed in.
func (s *Supporter) Account(clientID string) *Account {
	session := NewSessionModule(s.Session.Credentials, credentialclient.SubscriptionIdentity, credentialclient.SubscriptionField)
	session.Resolver = s.Session
	return &Account{Session: session, ClientID: clientID, Now: s.Now, OnSignedIn: func(ctx context.Context) {
		// A failure leaves the kept record; Current asks again later.
		_, _ = s.Refresh(ctx)
	}}
}

func (a *Account) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

// Standing answers who is signed in. A website that cannot be reached leaves
// the computer signed in.
func (a *Account) Standing(ctx context.Context) Standing {
	configured, err := a.Session.Configured(ctx)
	if err != nil {
		return Standing{Trouble: "The sign-in kept on this computer could not be read."}
	}
	if !configured {
		return Standing{}
	}
	ctx, cancel := context.WithTimeout(ctx, supporterAsk)
	defer cancel()
	resolver := a.Session.Resolver
	access, err := resolver.Resolve(ctx)
	email := ""
	if err == nil {
		email, err = resolver.ResolveIdentityAt(ctx, resolver.LPBSBaseURL, access.AccessToken)
	}
	switch {
	case err == nil:
		return Standing{SignedIn: true, Email: email}
	case errors.Is(err, credentialclient.ErrCredentialAbsent):
		return Standing{}
	case errors.Is(err, credentialclient.ErrSubscriptionUnauthorized):
		return Standing{Trouble: "vrooli.com ended this sign-in. Sign in again."}
	}
	return Standing{SignedIn: true, Trouble: "vrooli.com could not be reached."}
}

// Start begins a sign-in. browserHere says the person's browser is on this
// computer; otherwise they get a code to approve on any device. A website
// without the code step leaves only the browser way. It returns
// ErrSessionConfigured when the computer is already signed in.
func (a *Account) Start(ctx context.Context, browserHere bool) (SignInAttempt, error) {
	configured, err := a.Session.Configured(ctx)
	if err != nil {
		return SignInAttempt{}, err
	}
	if configured {
		on, err := a.Session.SignedIn(ctx)
		if err != nil {
			return SignInAttempt{}, err
		}
		if on {
			return SignInAttempt{}, ErrSessionConfigured
		}
	}
	// The id is separate from anything the website sees.
	id, err := credentialclient.NewPKCEChallenge()
	if err != nil {
		return SignInAttempt{}, err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	var attempt *signIn
	if !browserHere {
		attempt, err = a.startDevice(ctx)
	}
	if browserHere || errors.Is(err, credentialclient.ErrDeviceUnsupported) {
		attempt, err = a.startBrowser()
	}
	if err != nil {
		return SignInAttempt{}, err
	}
	attempt.ID = id.State
	if a.attempt != nil {
		a.attempt.stop()
	}
	a.attempt = attempt
	return attempt.SignInAttempt, nil
}

// startDevice asks the website for a code and waits for its approval. The
// caller holds a.mu, so the goroutine cannot act before the attempt is kept.
func (a *Account) startDevice(ctx context.Context) (*signIn, error) {
	resolver := a.Session.Resolver
	ctx, cancel := context.WithTimeout(ctx, signInExchange)
	defer cancel()
	computer := ""
	if a.Computer != nil {
		computer = a.Computer(ctx)
	}
	if computer == "" {
		computer, _ = os.Hostname()
	}
	start, err := credentialclient.BeginDevice(ctx, resolver.HTTPClient, resolver.LPBSBaseURL, computer)
	if err != nil {
		return nil, err
	}
	waiting, stop := context.WithTimeout(context.Background(), start.ExpiresIn)
	attempt := &signIn{
		SignInAttempt: SignInAttempt{
			// The page is built from the authority, never from the answer.
			URL:  strings.TrimRight(resolver.LPBSBaseURL, "/") + credentialclient.DeviceVerificationPath,
			Code: start.Code, ExpiresAt: a.now().Add(start.ExpiresIn),
		},
		state: SignInWaiting, stop: stop,
	}
	go a.collect(waiting, attempt, start.Secret, max(start.Interval, devicePause))
	return attempt, nil
}

// collect asks slowly until the person answers or the code runs out. A website
// that cannot be reached is asked again.
func (a *Account) collect(ctx context.Context, attempt *signIn, secret string, interval time.Duration) {
	pause := a.pause
	if pause == nil {
		pause = time.After
	}
	resolver := a.Session.Resolver
	for {
		select {
		case <-ctx.Done():
			return
		case <-pause(interval):
		}
		ask, cancel := context.WithTimeout(ctx, signInExchange)
		refresh, err := credentialclient.PollDevice(ask, resolver.HTTPClient, resolver.LPBSBaseURL, secret)
		cancel()
		switch {
		case errors.Is(err, credentialclient.ErrDevicePending):
		case errors.Is(err, credentialclient.ErrDeviceSlowDown):
			interval += devicePause
		case errors.Is(err, credentialclient.ErrDeviceDenied):
			a.settle(attempt, SignInRefused)
			return
		case errors.Is(err, credentialclient.ErrDeviceExpired):
			a.settle(attempt, SignInExpired)
			return
		case err != nil:
		default:
			keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), signInExchange)
			defer cancel()
			state := SignInDone
			if err := a.keep(keep, attempt, refresh); err != nil {
				state = SignInRefused
			}
			a.settle(attempt, state)
			return
		}
	}
}

// startBrowser listens on this computer for the website's return.
func (a *Account) startBrowser() (*signIn, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	redirect := "http://" + listener.Addr().String() + signInPath
	challenge, address, err := a.Session.Resolver.BeginAuthorizationCode(a.Session.Resolver.LPBSBaseURL, a.ClientID, redirect)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	attempt := &signIn{SignInAttempt: SignInAttempt{URL: address, ExpiresAt: a.now().Add(signInFor)}, state: SignInWaiting}
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+signInPath, func(w http.ResponseWriter, r *http.Request) { a.finish(w, r, attempt, challenge, redirect) })
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	timer := time.AfterFunc(signInFor, func() { _ = server.Close() })
	attempt.stop = sync.OnceFunc(func() {
		timer.Stop()
		// Shutdown lets the page that finished the attempt receive its answer.
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), signInExchange)
			defer cancel()
			_ = server.Shutdown(ctx)
		}()
	})
	go func() { _ = server.Serve(listener) }()
	return attempt, nil
}

// keep stores an approved session, unless the attempt was replaced or signed
// out in the meantime: then the token is dropped.
func (a *Account) keep(ctx context.Context, attempt *signIn, refresh string) error {
	a.keeping.Lock()
	defer a.keeping.Unlock()
	a.mu.Lock()
	current := a.attempt == attempt
	a.mu.Unlock()
	if !current {
		return errors.New("sign-in attempt is over")
	}
	if err := a.Session.Link(ctx, refresh); err != nil {
		return err
	}
	if a.OnSignedIn != nil {
		a.OnSignedIn(ctx)
	}
	return nil
}

func (a *Account) settle(attempt *signIn, state SignInState) {
	a.mu.Lock()
	attempt.state = state
	a.mu.Unlock()
	attempt.stop()
}

// State answers for one attempt. An attempt that was replaced, or that this
// run of the app never began, has expired.
func (a *Account) State(id string) SignInState {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.attempt == nil || a.attempt.ID != id {
		return SignInExpired
	}
	if a.attempt.state == SignInWaiting && !a.attempt.used && !a.now().Before(a.attempt.ExpiresAt) {
		a.attempt.state = SignInExpired
		a.attempt.stop()
	}
	return a.attempt.state
}

// finish receives the person's browser back from the website. Only the page
// opened for this attempt knows its state, and it counts once.
func (a *Account) finish(w http.ResponseWriter, r *http.Request, attempt *signIn, challenge credentialclient.PKCEChallenge, redirect string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	query := r.URL.Query()
	a.mu.Lock()
	if a.attempt != attempt || attempt.used || !a.now().Before(attempt.ExpiresAt) ||
		subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(challenge.State)) != 1 {
		a.mu.Unlock()
		lastPage(w, http.StatusForbidden, "This sign-in is no longer open. Start again in the app.")
		return
	}
	attempt.used = true
	a.mu.Unlock()

	// Closing the page must not leave a half-kept session.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), signInExchange)
	defer cancel()
	resolver := a.Session.Resolver
	_, refresh, err := credentialclient.RedeemAuthorizationCode(ctx, resolver.HTTPClient, resolver.LPBSBaseURL, a.ClientID, redirect, query.Get("code"), challenge)
	if err == nil {
		err = a.keep(ctx, attempt, refresh)
	}
	state, answer := SignInDone, "You are signed in. You can close this page."
	switch {
	case errors.Is(err, ErrSessionConfigured):
		state, answer = SignInRefused, "This computer is already signed in, so nothing changed."
	case err != nil:
		state, answer = SignInRefused, "Sign-in did not finish. Start again in the app."
	}
	lastPage(w, http.StatusOK, answer)
	a.settle(attempt, state)
}

// lastPage is what the person's browser shows when the website sends it back,
// often on a phone. The sentence is one of ours, never something received.
func lastPage(w http.ResponseWriter, status int, sentence string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><meta name="color-scheme" content="light dark"><title>Vrooli</title><body style="font:1.25rem/1.5 system-ui,sans-serif;margin:20vh auto;max-width:26rem;padding:0 1.5rem;text-align:center"><p>`+sentence+`</p></body></html>`)
}

// SignOut drops any waiting attempt and ends the session, here and at the
// website. The supporter record is left to run its normal time.
func (a *Account) SignOut(ctx context.Context) (Standing, error) {
	a.mu.Lock()
	if a.attempt != nil {
		a.attempt.stop()
		a.attempt = nil
	}
	a.mu.Unlock()
	a.keeping.Lock()
	defer a.keeping.Unlock()
	ended, err := a.Session.SignOut(ctx)
	if err != nil {
		return Standing{}, err
	}
	if !ended {
		return Standing{Trouble: "Signed out here. vrooli.com could not be told, so end the sign-in in your account there."}, nil
	}
	return Standing{}, nil
}
