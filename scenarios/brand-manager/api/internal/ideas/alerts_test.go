package ideas

import (
	"context"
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
