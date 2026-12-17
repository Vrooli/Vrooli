package surfaces

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/browserbase"
	"github.com/vrooli/api-core/discovery"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	browser "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// A human first shares a single key with this computer in Web Console.
// Selecting its project and cap here is separate from authorizing one charge.
type browserbaseSettings struct {
	db           Database
	resolve      func(context.Context, string) (browserbase.Grant, error)
	authority    func() (*credentialauthority.Authority, error)
	integrations func(context.Context) string
	transport    http.RoundTripper
	deployment   *browser.Browserbase
	deployed     bool
	incarnation  string
	changes      sync.Mutex
}

func newBrowserbaseSettings(db Database) *browserbaseSettings {
	d, configured := browser.DeploymentBrowserbase()
	resolver := browserbase.LocalResolver()
	return &browserbaseSettings{db: db, resolve: resolver.Resolve, authority: credentialauthority.Default, integrations: webConsoleIntegrations, deployment: d, deployed: configured, incarnation: uuid.NewString()}
}

func (s *browserbaseSettings) key(grant browserbase.Grant) (string, error) {
	ref, err := grant.Reference()
	if err != nil {
		return "", err
	}
	id, err := credentialauthority.ParseIdentity(ref)
	if err != nil {
		return "", err
	}
	store, err := s.authority()
	if err != nil {
		return "", err
	}
	store.Recheck()
	key, _, err := store.ReadActiveExpected(id, "api-key", grant.Version)
	return key, err
}

type browserbaseProject struct {
	ConnectionID string `json:"connection_id,omitempty"`
	ProjectID    string `json:"project_id,omitempty"`
	MaxSeconds   int    `json:"max_seconds,omitempty"`
}

type browserbaseView struct {
	browserbaseProject
	Deployment   bool   `json:"deployment"`
	Ready        bool   `json:"ready"`
	Paused       bool   `json:"paused,omitempty"`
	ApprovalID   string `json:"approval_id,omitempty"`
	Integrations string `json:"integrations_url,omitempty"`
}

type browserbaseProfile struct {
	browserbaseProject
	grantDigest, generation string
	paused                  bool
}

// Each new approval is scoped to this server incarnation and the exact
// connection grant. The UI cannot select another owner or key version.
func (s *browserbaseSettings) approval(p browserbaseProfile) string {
	if p.generation == "" && !s.deployed {
		return ""
	}
	sum := sha256.Sum256([]byte(s.incarnation + ":" + p.generation))
	return hex.EncodeToString(sum[:16])
}

func (s *browserbaseSettings) profile(ctx context.Context, owner string) (browserbaseProfile, error) {
	var p browserbaseProfile
	if s == nil || !operator.IsLocalOwner(owner) || s.db == nil {
		return p, errUnsupported
	}
	err := s.db.QueryRowContext(ctx, "SELECT connection_id, project_id, max_seconds, grant_digest, generation, paused FROM surface_browserbase WHERE owner_key=?", owner).Scan(&p.ConnectionID, &p.ProjectID, &p.MaxSeconds, &p.grantDigest, &p.generation, &p.paused)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return p, err
	}
	if s.deployed {
		if p.ConnectionID != "" {
			p = browserbaseProfile{}
		}
		if s.deployment != nil {
			p.MaxSeconds = s.deployment.MaxSeconds()
		}
	} else if p.ConnectionID == "" {
		p = browserbaseProfile{}
	}
	return p, nil
}

func grantDigest(g browserbase.Grant) string {
	sum := sha256.Sum256([]byte(g.OwnerDigest + "\x00" + g.ID + "\x00" + g.Version + "\x00" + g.ConnectionID))
	return hex.EncodeToString(sum[:])
}

func (s *browserbaseSettings) authorized(ctx context.Context, p browserbaseProfile) bool {
	if p.paused {
		return false
	}
	if s.deployed {
		return s.deployment != nil
	}
	if p.ConnectionID == "" || p.grantDigest == "" {
		return false
	}
	g, err := s.resolve(ctx, p.ConnectionID)
	return err == nil && g.ConnectionID == p.ConnectionID && grantDigest(g) == p.grantDigest
}

// Inventory checks only local metadata. Never read the key or contact the
// provider while Settings, discovery or an ordinary isolated browser loads.
func (s *browserbaseSettings) view(ctx context.Context, owner string) *browserbaseView {
	if !localBrowserOperator(ctx, owner) {
		return nil
	}
	p, err := s.profile(ctx, owner)
	if err != nil {
		return nil
	}
	return &browserbaseView{browserbaseProject: p.browserbaseProject, Deployment: s.deployed, Ready: s.authorized(ctx, p), Paused: p.paused, ApprovalID: s.approval(p)}
}

func (s *service) browserbaseSetup(_ http.ResponseWriter, q request) (any, error) {
	view := s.cloud.view(q.Context(), q.owner)
	if view == nil {
		return nil, errUnsupported
	}
	if !view.Deployment && s.cloud.integrations != nil {
		view.Integrations = s.cloud.integrations(q.Context())
	}
	return view, nil
}

func webConsoleIntegrations(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	port, err := discovery.DefaultResolver().ResolveScenarioPort(ctx, "web-console", discovery.UIPortKey)
	if err != nil {
		return ""
	}
	return discovery.BrowserURLForHost("", "web-console", port) + "/settings/integrations?setup=browserbase"
}

func localBrowserOperator(ctx context.Context, owner string) bool {
	return operator.IsLocalOwner(owner) && operator.Local(ctx)
}

