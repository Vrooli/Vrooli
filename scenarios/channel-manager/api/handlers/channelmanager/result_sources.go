package channelmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	core "channel-manager/internal/channelmanager"
	"channel-manager/internal/operator"
	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	offers "github.com/vrooli/vrooli/packages/proto/gen/go/offer-desk/v1/offers"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/offer-desk/v1/offers/offers_v1connect"
)

// The site owns payment evidence. Offer Desk owns the catalog. Neither
// report writes to the operator's ledger or accepts a caller-selected origin.
func (h *api) resultSource(w http.ResponseWriter, r *http.Request, source string) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	if !apihttp.SameOriginOrNonBrowser(r) || !operator.Verified(r.Context()) || database.IsTestMode(r.Context()) {
		fail(403, "An authenticated operator session is required to read connected reports.")
		return
	}
	if r.Method == http.MethodPost && (r.ContentLength != 0 || r.URL.Query().Get("snapshot") != "") {
		fail(400, "Check sales accepts published links only from the workspace.")
		return
	}
	if source == "site" && r.Method == http.MethodGet && r.URL.Query().Get("snapshot") != "" {
		c, err := h.store.Comparison(r.Context(), r.URL.Query().Get("snapshot"))
		if err != nil {
			fail(404, "The saved comparison is unavailable.")
			return
		}
		writeJSON(w, 200, map[string]any{"comparison": c, "historical": true, "nextChecks": c.NextChecks()})
		return
	}
	name, slug := "Site analytics", "landing-page-business-suite"
	if source == "offers" {
		name, slug = "Offer Desk", "offer-desk"
	} else if source != "site" && source != "legacy" {
		fail(400, "Unknown evidence source.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	ws, err := h.store.LoadWorkspace(ctx)
	var doc reportWorkspace
	if err != nil || json.Unmarshal(ws.State, &doc) != nil {
		fail(503, "Save the current campaign before checking evidence.")
		return
	}
	if !doc.Prefs.Apps[name] {
		fail(409, "Enable "+name+" under Settings → Integrations.")
		return
	}
	h.readConnectedReport(ctx, w, source, name, slug, doc, r.Method == http.MethodPost)
}

type reportWorkspace struct {
	S struct {
		Name     string
		Accounts []workspaceAccount
		Posts    []workspacePost
	}
	Prefs struct{ Apps map[string]bool }
}

func (h *api) readConnectedReport(ctx context.Context, w http.ResponseWriter, source, name, slug string, doc reportWorkspace, save bool) {
	fail := func(code int, msg string) { writeJSON(w, code, map[string]string{"error": msg}) }
	base, err := discovery.ResolveScenarioURLDefault(ctx, slug)
	if err != nil || !reportOrigin(base) {
		fail(503, "Check the "+name+" connection in Settings.")
		return
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	if source == "offers" {
		list, err := activeOffers(ctx, client, base)
		if err != nil {
			fail(502, "Offer Desk could not return the active catalog.")
			return
		}
		writeJSON(w, 200, map[string]any{"offers": list})
		return
	}
	provider, err := authority.Default()
	if err != nil {
		fail(503, "The metrics reader is unavailable.")
		return
	}
	token, err := provider.Require(authority.Identity("vrooli/landing-page-business-suite"), "metrics-reader-token")
	if err != nil || strings.TrimSpace(token) == "" {
		fail(503, "Configure the Landing Page Business Suite metrics reader.")
		return
	}
	now := h.clock.Now().UTC()
	if source == "site" {
		releases, err := h.store.PublishedPlacements(ctx)
		if err != nil {
			fail(503, "Could not read publication receipts.")
			return
		}
		comparison, err := core.SelectPublished(releases, now)
		if err != nil {
			fail(409, "Check the publication links, dates and distinct placement keys.")
			return
		}
		if len(comparison.Query.Links) > 0 {
			comparison.Report, err = fetchPlacementReport(ctx, client, base, strings.TrimSpace(token), comparison.Query, now)
			if err != nil {
				fail(502, "Could not verify current placement results. Earlier comparisons remain available.")
				return
			}
			if save {
				comparison, err = h.store.SaveComparison(ctx, comparison, now)
				if err != nil {
					fail(409, "Could not save a consistent site comparison.")
					return
				}
			}
			writeJSON(w, 200, map[string]any{"campaign": doc.S.Name, "comparison": comparison, "nextChecks": comparison.NextChecks()})
			return
		}
	}
	report, err := fetchSiteReport(ctx, client, base, strings.TrimSpace(token), doc.S.Name, now)
	if err != nil {
		fail(502, "Could not confirm site results. Check the metrics reader and website report.")
		return
	}
	writeJSON(w, 200, map[string]any{"through": report.Through, "campaign": doc.S.Name, "days": report.matched(doc.S.Posts, doc.S.Accounts, doc.S.Name)})
}

func reportOrigin(base string) bool {
	u, err := url.Parse(base)
	if err != nil || !bareReportOrigin(u) {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback()) || u.Scheme == "https" && u.Host == "vrooli.com"
}

func bareReportOrigin(u *url.URL) bool {
	return u.Hostname() != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.RawPath == "" && (u.Path == "" || u.Path == "/")
}

type siteReport struct {
	Through  time.Time
	Campaign string
	Days     []struct {
		Day, Source, Medium, Path string
		Visits, Orders            int64
	}
}
type verifiedDay struct {
	Day    string `json:"day"`
	PostID int64  `json:"postId"`
	Visits int64  `json:"visits"`
	Orders int64  `json:"orders"`
}

func fetchSiteReport(ctx context.Context, client *http.Client, base, token, name string, now time.Time) (siteReport, error) {
	var report siteReport
	campaign := strings.ReplaceAll(strings.ToLower(name), " ", "-")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/api/v1/metrics/channel-results?campaign="+url.QueryEscape(campaign), nil)
	if err != nil {
		return report, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := client.Do(req)
	if err != nil {
		return report, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if res.StatusCode != 200 || err != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &report) != nil || !report.current(campaign, now) {
		return siteReport{}, errors.New("unavailable site report")
	}
	if err := report.validateDays(); err != nil {
		return siteReport{}, err
	}
	return report, nil
}

func (report siteReport) current(campaign string, now time.Time) bool {
	return report.Campaign == campaign && report.Days != nil && !report.Through.Before(now.Add(-2*time.Minute)) && !report.Through.After(now.Add(2*time.Minute))
}

func (report siteReport) validateDays() error {
	seen := map[[4]string]bool{}
	start := report.Through.UTC().AddDate(0, 0, -6).Format(time.DateOnly)
	for _, d := range report.Days {
		key := [4]string{d.Day, d.Medium, d.Source, d.Path}
		if _, err := time.Parse(time.DateOnly, d.Day); err != nil || seen[key] || d.Day < start || d.Day > report.Through.UTC().Format(time.DateOnly) || d.Visits < 0 || d.Orders < 0 {
			return errors.New("invalid site totals")
		}
		seen[key] = true
	}
	return nil
}

func (s siteReport) matched(posts []workspacePost, accounts []workspaceAccount, campaign string) []verifiedDay {
	eligible := publishedPlacements(posts, accounts, campaign)
	days := []verifiedDay{}
	for _, d := range s.Days {
		p, ok := eligible[[3]string{d.Medium, d.Source, d.Path}]
		published, err := time.Parse(time.DateOnly, p.D)
		if !ok || err != nil || d.Day < published.AddDate(0, 0, -1).Format(time.DateOnly) {
			continue
		}
		days = append(days, verifiedDay{d.Day, p.ID, d.Visits, d.Orders})
	}
	return days
}

func activeOffers(ctx context.Context, client *http.Client, base string) ([]string, error) {
	list, err := catalog.NewCatalogServiceClient(client, base).ListNodes(ctx, connect.NewRequest(&offers.ListNodesRequest{Kind: offers.NodeKind_OFFER, Status: offers.Status_ACTIVE}))
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, n := range list.Msg.Nodes {
		if n.GetKind() == offers.NodeKind_OFFER && n.GetStatus() == offers.Status_ACTIVE && strings.TrimSpace(n.GetName()) != "" {
			names = append(names, n.Name)
		}
	}
	return names, nil
}

func publishedPlacements(posts []workspacePost, accounts []workspaceAccount, campaign string) map[[3]string]workspacePost {
	eligible := map[[3]string]workspacePost{}
	for _, p := range posts {
		if p.St != "Published" || p.A < 0 || p.A >= len(accounts) || p.Campaign != "" && p.Campaign != campaign {
			continue
		}
		path := sitePath(p.Link)
		if path == "" {
			continue
		}
		eligible[[3]string{"cm-" + strconv.FormatInt(p.ID, 10), strings.ToLower(accounts[p.A].P), path}] = p
	}
	return eligible
}

func sitePath(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "https" || u.Host != "vrooli.com" || u.User != nil {
		return ""
	}
	path := u.EscapedPath()
	if path == "" {
		return "/"
	}
	return path
}

func fetchPlacementReport(ctx context.Context, client *http.Client, base, token string, q placement.Query, now time.Time) (placement.Report, error) {
	var result placement.Report
	if _, _, err := q.Range(now); err != nil || !reportOrigin(base) || token == "" {
		return result, placement.ErrInvalid
	}
	payload, err := json.Marshal(q)
	if err != nil || len(payload) > 64<<10 {
		return result, placement.ErrInvalid
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(base, "/")+"/api/v1/metrics/channel-results", bytes.NewReader(payload))
	if err != nil {
		return result, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	safe := *client
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := safe.Do(req)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, (4<<20)+1))
	if err != nil || res.StatusCode != 200 || len(raw) > 4<<20 {
		return result, placement.ErrInvalid
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if dec.Decode(&result) != nil || dec.Decode(new(any)) != io.EOF || result.Check(q, now) != nil {
		return placement.Report{}, placement.ErrInvalid
	}
	return result, nil
}
