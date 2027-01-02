package channelmanager

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	core "channel-manager/internal/channelmanager"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

func platformID(name string) string {
	if name == "Website" {
		return "site"
	}
	return strings.ToLower(name)
}
func (h *api) readCampaign(ctx context.Context) (core.Workspace, workspaceDocument, error) {
	ws, err := h.store.LoadWorkspace(ctx)
	var doc workspaceDocument
	if err != nil || ws.Revision <= 0 || json.Unmarshal(ws.State, &doc) != nil || !doc.complete() {
		return ws, doc, errors.New("save the campaign first")
	}
	return ws, doc, nil
}

// Patch only owner projections. UseNumber avoids changing unrelated IDs and
// evidence in the opaque editable workspace.
func patchCampaign(ws *core.Workspace, collection string, index int, patch map[string]any) error {
	var value map[string]any
	dec := json.NewDecoder(bytes.NewReader(ws.State))
	dec.UseNumber()
	if dec.Decode(&value) != nil {
		return core.ErrWorkspaceConflict
	}
	campaign, _ := value["s"].(map[string]any)
	values, _ := campaign[collection].([]any)
	if index < 0 || index >= len(values) {
		return core.ErrWorkspaceConflict
	}
	record, ok := values[index].(map[string]any)
	if !ok {
		return core.ErrWorkspaceConflict
	}
	for k, v := range patch {
		if v == nil {
			delete(record, k)
		} else {
			record[k] = v
		}
	}
	if campaign["workspaceId"] == nil {
		campaign["workspaceId"] = "workspace-" + rand.Text()
	}
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > maxWorkspaceBytes {
		return errors.New("workspace exceeds storage limit")
	}
	ws.State = raw
	return nil
}

func (h *api) ActivateIdentity(ctx context.Context, req *connect.Request[pb.ActivateIdentityRequest]) (*connect.Response[pb.GetEligibilityResponse], error) {
	actor, err := owner(ctx)
	if err != nil {
		return nil, err
	}
	m := req.Msg
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	i := s.Identities[m.IdentityId]
	if i == nil {
		return nil, gateError(errors.New("choose a managed account"))
	}
	expires, err := time.Parse(time.RFC3339Nano, m.ExpiresAt)
	if err != nil && !m.Disconnect {
		return nil, gateError(errors.New("select an expiry with UTC offset"))
	}
	binding := core.IdentityBinding{Destination: m.Destination, ProfileID: m.WorkspaceProfileId, ProofRef: m.ProofRef, Actor: actor, ExpiresAt: expires, Disconnected: m.Disconnect}
	ws, err := h.bindWorkspace(ctx, i, &binding)
	if err != nil {
		return nil, err
	}
	if err := s.BindManual(i.ID, m.ExpectedRevision, m.Lanes, binding); err != nil {
		return nil, gateError(err)
	}
	if err := h.store.Commit(ctx, s, ws); err != nil {
		return nil, commitError(err)
	}
	lane := "disconnected"
	if len(m.Lanes) > 0 {
		lane = m.Lanes[0]
	}
	return h.GetEligibility(ctx, connect.NewRequest(&pb.GetEligibilityRequest{IdentityId: i.ID, Lane: lane}))
}

func (h *api) bindWorkspace(ctx context.Context, i *core.Identity, binding *core.IdentityBinding) (*core.Workspace, error) {
	if binding.Disconnected || binding.ProfileID == "" {
		return nil, nil
	}
	current, doc, err := h.readCampaign(ctx)
	if err != nil {
		return nil, gateError(err)
	}
	index, err := doc.publisherIndex(binding)
	if err != nil {
		return nil, gateError(err)
	}
	a := doc.S.Accounts[index]
	if !samePublisher(a, i) || a.IdentityID != "" && a.IdentityID != i.ID {
		return nil, gateError(errors.New("the platform and handle must match the selected account"))
	}
	if err := patchCampaign(&current, "accounts", index, map[string]any{"profileId": binding.ProfileID, "identityId": i.ID}); err != nil {
		return nil, gateError(err)
	}
	binding.Zone = doc.Prefs.Zone
	if err := doc.applyCadence(binding); err != nil {
		return nil, gateError(err)
	}
	return &current, nil
}

func (doc workspaceDocument) publisherIndex(binding *core.IdentityBinding) (int, error) {
	var err error
	index := slices.IndexFunc(doc.S.Accounts, func(a workspaceAccount) bool { return a.ProfileID == binding.ProfileID })
	if n, ok := strings.CutPrefix(binding.ProfileID, "new:"); ok {
		index, err = strconv.Atoi(n)
		if err != nil || index < 0 || index >= len(doc.S.Accounts) || doc.S.Accounts[index].ProfileID != "" {
			return -1, core.ErrWorkspaceConflict
		}
		binding.ProfileID = "profile-" + rand.Text()
	}
	if index < 0 {
		return -1, errors.New("profile not found")
	}
	return index, nil
}
func (a workspaceAccount) boundTo(i *core.Identity) bool {
	return samePublisher(a, i) && i.Binding != nil && i.Binding.ProfileID != "" && i.Binding.ProfileID == a.ProfileID && a.IdentityID == i.ID
}

