package shops

import (
	"context"
	"crypto/sha256"
	"deployment-manager/internal/releasefiles"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	repocontract "github.com/vrooli/repo-contract-go"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	list "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	catalog "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	domain "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain/domainconnect"
)

// The owner independently validates the person's session and publish scope.
// The profile may select a named target, never the address receiving a session.
func signed[T any](ctx context.Context, m *T) *connect.Request[T] {
	r := connect.NewRequest(m)
	if bearer, _ := ctx.Value(ownerSession{}).(string); bearer != "" {
		r.Header().Set("Authorization", bearer)
	}
	return r
}

func (a Destination) library(ctx context.Context, c destinationConfig, q ramp.ShopRequest) (string, string, error) {
	if q.Action == "observe" {
		return a.observeLibrary(ctx, c, q)
	}
	base, err := a.Resolve(ctx, "scenario-to-desktop")
	u, parseErr := url.Parse(base)
	if err != nil || parseErr != nil || !localDesktopURL(u) {
		return refused("Connect the local desktop release service.")
	}
	client := domainconnect.NewAppReleaseServiceClient(a.client, base)
	switch q.Action {
	case "pack", "check", "put":
		return a.planPackage(ctx, c, q, client)
	case "status", "open", "withdraw", "restore", "halt":
		return a.planList(ctx, c, q, client)
	}
	return refused("Choose a library action.")
}

func (a Destination) planPackage(ctx context.Context, c destinationConfig, q ramp.ShopRequest, client domainconnect.AppReleaseServiceClient) (string, string, error) {
	r, err := client.PlanApp(ctx, signed(ctx, &domain.PlanAppRequest{Target: c.Target, StageDir: c.Stage}))
	if err != nil {
		return refused("Package and start this app, then check the desktop release target.")
	}
	p := r.Msg
	if p.GetPlan().GetBlocked() != "" || p.AppId != q.App || p.Release != c.Version+"-"+c.SHA[:12] || p.Address != offers.FileURL(c.Site, q.App, c.SHA) {
		return refused("The package, target or start check does not match this app.")
	}
	if !hexDigest.MatchString(c.AppPlan) || p.GetPlan().GetDigest() != c.AppPlan {
		return refused("Review the current package plan and save its digest in this profile.")
	}
	if q.Action != "put" {
		return "ready", "The desktop owner verified the package and its start check.", nil
	}

	return a.sendPackage(ctx, c, q, client, p)
}

func (a Destination) sendPackage(ctx context.Context, c destinationConfig, q ramp.ShopRequest, client domainconnect.AppReleaseServiceClient, p *domain.PlanAppResponse) (string, string, error) {
	sent, err := client.PublishApp(ctx, signed(ctx, &domain.PublishAppRequest{Target: c.Target, StageDir: c.Stage, PlanDigest: c.AppPlan}))
	if err != nil {
		return ownerFailure(err)
	}
	if sent.Msg.AppId != q.App || sent.Msg.Release != p.Release || sent.Msg.Address != p.Address {
		return "", "", errors.New("package receipt mismatch")
	}
	return "ready_to_send", "Signed package uploaded. Review the app list before opening.", nil
}

func (a Destination) planList(ctx context.Context, c destinationConfig, q ramp.ShopRequest, client domainconnect.AppReleaseServiceClient) (string, string, error) {
	r, err := client.PlanAppList(ctx, signed(ctx, &domain.PlanAppListRequest{Target: c.Target}))
	if err != nil {
		return refused("Check the desktop owner’s library target.")
	}
	p := r.Msg
	if q.Action == "status" {
		return "waiting", strings.Join(p.GetPlan().GetSentences(), " ") + " Review plan " + p.GetPlan().GetDigest(), nil
	}
	if q.Action == "halt" {
		return refused("The library has no pause control. Mark the app withdrawn and review the revised list.")
	}
	if !p.Changed || p.GetPlan().GetBlocked() != "" || !hexDigest.MatchString(c.ListPlan) || c.ListPlan != p.GetPlan().GetDigest() {
		return refused("Review and save the current signed-list plan before publishing.")
	}
	// A reviewed batch is still not permission to change other apps through
	// this shop.
	if !singleChange(p, q.App, c, q.Action == "withdraw") {
		return refused("Prepare a list change for this app alone at the library owner.")
	}

	return a.sendList(ctx, c, client)
}

