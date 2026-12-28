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
	"google.golang.org/protobuf/proto"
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
	mu             sync.Mutex
	refuses, loses bool
	turned         int
	got            []*hubv1.SendScopedRequest
	// wrong is what the real one would never take.
	wrong []string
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
	t.Cleanup(func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if len(h.wrong) > 0 {
			t.Errorf("Notification Hub would refuse these notices: %q", h.wrong)
		}
	})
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
	i := slices.IndexFunc(h.got, func(n *hubv1.SendScopedRequest) bool {
		return n.GetNotice().GetIdempotencyKey() == notice.GetIdempotencyKey()
	})
	why := unfit(req.Msg, time.Now())
	switch {
	case why != "":
	case i < 0:
		h.got = append(h.got, req.Msg)
	case !proto.Equal(h.got[i], req.Msg):
		why = "the key already identifies different terms"
	}
	if why != "" {
		h.wrong = append(h.wrong, notice.GetTitle()+": "+why)
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New(why))
	}
	if h.loses {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("taken, and the answer was lost"))
	}
	return connect.NewResponse(&hubv1.SendResponse{Notification: &hubshared.Notification{
		Id: uuid.NewString(), RequestedBy: req.Msg.GetExpectedRecipient(), IdempotencyKey: "compute-manager/scoped/" + notice.GetIdempotencyKey(),
	}}), nil
}

// unfit is why the real Hub refuses a notice, whatever it already has. Its
// rules are in notification-hub's handlers/notifications/scoped.go and
// internal/hub/scoped_notifications.go.
func unfit(req *hubv1.SendScopedRequest, now time.Time) string {
	n, key := req.GetNotice(), req.GetNotice().GetIdempotencyKey()
	expires, err := time.Parse(time.RFC3339Nano, req.GetExpiresAt())
	category := strings.TrimSpace(req.GetCategory())
	switch {
	case req.GetExpectedRecipient() == "":
		return "it is for nobody"
	case err != nil || category == "" || len(category) > 64 || key == "" || len(key) > 128 || strings.TrimSpace(n.GetBody()) == "" ||
		n.GetSensitivityLabel() != "private" || n.GetScheduledAt() != "" || n.GetUrgency() != "" || n.GetDedupeKey() != "" ||
		n.GetDedupeWindowSeconds() != 0 || n.GetDigestWindowSeconds() != 0:
		return "invalid scoped notice terms"
	case expires.Sub(now) > 25*time.Hour:
		return "it lasts too long"
	case !now.Before(expires):
		return "it has expired"
	}
	return ""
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

// lose takes notices, and answers as if it had not.
func (h *hub) lose(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loses = on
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
	for _, taken := range h.got {
		n := taken.GetNotice()
		if strings.Contains(n.GetTitle()+n.GetBody(), name) {
			out = append(out, n.GetTitle()+": "+n.GetBody())
		}
	}
	return out
}

// noticesWork says that the app sees nothing wrong with its notices.
func (p person) noticesWork() bool {
	p.Helper()
	return must[*connect.Response[activityv1.GetNoticesResponse]](p)(p.activity.GetNotices(p.Context(), connect.NewRequest(&activityv1.GetNoticesRequest{}))).Msg.GetNotices().GetUnavailableReason() == ""
}

// An ended rental is told once, also when the first try finds nobody, the
// answer to the next one is lost, and the app starts again in between.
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
	told.lose(true)
	told.refuse(false)
	p.until("the notice", 90*time.Second, func() bool { return len(told.about("Test runner")) > 0 })
	p.manager.kill()
	p.startManager()
	told.lose(false)
	time.Sleep(65 * time.Second) // Compute Manager looks once a minute.
	p.until("the answer to arrive", 60*time.Second, p.noticesWork)
	if all := told.about("Test runner"); len(all) != 1 || !strings.Contains(all[0], "has ended") {
		p.Errorf("one rental ended, and the person was told %q", all)
	}
	p.agree()
}