func (s *browserbaseSettings) client(ctx context.Context, p browserbaseProfile) (*browser.Browserbase, string, error) {
	if s.deployed {
		if s.deployment == nil {
			return nil, "", browserbase.ErrUnavailable
		}
		return s.deployment, "", nil
	}
	project, err := uuid.Parse(p.ProjectID)
	if err != nil || project == uuid.Nil || project.String() != p.ProjectID || p.MaxSeconds < 60 || p.MaxSeconds > 3600 || !(browserbase.Request{ConnectionID: p.ConnectionID}).Valid() {
		return nil, "", errInvalid
	}
	grant, err := s.resolve(ctx, p.ConnectionID)
	if err != nil || grant.ConnectionID != p.ConnectionID || (p.grantDigest != "" && grantDigest(grant) != p.grantDigest) {
		return nil, "", browserbase.ErrUnavailable
	}
	key, err := s.key(grant)
	if err != nil {
		return nil, "", browserbase.ErrUnavailable
	}
	client := browser.NewBrowserbase(p.ProjectID, key, p.MaxSeconds, s.transport)
	if client == nil {
		return nil, "", browserbase.ErrUnavailable
	}
	return client, grantDigest(grant), nil
}

type browserbaseUpdate struct {
	browserbaseProject
	ApprovalID string `json:"approval_id,omitempty"`
}

func (s *service) testBrowserbase(_ http.ResponseWriter, q request) (any, error) {
	var update browserbaseUpdate
	if q.token != "" || decode(q, &update) != nil {
		return nil, errInvalid
	}
	return s.changeBrowserbase(q, update, false)
}

func (s *service) disconnectBrowserbase(_ http.ResponseWriter, q request) (any, error) {
	var in struct {
		ApprovalID string `json:"approval_id"`
	}
	if q.token != "" || decode(q, &in) != nil || in.ApprovalID == "" {
		return nil, errInvalid
	}
	return s.changeBrowserbase(q, browserbaseUpdate{ApprovalID: in.ApprovalID}, true)
}

func (s *service) changeBrowserbase(q request, in browserbaseUpdate, disconnect bool) (any, error) {
	c := s.cloud
	if c == nil || !localBrowserOperator(q.Context(), q.owner) || s.browsers == nil {
		return nil, errUnsupported
	}
	ctx := q.Context()
	old, err := c.profile(ctx, q.owner)
	if err != nil {
		return nil, err
	}
	if c.approval(old) != in.ApprovalID || (c.deployed && in.browserbaseProject != (browserbaseProject{})) {
		return nil, errInvalid
	}
	next := browserbaseProfile{browserbaseProject: in.browserbaseProject, generation: uuid.NewString(), paused: disconnect}
	if !disconnect {
		client, pin, err := c.client(ctx, next)
		if err != nil {
			return nil, err
		}
		next.grantDigest = pin
		if client.Test(ctx) != nil || !c.authorized(ctx, next) {
			return nil, browserbase.ErrUnavailable
		}
	}
	changed, err := c.commit(ctx, q.owner, old, next)
	if err != nil {
		return nil, err
	}
	if changed && in.ApprovalID != "" {
		if err := s.browsers.DisconnectBrowserbase(ctx, q.owner, in.ApprovalID); err != nil {
			return nil, err
		}
	}
	return c.view(ctx, q.owner), nil
}

// Compare the reviewed generation again under a short write lock. Disconnect
// must never wait for a provider request or lose to a late project check.
func (c *browserbaseSettings) commit(ctx context.Context, owner string, old, next browserbaseProfile) (bool, error) {
	c.changes.Lock()
	defer c.changes.Unlock()
	active, err := c.profile(ctx, owner)
	if err != nil {
		return false, err
	}
	if active != old {
		return false, errInvalid
	}
	if !old.paused && !next.paused && (c.deployed || (old.grantDigest == next.grantDigest && old.browserbaseProject == next.browserbaseProject)) {
		return false, nil
	}
	if next.paused && !c.deployed {
		_, err = c.db.ExecContext(ctx, "DELETE FROM surface_browserbase WHERE owner_key=?", owner)
	} else {
		_, err = c.db.ExecContext(ctx, `INSERT OR REPLACE INTO surface_browserbase
   (owner_key,connection_id,project_id,max_seconds,grant_digest,generation,paused)
   VALUES (?,?,?,?,?,?,?)`, owner, next.ConnectionID, next.ProjectID, next.MaxSeconds, next.grantDigest, next.generation, next.paused)
	}
	return err == nil, err
}

func (s *service) startBrowserbase(q request, name, key string, consent *browser.HostedConsent) (browser.Target, error) {
	if consent == nil || !consent.Approved || consent.ApprovalID == "" || key == "" || !localBrowserOperator(q.Context(), q.owner) {
		return browser.Target{}, errInvalid
	}
	c := s.cloud
	p, err := c.profile(q.Context(), q.owner)
	if err != nil || p.paused || consent.MaxSeconds != p.MaxSeconds || c.approval(p) != consent.ApprovalID {
		return browser.Target{}, errInvalid
	}
	client, _, err := c.client(q.Context(), p)
	if err != nil {
		return browser.Target{}, err
	}
	owner := q.owner
	current := func(ctx context.Context) bool {
		active, err := c.profile(ctx, owner)
		return err == nil && active == p && c.authorized(ctx, active)
	}
	return s.browsers.CreateBrowserbase(q.Context(), owner, name, key, client, *consent, current)
}