func (a Destination) sendList(ctx context.Context, c destinationConfig, client domainconnect.AppReleaseServiceClient) (string, string, error) {
	sent, err := client.PublishAppList(ctx, signed(ctx, &domain.PublishAppListRequest{Target: c.Target, PlanDigest: c.ListPlan}))
	if err != nil {
		return ownerFailure(err)
	}
	if sent.Msg.Sequence == 0 {
		return "", "", errors.New("missing list sequence")
	}
	if err := a.Ledger.RecordList(ctx, c.Site, sent.Msg.Sequence); err != nil {
		return "", "", err
	}
	return "waiting", fmt.Sprintf("Signed list %d submitted. Check the public copy.", sent.Msg.Sequence), nil
}

func ownerFailure(err error) (string, string, error) {
	switch connect.CodeOf(err) {
	case connect.CodeUnauthenticated, connect.CodePermissionDenied:
		return refused("Sign in as a person who can publish desktop packages.")
	case connect.CodeAborted:
		return refused("The plan changed. Review it again.")
	}
	return "", "", err
}

func singleChange(p *domain.PlanAppListResponse, app string, c destinationConfig, remove bool) bool {
	change := p.GetSingleChange()
	if change == nil || change.AppId != app || change.Withdrawn != remove {
		return false
	}
	for _, pkg := range change.Packages {
		if pkg.Sha256 == c.SHA && pkg.Version == c.Version && pkg.EntryUrl == offers.EntryURL(c.Site, app, c.SHA) {
			return true
		}
	}
	return false
}

func (a Destination) observeLibrary(ctx context.Context, c destinationConfig, q ramp.ShopRequest) (string, string, error) {
	client := a.public
	if a.trust == nil {
		root, err := repocontract.ResolveRepoRoot()
		if err != nil {
			return "", "", err
		}
		a.trust, err = releasefiles.Read(root, filepath.Join(root, "install", "vrooli-release.pub"))
		if err != nil {
			return refused("Install the release verification key.")
		}
	}
	r, err := catalog.NewAppListServiceClient(client, c.Site).GetAppList(ctx, connect.NewRequest(&list.GetAppListRequest{}))
	if err != nil {
		return "", "", err
	}
	verified, err := offers.Verify(r.Msg.Signed, a.trust)
	if err != nil {
		return refused("The public library signature did not verify.")
	}
	if err := a.Ledger.RecordList(ctx, c.Site, verified.Sequence); err != nil {
		return "", "", err
	}

	return a.findPackage(ctx, c, q, verified)
}

func (a Destination) findPackage(ctx context.Context, c destinationConfig, q ramp.ShopRequest, verified *list.AppList) (string, string, error) {
	for _, removed := range verified.Withdrawn {
		if removed.Id == q.App {
			return "closed", "The signed library confirms the withdrawal.", nil
		}
	}
	for _, app := range verified.Apps {
		if app.Id != q.App {
			continue
		}
		for _, pkg := range app.Packages {
			if pkg.Version != c.Version || pkg.Sha256 != c.SHA || pkg.EntryUrl != offers.EntryURL(c.Site, q.App, c.SHA) {
				continue
			}

			return a.verifyDownload(ctx, c, q, pkg, verified.Sequence)
		}
	}
	return "not_sure", "This version is missing from the public library.", nil
}

func (a Destination) verifyDownload(ctx context.Context, c destinationConfig, q ramp.ShopRequest, pkg *list.AppPackage, sequence uint64) (string, string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", offers.FileURL(c.Site, q.App, c.SHA), nil)
	if err != nil {
		return "", "", err
	}
	resp, err := a.public.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	h := sha256.New()
	if pkg.DownloadBytes == 0 || pkg.DownloadBytes >= math.MaxInt64 {
		return "not_sure", "Invalid package length.", nil
	}
	size := int64(pkg.DownloadBytes)
	n, err := io.Copy(h, io.LimitReader(resp.Body, size+1))
	if err != nil || resp.StatusCode != 200 || n != size || fmt.Sprintf("%x", h.Sum(nil)) != c.SHA {
		return "not_sure", "The public package differs from its signed entry.", nil
	}
	return "listed", fmt.Sprintf("Signed list %d and the public %s/%s package match. Installation is still unverified.", sequence, pkg.Os, pkg.Arch), nil
}

func localDesktopURL(u *url.URL) bool {
	return u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && (net.ParseIP(u.Hostname()).IsLoopback() || u.Hostname() == "localhost")
}
