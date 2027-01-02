package nodecaller

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/proto"
)

type controlPlane struct{ key ed25519.PrivateKey }

func (c controlPlane) Sign(data []byte) []byte { return ed25519.Sign(c.key, data) }

func newControlPlane(t *testing.T) (controlPlane, string) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	return controlPlane{private}, base64.StdEncoding.EncodeToString(public)
}

const (
	change = "/demo.Service/Change"
	wish   = "make it so"
)

var noon = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

// office is a computer that joined, with an app that anybody here may use.
func office(t *testing.T) (*Provider, controlPlane) {
	t.Helper()
	plane, public := newControlPlane(t)
	dir := t.TempDir()
	for path, data := range map[string]string{nodestate.ControlPlaneKeyPath(dir): public, nodestate.NodeIDPath(dir): "office\n"} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return &Provider{Scenario: "demo", StateDir: dir, Now: func() time.Time { return noon }, Scopes: func(level string) []string { return []string{"level:" + level} }}, plane
}

func carried(t *testing.T, plane controlPlane, node, scenario, procedure, body string, at time.Time) *http.Request {
	t.Helper()
	signed, err := Sign(plane, node, scenario, procedure, "person", []byte(body), at)
	if err != nil {
		t.Fatal(err)
	}
	return brought(t, signed)
}

// brought is a call as the agent here makes it.
func brought(t *testing.T, signed *channelv1.SignedCaller) *http.Request {
	t.Helper()
	data, err := proto.Marshal(signed)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1"+change, bytes.NewReader([]byte(wish)))
	req.RemoteAddr = "127.0.0.1:5000"
	req.Header.Set(nodestate.CarriedHeader, "1")
	req.Header.Set(nodestate.CallerHeader, base64.RawURLEncoding.EncodeToString(data))
	return req
}

func TestTheOtherComputerMayDoEverythingUpToTheLimitHere(t *testing.T) {
	app, plane := office(t)
	ask := func() identity.Principal {
		t.Helper()
		req := carried(t, plane, "office", "demo", change, wish, noon)
		person, err := app.VerifyRequest(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if left, _ := io.ReadAll(req.Body); string(left) != wish {
			t.Errorf("the app gets %q", left)
		}
		return person
	}
	if person := ask(); !person.Kind.IsHuman() || person.Subject != "other-computer:person" || !slices.Equal(person.Scopes, []string{"level:" + nodestate.LevelFull}) {
		t.Errorf("without a limit: %+v", person)
	}
	for _, level := range nodestate.Levels() {
		if err := nodestate.LimitAccess(app.StateDir, level, "me", noon); err != nil {
			t.Fatal(err)
		}
		if person := ask(); !slices.Equal(person.Scopes, []string{"level:" + level}) {
			t.Errorf("at %s: %v", level, person.Scopes)
		}
	}
	if err := nodestate.LimitAccess(app.StateDir, nodestate.LevelOperate, "me", noon); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app.StateDir, "access", "limit.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if person := ask(); !slices.Equal(person.Scopes, []string{"level:" + nodestate.LevelLook}) {
		t.Errorf("with a damaged limit: %v", person.Scopes)
	}
}

