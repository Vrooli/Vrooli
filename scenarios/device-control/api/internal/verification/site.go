package verification

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

// Bound grant reads independently from jobs. Only an exact configured origin
// can occupy a map entry. One slow site cannot take both worker slots or
// create a queue of pending connections. Limits apply across buyer proofs.
const (
	maxSiteReadsPerMinute = 16
	// Leave headroom for fresh authorization checks on held orders even if
	// callers exhaust their free eligibility probes.
	maxSiteProbesPerMinute = 12
)

type siteRead struct {
	at    time.Time
	probe bool
}

type siteWindow struct {
	active bool
	reads  []siteRead
}

type siteAdmission struct {
	limit   int
	mu      sync.Mutex
	origins map[string]siteWindow
	active  int
}

func (a *siteAdmission) acquire(host string, now time.Time, probe bool) func() {
	a.mu.Lock()
	defer a.mu.Unlock()
	w := a.origins[host]
	if w.active || a.active >= a.limit {
		return nil
	}
	for len(w.reads) > 0 && !w.reads[0].at.After(now.Add(-time.Minute)) {
		w.reads = w.reads[1:]
	}
	if len(w.reads) >= maxSiteReadsPerMinute {
		return nil
	}
	if probe {
		count := 0
		for _, r := range w.reads {
			if r.probe {
				count++
			}
		}
		if count >= maxSiteProbesPerMinute {
			return nil
		}
	}
	w.reads = append(w.reads, siteRead{now, probe})
	w.active = true
	a.active++
	a.origins[host] = w
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		w.active = false
		a.origins[host] = w
		a.active--
	}
}

type authorizedSite struct {
	broker  *broker
	grant   contract.SiteGrant
	release func()
}

func (s *authorizedSite) close() {
	s.broker.client.CloseIdleConnections()
	s.release()
}

// The grant, page and every permitted asset share one pinned TLS transport.
// The website receives only an anonymous GET of its public grant file.
// Never carry the commerce bearer, a buyer credential or browser cookies.
func (s service) authorizeSite(ctx context.Context, db *sql.DB, input contract.Input, binding string, probe bool) (*authorizedSite, contract.Preflight) {
	denied := func(reason string) (*authorizedSite, contract.Preflight) {
		return nil, contract.Preflight{Status: "denied", Reason: reason}
	}
	unavailable := func(reason string) (*authorizedSite, contract.Preflight) {
		if s.policy.slots(time.Now()) == 0 {
			reason = "worker_unavailable"
		}
		return nil, contract.Preflight{Status: contract.Unavailable, Reason: reason}
	}
	if s.policy.slots(time.Now()) == 0 {
		return unavailable("worker_unavailable")
	}
	if !s.approved(input) {
		return denied("target_not_approved")
	}
	switch s.capacity(ctx, db).Status {
	case contract.Busy:
		return nil, contract.Preflight{Status: contract.Busy, Reason: "capacity_busy"}
	case contract.Ready:
	default:
		return unavailable("worker_unavailable")
	}
	target, err := url.Parse(input.URL)
	if err != nil || target.Scheme != "https" {
		return denied("request_blocked")
	}
	release := s.admission.acquire(target.Host, time.Now(), probe)
	if release == nil {
		return nil, contract.Preflight{Status: contract.Busy, Reason: "origin_busy"}
	}
	deadline := time.Now().Add(10 * time.Second)
	if !s.policy.cutoff.IsZero() && s.policy.cutoff.Before(deadline) {
		deadline = s.policy.cutoff
	}
	ctx, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	b, err := s.connect(ctx, input)
	if err != nil {
		release()
		if errors.Is(err, contract.ErrPrivate) {
			return denied("request_blocked")
		}
		return unavailable("website_unreachable")
	}
	site := &authorizedSite{broker: b, release: release}
	retain := false
	defer func() {
		if !retain {
			site.close()
		}
	}()
	path := (contract.SiteGrant{Binding: binding}).Path()
	if path == "" || b.target.Host != target.Host {
		return denied("request_blocked")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+target.Host+path, nil)
	if err != nil {
		return denied("request_blocked")
	}
	req.Header.Set("User-Agent", "Device-Control-Verification/1.0")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	res, err := b.client.Do(req)
	if err != nil {
		return unavailable("website_unreachable")
	}
	defer res.Body.Close()
	media, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK || err != nil || len(res.Header.Values("Content-Type")) != 1 || media != "application/json" || res.ContentLength > contract.MaxSiteGrant {
		return denied("site_grant_required")
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, contract.MaxSiteGrant+1))
	if err != nil {
		return unavailable("website_unreachable")
	}
	site.grant, err = contract.ParseSiteGrant(body, binding, input, time.Now().UTC())
	if err != nil {
		return denied("site_grant_required")
	}
	if s.policy.slots(time.Now()) == 0 {
		return unavailable("worker_unavailable")
	}
	retain = true
	return site, contract.Preflight{Status: contract.Ready, Reason: "site_authorized"}
}

func refuseSite(w http.ResponseWriter, status contract.Preflight) {
	switch status.Status {
	case contract.Busy:
		w.Header().Set("Retry-After", "5")
		refuse(w, 429, status.Reason, "Retry the same request when the website and worker have capacity.")
	case contract.Unavailable:
		refuse(w, 503, status.Reason, "Website authorization is temporarily unavailable.")
	default:
		refuse(w, 403, status.Reason, "This website has not authorized the requested check.")
	}
}
