package signin

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/proto"
)

type identityKey struct{ ed25519.PrivateKey }

func (k identityKey) Sign(data []byte) []byte { return ed25519.Sign(k.PrivateKey, data) }

// A call that the agent brings from another computer arrives like one that a
// person here makes. The first computer signs for its person, and joining it was the
// yes: they may change everything, unless a person here set a limit.
func TestThePersonAtTheFirstComputerCountsHere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", "")
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := installation.AgentStateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string]string{nodestate.ControlPlaneKeyPath(dir): base64.StdEncoding.EncodeToString(public), nodestate.NodeIDPath(dir): "office"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const change = "/any.Service/Change"
	request := func(marks ...string) *http.Request {
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+change, bytes.NewReader([]byte("wish")))
		req.RemoteAddr = "127.0.0.1:44000"
		for _, mark := range marks {
			req.Header.Set(mark, "1")
		}
		return req
	}
	signed := func() *http.Request {
		caller, err := nodecaller.Sign(identityKey{private}, "office", installation.ScenarioName, change, "person", []byte("wish"), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		data, err := proto.Marshal(caller)
		if err != nil {
			t.Fatal(err)
		}
		req := request(nodestate.CarriedHeader)
		req.Header.Set(nodestate.CallerHeader, base64.RawURLEncoding.EncodeToString(data))
		return req
	}
	mayChange := func(req *http.Request) bool {
		t.Helper()
		may := false
		authn.Middleware(Config())(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			may = authz.RequireMutation(r.Context()) == nil
		})).ServeHTTP(httptest.NewRecorder(), req)
		return may
	}
	limits := map[string]func() error{
		"none":    func() error { return nil },
		"operate": func() error { return nodestate.LimitAccess(dir, nodestate.LevelOperate, "me", time.Now()) },
		"look":    func() error { return nodestate.LimitAccess(dir, nodestate.LevelLook, "me", time.Now()) },
		"lifted":  func() error { return nodestate.LimitAccess(dir, nodestate.LevelFull, "me", time.Now()) },
		// It might hold a limit, so it counts as the lowest.
		"damaged": func() error { return os.WriteFile(filepath.Join(dir, "access", "limit.json"), []byte("{"), 0o600) },
	}
	for _, limit := range []string{"none", "operate", "look", "lifted", "damaged"} {
		if err := limits[limit](); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"personal_local", ""} {
			t.Setenv("VROOLI_AUTH_MODE", mode)
			if got := mayChange(request()); got != (mode == "personal_local") {
				t.Errorf("%q %q: a person here may change something: %v", mode, limit, got)
			}
			if mayChange(request(nodestate.CarriedHeader)) || mayChange(request(nodestate.CallerHeader)) {
				t.Errorf("%q %q: a call without a good name changes something", mode, limit)
			}
			if got := mayChange(signed()); got != (limit == "none" || limit == "lifted") {
				t.Errorf("%q %q: the person there may change something: %v", mode, limit, got)
			}
		}
	}
}
