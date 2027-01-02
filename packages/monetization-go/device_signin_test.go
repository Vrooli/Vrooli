package monetization

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// deviceSite answers each ask with the next of its words, then as the account
// site does.
type deviceSite struct {
	*accountSite
	mu       sync.Mutex
	answers  []string
	computer string
}

func newDeviceAccount(t *testing.T, answers ...string) (*Account, *deviceSite, *[]time.Duration) {
	t.Helper()
	inner := newAccountSite(t)
	site := &deviceSite{accountSite: inner, answers: answers}
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/auth/device") {
			inner.serve(w, r)
			return
		}
		site.mu.Lock()
		defer site.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/v1/auth/device" {
			body := make([]byte, 256)
			n, _ := r.Body.Read(body)
			site.computer = string(body[:n])
			_, _ = w.Write([]byte(`{"device_code":"secret","user_code":"BCDF-GHJK","expires_in":600,"interval":5}`))
			return
		}
		answer := "authorization_pending"
		if len(site.answers) > 0 {
			answer, site.answers = site.answers[0], site.answers[1:]
		}
		if answer == "approved" {
			inner.mu.Lock()
			inner.live["device-refresh"] = true
			inner.mu.Unlock()
			_, _ = w.Write([]byte(`{"refresh_token":"device-refresh"}`))
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"` + answer + `"}`))
	}))
	t.Cleanup(front.Close)
	account := NewSupporter(&memoryCredentials{values: map[string]string{}}, front.URL, "").Account("test-app")
	account.OnSignedIn = nil
	account.Computer = func(context.Context) string { return "Studio PC" }
	var pauses []time.Duration
	var mu sync.Mutex
	account.pause = func(d time.Duration) <-chan time.Time {
		mu.Lock()
		pauses = append(pauses, d)
		mu.Unlock()
		return time.After(time.Millisecond)
	}
	return account, site, &pauses
}

func settled(t *testing.T, account *Account, id string) SignInState {
	t.Helper()
	for range 500 {
		if state := account.State(id); state != SignInWaiting {
			return state
		}
		time.Sleep(2 * time.Millisecond)
	}
	return SignInWaiting
}

func TestCodeSignInCollectsTheSessionSlowly(t *testing.T) {
	ctx := context.Background()
	account, site, pauses := newDeviceAccount(t, "authorization_pending", "slow_down", "approved")
	attempt, err := account.Start(ctx, false)
	if err != nil || attempt.Code != "BCDF-GHJK" || !strings.HasSuffix(attempt.URL, "/auth/device") || strings.ContainsAny(attempt.URL, "?#") {
		t.Fatalf("start = %+v, %v", attempt, err)
	}
	if !strings.Contains(site.computer, "Studio PC") {
		t.Fatalf("computer named %q", site.computer)
	}
	if got := settled(t, account, attempt.ID); got != SignInDone {
		t.Fatalf("state = %d", got)
	}
	if standing := account.Standing(ctx); !standing.SignedIn || standing.Email == "" {
		t.Fatalf("standing = %+v", standing)
	}
	want := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second}
	if len(*pauses) != len(want) || (*pauses)[0] != want[0] || (*pauses)[2] != want[2] {
		t.Fatalf("pauses = %v", *pauses)
	}
}

func TestCodeSignInEndsWhenDeclinedExpiredOrSignedOut(t *testing.T) {
	ctx := context.Background()
	for answer, want := range map[string]SignInState{"access_denied": SignInRefused, "expired_token": SignInExpired} {
		account, _, _ := newDeviceAccount(t, answer)
		attempt, err := account.Start(ctx, false)
		if err != nil || settled(t, account, attempt.ID) != want || account.Standing(ctx).SignedIn {
			t.Fatalf("%s: %v", answer, err)
		}
	}
	account, site, _ := newDeviceAccount(t)
	attempt, err := account.Start(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := account.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	site.mu.Lock()
	site.answers = []string{"approved"}
	site.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	if account.State(attempt.ID) != SignInExpired || account.Standing(ctx).SignedIn {
		t.Fatal("an attempt signed out of still signed in")
	}
}

func TestAWebsiteWithoutCodesLeavesTheBrowserWay(t *testing.T) {
	account := newTestAccount(newAccountSite(t))
	attempt, err := account.Start(context.Background(), false)
	if err != nil || attempt.Code != "" || !strings.Contains(attempt.URL, "/api/v1/auth/authorize") {
		t.Fatalf("start = %+v, %v", attempt, err)
	}
}

// Which way to sign in is the screen's guess. A wrong one costs a second try:
// the browser attempt is closed and a code takes its place.
func TestAWrongGuessAboutTheBrowserCostsOnlyASecondTry(t *testing.T) {
	ctx := context.Background()
	account, _, _ := newDeviceAccount(t)
	first, err := account.Start(ctx, true)
	if err != nil || first.Code != "" {
		t.Fatalf("browser start = %+v, %v", first, err)
	}
	second, err := account.Start(ctx, false)
	if err != nil || second.Code == "" || account.State(first.ID) != SignInExpired || account.State(second.ID) != SignInWaiting {
		t.Fatalf("second try = %+v, %v", second, err)
	}
	if _, err := account.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
}
