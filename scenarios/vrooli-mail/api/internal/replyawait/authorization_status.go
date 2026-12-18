package replyawait

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
)

// AuthorizationStatus reads only the shared authorization's current state.
// The wait was bound to the exact operation and account when it was created.
type AuthorizationStatus interface {
	Active(context.Context, string) bool
}

type managerAuthorizationStatus struct {
	resolve func(context.Context) (string, error)
	client  *http.Client
}

func NewManagerAuthorizationStatus() AuthorizationStatus { return managerAuthorizationStatus{} }

func (s managerAuthorizationStatus) Active(ctx context.Context, id string) bool {
	parsed, err := uuid.Parse(id)
	if err != nil || parsed.String() != id {
		return false
	}
	ctx = provenance.WithoutCallerIdentity(ctx)
	resolve := s.resolve
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return false
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Port() == "" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	if host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return false
	}
	client := s.client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: nil}}
		defer client.CloseIdleConnections()
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+"/api/v1/authorizations/"+id+"/status", nil)
	if err != nil {
		return false
	}
	resp, err := copyClient.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var result struct {
		AuthorizationID string `json:"authorization_id"`
		State           string `json:"state"`
	}
	if err = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&result); err != nil {
		return false
	}
	return result.AuthorizationID == id && result.State == "approved"
}
