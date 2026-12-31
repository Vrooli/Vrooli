package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlertsRequireOptInAndKeepContentPrivate(t *testing.T) {
	var args []string
	settings := "{}"
	h := alerts(func() ([]byte, error) { return []byte(settings), nil }, func(ctx context.Context, command ...string) error { args = command; return nil })
	test := func(mode string) int {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"pending":7,"state":"private draft","round":true}`))
		r.Header.Set("X-Vrooli-Test-Mode", mode)
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}
	if test("") != 403 || args != nil {
		t.Fatal("alert accepted before opt in")
	}
	settings = `{"n_hub":true,"n_done":true}`
	if test("1") != 403 || args != nil {
		t.Fatal("test request accepted")
	}
	if test("") != 200 || !strings.Contains(strings.Join(args, " "), "7") || strings.Contains(strings.Join(args, " "), "private draft") {
		t.Fatal(args)
	}
}

func TestAlertFailureDoesNotClaimDelivery(t *testing.T) {
	for _, tc := range []struct {
		name, settings, body string
		sendErr              error
		status               int
		code                 string
	}{
		{"bad settings", "null", "{}", nil, 503, "settings_unavailable"},
		{"missing summary", `{"n_hub":true}`, `{"state":" "}`, nil, 400, "invalid_alert"},
		{"oversized", `{"n_hub":true}`, strings.Repeat("x", 2049), nil, 413, "payload_too_large"},
		{"offline", `{"n_hub":true}`, `{"state":"a"}`, errors.New("private hub details"), 503, "alert_unavailable"},
		{"timeout", `{"n_hub":true}`, `{"state":"a"}`, context.DeadlineExceeded, 504, "alert_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			h := alerts(func() ([]byte, error) { return []byte(tc.settings), nil }, func(context.Context, ...string) error { calls++; return tc.sendErr })
			w := httptest.NewRecorder()
			h(w, httptest.NewRequest("POST", "/", strings.NewReader(tc.body)))
			var resp struct {
				Code     string
				Accepted bool
			}
			if json.Unmarshal(w.Body.Bytes(), &resp) != nil || w.Code != tc.status || resp.Code != tc.code || resp.Accepted || strings.Contains(w.Body.String(), "private hub details") {
				t.Fatalf("%d %s", w.Code, w.Body)
			}
			if tc.sendErr == nil && calls != 0 || tc.sendErr != nil && calls != 1 {
				t.Errorf("sender called %d times", calls)
			}
		})
	}
}