func samePublisher(a workspaceAccount, i *core.Identity) bool {
	return i != nil && platformID(a.P) == i.PlatformID && strings.EqualFold(strings.TrimPrefix(a.H, "@"), strings.TrimPrefix(i.Handle, "@"))
}

// A bound profile's pause, retirement and campaign hold also apply to
// Content Desk. A profile marked Ready cannot grant a capability.
func (h *api) checkProfile(ctx context.Context, i *core.Identity) (*core.Workspace, error) {
	if i == nil || i.Binding == nil {
		return nil, errors.New("bind an owned account first")
	}
	if i.Binding.ProfileID == "" {
		return nil, nil
	}
	ws, doc, err := h.readCampaign(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range doc.S.Accounts {
		if a.boundTo(i) {
			if a.Mode != "Ready" || doc.S.Paused {
				return nil, errors.New("resume the associated account and campaign")
			}
			if err := doc.applyCadence(i.Binding); err != nil {
				return nil, err
			}
			return &core.Workspace{Revision: ws.Revision}, nil
		}
	}
	return nil, errors.New("the original publisher is unavailable")
}

func (doc workspaceDocument) applyCadence(b *core.IdentityBinding) error {
	_, gap, err := doc.schedulePreferences()
	if err != nil {
		return err
	}
	// Zone for the identity-day stays bound to the account, regardless of
	// presentation preferences. Minimum spacing follows current workspace policy.
	b.GapMinutes = int(gap / time.Minute)
	return nil
}

func (h *api) PrepareWorkspaceRelease(ctx context.Context, req *connect.Request[pb.WorkspaceReleaseRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	return h.workspaceRelease(ctx, req.Msg, false)
}
func (h *api) AdmitWorkspaceRelease(ctx context.Context, req *connect.Request[pb.WorkspaceReleaseRequest]) (*connect.Response[pb.ReleaseReceipt], error) {
	return h.workspaceRelease(ctx, req.Msg, true)
}

func (h *api) workspaceRelease(ctx context.Context, m *pb.WorkspaceReleaseRequest, commit bool) (*connect.Response[pb.ReleaseReceipt], error) {
	actor, err := owner(ctx)
	if err != nil {
		return nil, err
	}
	s, err := h.readLedger(ctx)
	if err != nil {
		return nil, err
	}
	if commit {
		previous, err := s.LookupRequest(m.IdempotencyKey, requestDigest(m))
		if err != nil {
			return nil, gateError(err)
		}
		if previous != nil {
			return connect.NewResponse(h.receipt(previous, true)), nil
		}
	}
	ws, doc, err := h.readCampaign(ctx)
	if err != nil {
		return nil, gateError(err)
	}
	if ws.Revision != m.WorkspaceRevision {
		return nil, gateError(core.ErrWorkspaceConflict)
	}
	return h.reserveWorkspacePost(ctx, m, s, actor, ws, doc, commit)
}

func (h *api) reserveWorkspacePost(ctx context.Context, m *pb.WorkspaceReleaseRequest, s *core.Service, actor string, ws core.Workspace, doc workspaceDocument, commit bool) (*connect.Response[pb.ReleaseReceipt], error) {
	index, err := doc.draftIndex(m.PostId)
	if err != nil {
		return nil, gateError(err)
	}
	p, err := h.workspacePackage(ctx, doc, index, m, s.Identities[m.IdentityId], actor)
	if err != nil {
		return nil, gateError(err)
	}
	p.Digest = p.WorkspaceDigest()
	p.DecisionID = "workspace-" + p.Digest
	key := m.IdempotencyKey
	if !commit {
		key = "preview-" + p.Digest
	}
	p.RequestDigest = requestDigest(m)
	if commit && m.PackageDigest != p.Digest {
		return nil, gateError(errors.New("the reviewed package changed. Preview it again"))
	}
	r, err := s.Admit(p, key)
	if err != nil {
		return nil, gateError(err)
	}
	out := h.receipt(r, true)
	if !commit {
		out.Id, out.ActionId, out.DecisionId, out.Status, out.NextAction, out.ApprovedAt = "", "", "", "preview", "review", ""
		return connect.NewResponse(out), nil
	}
	if err := patchCampaign(&ws, "posts", index, map[string]any{"st": "Scheduled", "releaseId": r.ID, "scheduledAt": p.ScheduledAt, "link": p.DestinationURL}); err != nil {
		return nil, gateError(err)
	}
	if err := h.store.Commit(ctx, s, &ws); err != nil {
		return nil, commitError(err)
	}
	return connect.NewResponse(out), nil
}

func (doc workspaceDocument) draftIndex(id int64) (int, error) {
	index := slices.IndexFunc(doc.S.Posts, func(p workspacePost) bool { return p.ID == id })
	if index < 0 {
		return -1, errors.New("post not found")
	}
	post := doc.S.Posts[index]
	if post.ReleaseID != "" || !slices.Contains([]string{"Draft", "Review", "Scheduled", "Held", "Canceled"}, post.St) || post.A < 0 || post.A >= len(doc.S.Accounts) {
		return -1, errors.New("review an uncommitted draft")
	}
	return index, nil
}

func (doc workspaceDocument) publishingCampaign(post workspacePost, i *core.Identity) (workspaceCampaign, error) {
	a := doc.S.Accounts[post.A]
	if !a.boundTo(i) {
		return workspaceCampaign{}, errors.New("bind the selected profile to its managed publisher")
	}
	campaign, err := doc.campaign(cmp.Or(post.Campaign, doc.S.Name))
	if err != nil {
		return campaign, err
	}
	if doc.S.Paused || campaign.Broken && campaign.URL == post.Link || a.Mode != "Ready" {
		return campaign, errors.New("resume the account and campaign first")
	}
	return campaign, doc.applyCadence(i.Binding)
}

func (h *api) workspacePackage(ctx context.Context, doc workspaceDocument, index int, m *pb.WorkspaceReleaseRequest, i *core.Identity, actor string) (core.ReleasePackage, error) {
	post := doc.S.Posts[index]
	campaign, err := doc.publishingCampaign(post, i)
	if err != nil {
		return core.ReleasePackage{}, err
	}
	expires, err := time.Parse(time.RFC3339Nano, m.ExpiresAt)
	if err != nil {
		return core.ReleasePackage{}, errors.New("select a handoff expiry")
	}
	p := core.ReleasePackage{Origin: "workspace", DraftID: fmt.Sprintf("%s/post/%d", doc.S.WorkspaceID, post.ID), Revision: fmt.Sprintf("rev-%d", post.Rev),
		WorkspaceCampaign: campaign.Name, CampaignURL: campaign.URL, OriginalURL: post.Link, WorkspacePostID: post.ID, WorkspaceRevision: m.WorkspaceRevision, IdentityID: i.ID, IdentityRevision: i.Binding.Revision, Destination: i.Binding.Destination, PlatformID: i.PlatformID,
		Title: post.Name, Body: post.Copy, DestinationURL: post.Link, Disclosure: post.Disclosure, DisclosureVisible: post.Disclosure != "", Format: post.formatKind(),
		Actor: actor, ApprovedAt: h.clock.Now().UTC(), Visibility: "public", Route: "manual", Lane: m.Lane, Zone: doc.Prefs.Zone, ScheduledAt: m.ScheduledAt, ExpiresAt: expires}
	if err := h.pinWorkspaceMedia(ctx, post, &p); err != nil {
		return p, err
	}
	err = preparePlacement(&p, campaign.Name)
	return p, err
}

func (post workspacePost) formatKind() string {
	kind := "text"
	if post.Art != 4 {
		kind = "image"
		if post.Art == 2 {
			kind = "video"
		}
	}
	return kind
}

func (h *api) pinWorkspaceMedia(ctx context.Context, post workspacePost, p *core.ReleasePackage) error {
	slot, err := p.Slot()
	if err != nil || slot.Format(postTimeLayout) != post.D+" "+post.T || slot.Second() != 0 || slot.Nanosecond() != 0 {
		return errors.New("choose the saved local time with an explicit UTC offset")
	}
	if post.MediaURL != "" || p.Format != "text" && post.Released == "" {
		return errors.New("select an exact released asset for this media")
	}
	if post.Released != "" {
		media, err := h.resolveMedia(ctx, post.Released, post.Alt)
		if err != nil {
			return err
		}
		p.Media = []core.Media{media}
	}
	return nil
}

// Generate an opaque key once for the reviewed revision. Incoming tags are
// checked intact so a rejected or older campaign can never be silently reused.
func preparePlacement(p *core.ReleasePackage, campaign string) error {
	raw := p.DestinationURL
	if raw == "" {
		return nil
	}
	u, ok := httpsURL(raw)
	if !ok {
		return errors.New("choose a secure destination")
	}
	if u.RawQuery == "" {
		slug := strings.ToLower(strings.Join(strings.Fields(campaign), "-"))
		if strings.EqualFold(u.Hostname(), "vrooli.com") && strings.TrimRight(u.Path, "/") == "/apps/aquila" {
			slug = "aquila-first-customers"
		}
		sum := sha256.Sum256([]byte(p.WorkspaceDigest()))
		u.RawQuery = "utm_source=" + url.QueryEscape(p.PlatformID) + "&utm_medium=organic_social&utm_campaign=" + url.QueryEscape(slug) + "&utm_content=pl_" + hex.EncodeToString(sum[:16])
		p.DestinationURL = u.String()
	}
	placement, err := core.Placement(p.DestinationURL, p.PlatformID)
	if err != nil {
		return err
	}
	p.Placement = placement
	if strings.Contains(p.Body, raw) {
		p.Body = strings.ReplaceAll(p.Body, raw, p.DestinationURL)
	} else {
		p.Body += "\n\n" + p.DestinationURL
	}
	return nil
}
