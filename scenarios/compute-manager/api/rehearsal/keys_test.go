//go:build rehearsal && linux

package rehearsal

import (
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"compute-manager/internal/pretend"

	"connectrpc.com/connect"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/keys/keysv1connect"
)

// startPages serves the app's own pages, as its interface does.
func (t *town) startPages() string { t.Helper(); return t.pagesOf("compute-manager", t.api) }

// pagesOf serves one app's pages, in front of its API.
func (t *town) pagesOf(app, api string) string {
	t.Helper()
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	behind := must[int](t)(strconv.Atoi(must[*url.URL](t)(url.Parse(api)).Port()))
	env := append(t.common("home", behind), fmt.Sprintf("UI_PORT=%d", port))
	p := t.start("the pages of "+app, filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios", app, "ui"), env, box+"/node", "server.js")
	t.healthy(p, base)
	return base
}

// keyPage stands in for Vrooli Onboarding: a page for each key, which saves
// what is typed and leads back. While old is set, it has only the list.
func (t *town) keyPage(old *atomic.Bool) {
	t.Helper()
	const pages = "/keys/vrooli/compute-manager/"
	mux := http.NewServeMux()
	mux.HandleFunc(keysv1connect.KeysServiceListKeysProcedure, func(w http.ResponseWriter, r *http.Request) {
		if old.Load() {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusMethodNotAllowed)
	})
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "All keys") })
	mux.HandleFunc("GET "+pages+"{field}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<title>Key</title><link rel="icon" href="data:,"><main><form method="post"><label>Paste %s <input name="key"></label><button>Save</button></form></main>`, html.EscapeString(r.PathValue("field")))
	})
	mux.HandleFunc("POST "+pages+"{field}", func(w http.ResponseWriter, r *http.Request) {
		answer := "none"
		if key := r.FormValue("key"); key != "" {
			t.keys("home", map[string]string{r.PathValue("field"): key})
			answer = "saved"
		}
		back, err := url.Parse(r.URL.Query().Get("back"))
		if err != nil || back.Host != "" || !strings.HasPrefix(back.Path, "/") {
			http.Error(w, "that is not a way back", http.StatusBadRequest)
			return
		}
		asked := back.Query()
		asked.Set("key", answer)
		back.RawQuery = asked.Encode()
		w.Header().Set("Location", back.String())
		w.WriteHeader(http.StatusSeeOther)
	})
	line := must[net.Listener](t)(net.Listen("tcp", "127.0.0.1:0"))
	server := &http.Server{Handler: mux, ReadHeaderTimeout: time.Second}
	go func() { _ = server.Serve(line) }()
	t.Cleanup(func() { _ = server.Close() })
	port := line.Addr().(*net.TCPAddr).Port
	t.publish("home", "vrooli-onboarding", os.Getpid(), map[string]int{"api": port, "ui": port})
}

// Connecting opens the one key that is needed, on this computer and through
// the tunnel, and comes back. Only a check says whether the key works.
func TestConnectingOpensOneKey(real *testing.T) {
	p := person{town: newTown(real)}
	p.hands = byAPI{p.town}
	for _, field := range []string{"hetzner-look-token", "hetzner-api-token"} {
		p.forget("home", field)
	}
	old := &atomic.Bool{}
	old.Store(true)
	p.keyPage(old)
	pages := p.startPages()

	page := func(host, method, path string, form url.Values) (int, string, string) {
		p.Helper()
		req := must[*http.Request](p)(http.NewRequestWithContext(p.Context(), method, pages+path, strings.NewReader(form.Encode())))
		req.Host = host
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res := must[*http.Response](p)((&http.Transport{}).RoundTrip(req))
		defer res.Body.Close()
		return res.StatusCode, string(must[[]byte](p)(io.ReadAll(res.Body))), res.Header.Get("Location")
	}
	ask := func(what accountsv1.Permission) string {
		p.Helper()
		return must[*connect.Response[accountsv1.ConnectResponse]](p)(p.accounts.Connect(p.Context(), connect.NewRequest(&accountsv1.ConnectRequest{ProviderId: hetzner, Permission: what}))).Msg.GetKeyPromptUrl()
	}
	works := func() *accountsv1.Account {
		p.Helper()
		return must[*connect.Response[accountsv1.CheckAccountResponse]](p)(p.accounts.CheckAccount(p.Context(), connect.NewRequest(&accountsv1.CheckAccountRequest{ProviderId: hetzner}))).Msg.GetAccount()
	}
	const back = "/accounts?provider=hetzner"
	at := func(prompt string) string { return prompt + "?back=" + url.QueryEscape(back) }

	list := ask(accountsv1.Permission_PERMISSION_LOOK)
	if code, text, _ := page("localhost", http.MethodGet, list, nil); code != http.StatusOK || text != "All keys" {
		p.Errorf("an older Onboarding at %s answers %d %q", list, code, text)
	}
	old.Store(false)

	for _, one := range []struct {
		what        accountsv1.Permission
		field, host string
		key         string
	}{
		{accountsv1.Permission_PERMISSION_LOOK, "hetzner-look-token", "localhost", pretend.LookKey},
		{accountsv1.Permission_PERMISSION_RENT, "hetzner-api-token", "compute-manager.tunnel.test", pretend.FullKey},
	} {
		prompt := at(ask(one.what))
		if code, text, _ := page(one.host, http.MethodGet, prompt, nil); code != http.StatusOK || !strings.Contains(text, "Paste "+one.field) {
			p.Fatalf("%s answers %d %q", prompt, code, text)
		}
		if _, _, to := page(one.host, http.MethodPost, prompt, nil); to != back+"&key=none" && to != "/accounts?key=none&provider=hetzner" {
			p.Errorf("not now leads to %q", to)
		}
		if got := works(); got.GetKeyState() == "ok" || got.GetProblem() == "" {
			p.Errorf("without a key the account says %q, %q", got.GetKeyState(), got.GetProblem())
		}
		_, _, to := page(one.host, http.MethodPost, prompt, url.Values{"key": {"not-the-key"}})
		if got := works(); got.GetKeyState() == "ok" || got.GetProblem() == "" {
			p.Errorf("saved is taken for working: %q, %q", got.GetKeyState(), got.GetProblem())
		}
		if again := at(ask(one.what)); again != prompt {
			p.Errorf("the same key is asked for at %s, and then at %s", prompt, again)
		}
		page(one.host, http.MethodPost, prompt, url.Values{"key": {one.key}})
		if code, _, _ := page(one.host, http.MethodGet, to, nil); code != http.StatusOK || !strings.HasPrefix(to, "/accounts?") {
			p.Errorf("the way back, %q, answers %d", to, code)
		}
		// Hetzner tells no one what a key may do, so that stays unknown.
		if got := works(); got.GetKeyState() != "ok" || got.GetProblem() != "" || got.GetPermission() != one.what {
			p.Errorf("with the right key the account says %q, %q, allowed %v", got.GetKeyState(), got.GetProblem(), got.GetPermission())
		}
	}
	if code, _, _ := page("localhost", http.MethodGet, "/embedded/agent-manager/", nil); code != http.StatusForbidden {
		p.Errorf("another app answers %d through this one", code)
	}
	p.skip("opening the watcher's own key", "Nothing in the contract carries its address yet")
}