// An app that works alone is known as itself, and never as a person.
func TestAnAppIsNeverAPerson(t *testing.T) {
	office, plane := office(t)
	as := func(kind channelv1.CallerKind, subject string) (identity.Principal, error) {
		signed, err := sign(plane, kind, "office", "demo", change, subject, []byte(wish), noon)
		if err != nil {
			t.Fatal(err)
		}
		return office.VerifyRequest(t.Context(), brought(t, signed))
	}
	app, err := as(channelv1.CallerKind_CALLER_KIND_APP, "monitor")
	if err != nil || app.Kind != identity.ActorService || app.Kind.IsHuman() || app.Subject != "other-computer:service:monitor" || !slices.Equal(app.Scopes, []string{"level:" + nodestate.LevelFull}) {
		t.Errorf("%+v, %v", app, err)
	}
	if _, err := as(channelv1.CallerKind_CALLER_KIND_PERSON, "service:monitor"); err == nil {
		t.Error("a person is taken for an app")
	}
	for _, kind := range []channelv1.CallerKind{channelv1.CallerKind_CALLER_KIND_UNSPECIFIED, 7} {
		if _, err := as(kind, "somebody"); err == nil {
			t.Errorf("kind %v is let in", kind)
		}
	}
	// The kind is part of what is signed.
	signed, err := SignApp(plane, "office", "demo", change, "monitor", []byte(wish), noon)
	if err != nil {
		t.Fatal(err)
	}
	caller := &channelv1.Caller{}
	if err := proto.Unmarshal(signed.GetCaller(), caller); err != nil {
		t.Fatal(err)
	}
	caller.Kind = channelv1.CallerKind_CALLER_KIND_PERSON
	if signed.Caller, err = proto.Marshal(caller); err != nil {
		t.Fatal(err)
	}
	if _, err := office.VerifyRequest(t.Context(), brought(t, signed)); err == nil {
		t.Error("an app made itself a person")
	}
}

func TestACallerIsGoodForOneCallOnly(t *testing.T) {
	app, plane := office(t)
	stranger, _ := newControlPlane(t)
	twice := carried(t, plane, "office", "demo", change, wish, noon)
	if _, err := app.VerifyRequest(t.Context(), twice.Clone(t.Context())); err != nil {
		t.Fatal(err)
	}
	outside := carried(t, plane, "office", "demo", change, wish, noon)
	outside.RemoteAddr = "192.0.2.4:5000"
	unsigned := carried(t, plane, "office", "demo", change, wish, noon)
	unsigned.Header.Set(nodestate.CallerHeader, "nonsense")
	asking := carried(t, plane, "office", "demo", change, wish, noon)
	asking.URL.RawQuery = "more=1"
	twice.Body = io.NopCloser(bytes.NewReader([]byte(wish)))
	for name, c := range map[string]struct {
		req  *http.Request
		want identity.FailureClass
	}{
		"again":              {twice, identity.FailureInvalid},
		"another computer":   {carried(t, plane, "laptop", "demo", change, wish, noon), identity.FailureInvalid},
		"another app":        {carried(t, plane, "office", "other", change, wish, noon), identity.FailureInvalid},
		"another call":       {carried(t, plane, "office", "demo", "/demo.Service/Look", wish, noon), identity.FailureInvalid},
		"another wish":       {carried(t, plane, "office", "demo", change, "delete it", noon), identity.FailureInvalid},
		"a stranger":         {carried(t, stranger, "office", "demo", change, wish, noon), identity.FailureInvalid},
		"too old":            {carried(t, plane, "office", "demo", change, wish, noon.Add(-time.Hour)), identity.FailureExpired},
		"from the future":    {carried(t, plane, "office", "demo", change, wish, noon.Add(time.Hour)), identity.FailureExpired},
		"from outside":       {outside, identity.FailureInvalid},
		"nonsense":           {unsigned, identity.FailureInvalid},
		"with a query":       {asking, identity.FailureInvalid},
		"nobody is named":    {httptest.NewRequest(http.MethodPost, change, nil), identity.FailureMissing},
		"clocks a bit apart": {carried(t, plane, "office", "demo", change, wish, noon.Add(4*time.Minute)), ""},
	} {
		_, err := app.VerifyRequest(t.Context(), c.req)
		failure, _ := identity.FailureFromError(err)
		if failure.Class != c.want {
			t.Errorf("%s: %q, want %q", name, failure.Class, c.want)
		}
	}
}

func TestACarriedCallIsKnown(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, change, nil)
	if Carried(req) {
		t.Error("a call from here counts as carried")
	}
	req.Header.Set(nodestate.CarriedHeader, "")
	if !Carried(req) {
		t.Error("an empty mark hides where a call comes from")
	}
}
