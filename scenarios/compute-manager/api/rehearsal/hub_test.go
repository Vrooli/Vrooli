//go:build rehearsal && linux

package rehearsal

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/hubsender"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	hubv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hubconnect "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	hubshared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
	authv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-authenticator/v1/accounts"
)

// principals are the names Compute Manager may act under at other apps, from
// the list it ships.
func (t *town) principals() string {
	t.Helper()
	var own struct {
		Principals []struct {
			Name     string   `json:"name"`
			Resource string   `json:"resource"`
			Scopes   []string `json:"scopes"`
		} `json:"principals"`
	}
	check(t, json.Unmarshal(must[[]byte](t)(os.ReadFile(filepath.Join(os.Getenv("VROOLI_ROOT"), "scenarios/compute-manager/.vrooli/service-principals.json"))), &own))
	return string(must[[]byte](t)(json.Marshal(own.Principals)))
}

// hub stands in for Notification Hub. It takes notices as the real one does,
// from a sender the sign-in service vouches for, and delivers them nowhere.
type hub struct {
	hubconnect.UnimplementedNotificationsServiceHandler
	mu      sync.Mutex
	refuses bool
	turned  int
	got     []*hubv1.SendRequest
}

// startHub needs the real sign-in service. The person lets Compute Manager
// send, once, as they would on a real computer.
func (t *town) startHub() *hub {
	t.Helper()
	_, err := t.signIn.IssueServicePrincipal(t.Context(), connect.NewRequest(&authv1.IssueServicePrincipalRequest{AccessToken: t.bearer, Name: hubsender.Principal("compute-manager")}))
	check(t, err)
	h := &hub{}
	mux := http.NewServeMux()
	mux.Handle(hubconnect.NewNotificationsServiceHandler(h))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	t.publish("home", "notification-hub", os.Getpid(), map[string]int{"api": server.Listener.Addr().(*net.TCPAddr).Port})
	// Notices go to the person who opened the app.
	_, err = t.activity.GetNotices(t.Context(), connect.NewRequest(&activityv1.GetNoticesRequest{}))
	check(t, err)
	return h
}

func (h *hub) SendScoped(_ context.Context, req *connect.Request[hubv1.SendScopedRequest]) (*connect.Response[hubv1.SendResponse], error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if sender := subject(req.Header().Get("Authorization")); sender != hubsender.Principal("compute-manager") {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("this sender is not known"))
	}
	if h.refuses {
		h.turned++
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("not now"))
	}
	notice := req.Msg.GetNotice()
	// The real one keeps a repeated key once.
	if !slices.ContainsFunc(h.got, func(n *hubv1.SendRequest) bool { return n.GetIdempotencyKey() == notice.GetIdempotencyKey() }) {
		h.got = append(h.got, notice)
	}
	return connect.NewResponse(&hubv1.SendResponse{Notification: &hubshared.Notification{
		Id: uuid.NewString(), RequestedBy: req.Msg.GetExpectedRecipient(), IdempotencyKey: "compute-manager/scoped/" + notice.GetIdempotencyKey(),
	}}), nil
}

// subject is who a token names. The sign-in service in here made it, so its
// signature is not read again.
func subject(authorization string) string {
	parts := strings.Split(strings.TrimPrefix(authorization, "Bearer "), ".")
	if len(parts) != 3 {
		return ""
	}
	raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
	var claims struct {
		Subject string `json:"sub"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Subject
}

func (h *hub) refuse(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refuses = on
}

func (h *hub) refused() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.turned
}

// about lists the notices that name this computer.
func (h *hub) about(name string) (out []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, n := range h.got {
		if strings.Contains(n.GetTitle()+n.GetBody(), name) {
			out = append(out, n.GetTitle()+": "+n.GetBody())
		}
	}
	return out
}

// An ended rental is told once, also when the first try finds nobody and the
// app starts again in between.
func TestAnEndIsToldOnce(real *testing.T) {
	p := person{town: buildTown(real, true)}
	p.hands = byAPI{p.town}
	p.connect(hetzner)
	p.setLimit("EUR", 50)
	told := p.startHub()
	told.refuse(true)
	id := p.rented("hetzner/fsn1/ccx23", "Test runner", 5*time.Hour)
	p.do(endNow(id))
	p.receipt(id, 2*time.Minute)
	// Compute Manager looks once a minute.
	p.until("a notice to be tried", 90*time.Second, func() bool { return told.refused() > 0 })
	told.refuse(false)
	p.manager.kill()
	p.startManager()
	p.until("the notice", 90*time.Second, func() bool { return len(told.about("Test runner")) > 0 })
	time.Sleep(65 * time.Second)
	if all := told.about("Test runner"); len(all) != 1 || !strings.Contains(all[0], "has ended") {
		p.Errorf("one rental ended, and the person was told %q", all)
	}
	p.agree()
}
