package monetization

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	credentialclient "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// accountSite stands in for the website's sign-in: it redeems a code against
// the challenge it was issued for, rotates refresh tokens and ends sessions.
type accountSite struct {
	*httptest.Server
	mu         sync.Mutex
	challenges map[string]string
	live       map[string]bool
	serial     int
}

func newAccountSite(t *testing.T) *accountSite {
	t.Helper()
	site := &accountSite{challenges: map[string]string{}, live: map[string]bool{}}
	site.Server = httptest.NewServer(http.HandlerFunc(site.serve))
	t.Cleanup(site.Close)
	return site
}

func (s *accountSite) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var body map[string]string
	_ = json.NewDecoder(r.Body).Decode(&body)
	issue := func() {
		s.serial++
		refresh := "refresh-" + strconv.Itoa(s.serial)
		s.live[refresh] = true
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "access-" + refresh, "refresh_token": refresh, "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	}
	switch r.URL.Path {
	case "/api/v1/auth/token":
		if !credentialclient.MatchesS256(body["code_verifier"], s.challenges[body["code"]]) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		delete(s.challenges, body["code"])
		issue()
	case "/api/v1/auth/refresh":
		if !s.live[body["refresh_token"]] {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		delete(s.live, body["refresh_token"])
		issue()
	case "/api/v1/auth/me":
		_ = json.NewEncoder(w).Encode(map[string]any{"user": map[string]any{"id": "u1", "email": "person@example.test"}})
	case "/api/v1/auth/logout":
		clear(s.live)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// approve is the person signing in on the page at address: the website keeps the
// challenge and answers with the address it sends the browser back to.
func (s *accountSite) approve(t *testing.T, address string) string {
	t.Helper()
	parsed, err := url.Parse(address)
	if err != nil || parsed.Path != "/api/v1/auth/authorize" {
		t.Fatalf("sign-in address = %q, %v", address, err)
	}
	query := parsed.Query()
	s.mu.Lock()
	s.serial++
	code := "code-" + strconv.Itoa(s.serial)
	s.challenges[code] = query.Get("code_challenge")
	s.mu.Unlock()
	return query.Get("redirect_uri") + "?" + url.Values{"code": {code}, "state": {query.Get("state")}}.Encode()
}

func newTestAccount(site *accountSite) *Account {
	credentials := &memoryCredentials{values: map[string]string{}}
	supporter := NewSupporter(credentials, site.URL, "")
	account := supporter.Account("test-app")
	account.OnSignedIn = nil
	return account
}

func visit(t *testing.T, address string) (int, string) {
	t.Helper()
	response, err := http.Get(address)
	if err != nil {
		return 0, err.Error()
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(response.Body)
	// A person reads it, often on a phone: a page, not bare text.
	if response.StatusCode == http.StatusOK && !strings.Contains(string(body), `name="viewport"`) {
		t.Errorf("the last page is not readable on a phone: %q", body)
	}
	return response.StatusCode, string(body)
}

func TestSignInKeepsOneSessionAndSignOutEndsItAtTheWebsite(t *testing.T) {
	ctx := context.Background()
	site := newAccountSite(t)
	account := newTestAccount(site)
	signedIn := 0
	account.OnSignedIn = func(context.Context) { signedIn++ }

	attempt, err := account.Start(ctx, true)
	if err != nil || account.State(attempt.ID) != SignInWaiting || strings.Contains(attempt.URL, attempt.ID) {
		t.Fatalf("start = %+v, %v", attempt, err)
	}
	back := site.approve(t, attempt.URL)
	if status, body := visit(t, back); status != http.StatusOK || !strings.Contains(body, "You are signed in") {
		t.Fatalf("return = %d %q", status, body)
	}
	if account.State(attempt.ID) != SignInDone || signedIn != 1 {
		t.Fatalf("state = %d, signed in %d times", account.State(attempt.ID), signedIn)
	}
	if status, _ := visit(t, back); status == http.StatusOK {
		t.Fatal("the same return counted twice")
	}
	if standing := account.Standing(ctx); !standing.SignedIn || standing.Email != "person@example.test" || standing.Trouble != "" {
		t.Fatalf("standing = %+v", standing)
	}
	if _, err := account.Start(ctx, true); !errors.Is(err, ErrSessionConfigured) {
		t.Fatalf("second sign-in = %v", err)
	}
	standing, err := account.SignOut(ctx)
	if err != nil || standing.SignedIn || standing.Trouble != "" || len(site.live) != 0 {
		t.Fatalf("sign out = %+v, %v, live %v", standing, err, site.live)
	}
	if account.Standing(ctx).SignedIn {
		t.Fatal("still signed in")
	}
}

func TestSignInCannotBeFinishedByAPageThePersonDidNotOpen(t *testing.T) {
	ctx := context.Background()
	site := newAccountSite(t)
	account := newTestAccount(site)
	attempt, err := account.Start(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := url.Parse(site.approve(t, attempt.URL))
	query := back.Query()
	query.Set("state", "guessed")
	forged := *back
	forged.RawQuery = query.Encode()
	if status, _ := visit(t, forged.String()); status != http.StatusForbidden {
		t.Fatalf("forged return = %d", status)
	}
	if account.State(attempt.ID) != SignInWaiting || account.Standing(ctx).SignedIn {
		t.Fatal("a forged return changed the attempt")
	}

	// A code issued for somebody else's attempt does not redeem here.
	other := newTestAccount(site)
	foreign, err := other.Start(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	stolen, _ := url.Parse(site.approve(t, foreign.URL))
	query = back.Query()
	query.Set("code", stolen.Query().Get("code"))
	back.RawQuery = query.Encode()
	visit(t, back.String())
	if account.State(attempt.ID) != SignInRefused || account.Standing(ctx).SignedIn {
		t.Fatalf("state = %d", account.State(attempt.ID))
	}
}

func TestSignInExpiresAndIsReplaced(t *testing.T) {
	ctx := context.Background()
	site := newAccountSite(t)
	account := newTestAccount(site)
	now := time.Now()
	account.Now = func() time.Time { return now }

	first, err := account.Start(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := account.Start(ctx, true)
	if err != nil || account.State(first.ID) != SignInExpired {
		t.Fatalf("replaced attempt still open: %v", err)
	}
	back := site.approve(t, second.URL)
	now = now.Add(signInFor)
	if status, _ := visit(t, back); status == http.StatusOK {
		t.Fatal("finished after it expired")
	}
	if account.State(second.ID) != SignInExpired || account.Standing(ctx).SignedIn {
		t.Fatalf("state = %d", account.State(second.ID))
	}
}

func TestSignInWhileAnotherAppSignedInKeepsTheFirst(t *testing.T) {
	ctx := context.Background()
	site := newAccountSite(t)
	account := newTestAccount(site)
	attempt, err := account.Start(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	site.live["other-app"] = true
	site.mu.Unlock()
	if err := account.Session.Link(ctx, "other-app"); err != nil {
		t.Fatal(err)
	}
	_, body := visit(t, site.approve(t, attempt.URL))
	if account.State(attempt.ID) != SignInRefused || !strings.Contains(body, "already signed in") {
		t.Fatalf("state = %d, %q", account.State(attempt.ID), body)
	}
}

func TestSignOutOfflineStillSignsOutAndSaysSo(t *testing.T) {
	ctx := context.Background()
	site := newAccountSite(t)
	account := newTestAccount(site)
	attempt, err := account.Start(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	visit(t, site.approve(t, attempt.URL))
	site.Close()
	account.Session.Resolver.Clear()
	if standing := account.Standing(ctx); !standing.SignedIn || standing.Trouble == "" {
		t.Fatalf("offline standing = %+v", standing)
	}
	standing, err := account.SignOut(ctx)
	if err != nil || standing.SignedIn || !strings.Contains(standing.Trouble, "could not be told") {
		t.Fatalf("offline sign out = %+v, %v", standing, err)
	}
	if on, _ := account.Session.Configured(ctx); on {
		t.Fatal("session kept")
	}
}

func (m *memoryCredentials) Delete(_ context.Context, identity, field string) error {
	delete(m.values, identity+"/"+field)
	return nil
}
