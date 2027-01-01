package channelmanager

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

// Decode the fields that govern publication. Presentation preferences and
// editor metadata travel with the original JSON so the UI can evolve separately.
type workspaceDocument struct {
	S struct {
		Name, URL, WorkspaceID string
		Accounts               []workspaceAccount
		Campaigns              []workspaceCampaign
		Posts                  []workspacePost
		Msgs                   []workspaceMessage
		Logs                   [][]string
		Checks                 []struct {
			ID       int64
			Key, Ref string
			Value    json.Number
		}
		Paused, Broken bool
	}
	Prefs *struct {
		DeliverAlerts bool
		Zone          string
		Gap           int
	}
}

type workspaceCampaign struct {
	Name, URL string
	Broken    bool
}

// Campaign switches change the visible projection, never the reviewed
// destination. Refuse a missing or ambiguous archive entry.
func (doc workspaceDocument) campaign(name string) (workspaceCampaign, error) {
	var found workspaceCampaign
	if name == doc.S.Name {
		found = workspaceCampaign{Name: doc.S.Name, URL: doc.S.URL, Broken: doc.S.Broken}
	}
	for _, c := range doc.S.Campaigns {
		if c.Name == name {
			if found.Name != "" {
				return workspaceCampaign{}, errors.New("the reviewed campaign is ambiguous")
			}
			found = c
		}
	}
	if found.Name == "" || found.URL == "" {
		return workspaceCampaign{}, errors.New("the reviewed campaign is missing")
	}
	return found, nil
}

type workspaceAccount struct {
	P, H, Mode, Proof, URL, ProfileID, IdentityID string
	Sample                                        bool
}
type workspacePost struct {
	Campaign, Disclosure, ReleaseID, OutcomeSource, ScheduledAt, PublishedAt string
	ID                                                                       int64
	A, Rev, Art                                                              int
	Name, Copy, D, T, St                                                     string
	Link, MediaURL, Alt, Released                                            string
	Receipt, Permalink, Source                                               string
	External                                                                 bool
}

func (a workspaceAccount) valid() bool {
	if a.Sample || strings.TrimSpace(a.H) == "" || !slices.Contains([]string{"LinkedIn", "X", "Website", "Instagram", "YouTube"}, a.P) {
		return false
	}
	if !slices.Contains([]string{"Setup", "Ready", "Paused", "Flagged", "Retired", "Warming"}, a.Mode) {
		return false
	}
	if a.URL != "" || a.P == "Website" && a.Mode == "Ready" {
		if _, ok := httpsURL(a.URL); !ok {
			return false
		}
	}
	return a.Mode != "Ready" || strings.TrimSpace(a.Proof) != ""
}

func (doc workspaceDocument) validate(old workspaceDocument, now time.Time) error {
	if !doc.complete() {
		return errors.New("Supply campaign name, accounts, posts, inbox, activity, observations and preferences.")
	}
	if err := doc.destination(old); err != nil {
		return err
	}
	zone, _, err := doc.schedulePreferences()
	if err != nil {
		return err
	}
	if err := doc.accounts(old); err != nil {
		return err
	}
	previous, err := doc.previousPosts(old, zone)
	if err != nil {
		return err
	}
	seen := receipts{}
	posts, err := doc.validatePosts(previous, seen, now.In(zone))
	if err != nil {
		return err
	}
	if err := doc.messages(old, posts, seen, now); err != nil {
		return err
	}
	if err := doc.observations(posts); err != nil {
		return err
	}
	return nil
}

func (doc workspaceDocument) complete() bool {
	s := doc.S
	return doc.Prefs != nil && strings.TrimSpace(s.Name) != "" && s.Accounts != nil && s.Posts != nil && s.Msgs != nil && s.Logs != nil && s.Checks != nil
}

func (doc workspaceDocument) destination(old workspaceDocument) error {
	s := doc.S
	// Profile and alert preferences can be saved before onboarding.
	setup := s.URL == "" && old.S.URL == "" && len(s.Accounts) == 0 && len(s.Posts) == 0
	if _, ok := httpsURL(s.URL); !ok && !setup {
		return errors.New("Supply a secure campaign destination.")
	}
	return nil
}

func (doc workspaceDocument) schedulePreferences() (*time.Location, time.Duration, error) {
	zone, err := time.LoadLocation(doc.Prefs.Zone)
	if err != nil {
		return nil, 0, errors.New("Choose a valid time zone.")
	}
	gap := doc.Prefs.Gap
	if gap == 0 {
		gap = 30
	}
	if gap < 1 || gap > 1440 {
		return nil, 0, errors.New("Choose a valid posting interval.")
	}

	return zone, time.Duration(gap) * time.Minute, nil
}

func (a workspaceAccount) preservesIdentity(prior workspaceAccount) bool {
	if prior.Mode == "Retired" && a.Mode != "Retired" {
		return false
	}
	return prior.Mode == "Setup" || a.sameSubject(prior)
}

func (a workspaceAccount) sameSubject(prior workspaceAccount) bool {
	return prior.H == a.H && prior.P == a.P && prior.URL == a.URL
}

func (a workspaceAccount) preservesBinding(prior workspaceAccount) bool {
	return a.ProfileID == prior.ProfileID && a.IdentityID == prior.IdentityID && (a.ProfileID == "" || a.sameSubject(prior))
}

func (doc workspaceDocument) accounts(old workspaceDocument) error {
	s := doc.S
	if s.WorkspaceID != old.S.WorkspaceID {
		return errors.New("workspace identity is managed by the owner")
	}
	for i, a := range s.Accounts {
		prior := workspaceAccount{}
		if i < len(old.S.Accounts) {
			prior = old.S.Accounts[i]
		}
		if !a.preservesBinding(prior) {
			return errors.New("use owner activation to bind the profile")
		}
		if !a.valid() {
			return errors.New("Complete the channel and ownership check first.")
		}
		if i < len(old.S.Accounts) && !a.preservesIdentity(old.S.Accounts[i]) {
			return errors.New("Add a new account to change the publication identity.")
		}
	}
	if len(s.Accounts) < len(old.S.Accounts) {
		return errors.New("Retire accounts to preserve their history.")
	}
	return nil
}

func (doc workspaceDocument) previousPosts(old workspaceDocument, zone *time.Location) (map[int64]workspacePost, error) {
	previous := map[int64]workspacePost{}
	for _, p := range old.S.Posts {
		if p.Campaign == "" {
			p.Campaign = old.S.Name
		}
		// Preserve the original instant when changing the profile zone.
		if old.Prefs != nil && old.Prefs.Zone != doc.Prefs.Zone && p.T != "" && p.reservesSlot() {
			at, err := p.originalInstant(old.Prefs.Zone)
			if err != nil {
				return nil, err
			}
			p.D, p.T = at.In(zone).Format(time.DateOnly), at.In(zone).Format("15:04")
		}
		previous[p.ID] = p
	}

	return previous, nil
}

func (p workspacePost) originalInstant(zone string) (time.Time, error) {
	if raw := cmp.Or(p.PublishedAt, p.ScheduledAt); raw != "" {
		return time.Parse(time.RFC3339Nano, raw)
	}
	prior, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	return time.ParseInLocation(postTimeLayout, p.D+" "+p.T, prior)
}

func (p workspacePost) reservesSlot() bool {
	return slices.Contains([]string{"Published", "Scheduled", "Uncertain"}, p.St)
}

func (doc workspaceDocument) validatePosts(previous map[int64]workspacePost, seen receipts, now time.Time) (map[int64]workspacePost, error) {
	s := doc.S
	posts := map[int64]workspacePost{}
	for _, p := range s.Posts {
		if !p.validID(posts, len(s.Accounts)) {
			return nil, errors.New("Each post needs a unique ID and existing account.")
		}
		if p.Campaign == "" {
			p.Campaign = s.Name
		}
		if err := doc.validatePost(p, previous[p.ID], seen, now); err != nil {
			return nil, err
		}
		posts[p.ID] = p
		delete(previous, p.ID)
	}
	for _, p := range previous {
		if p.reservesSlot() {
			return nil, errors.New("Retain publication history and cancel scheduled reminders explicitly.")
		}
	}
	return posts, nil
}

func (p workspacePost) validID(posts map[int64]workspacePost, accounts int) bool {
	return p.ID > 0 && p.ID <= 9007199254740991 && posts[p.ID].ID == 0 && p.A >= 0 && p.A < accounts
}

// Editable workspace data cannot authorize publication, reserve a slot,
// manufacture evidence or clear an interrupted attempt. Older reminders
// remain visible until explicitly cancelled or edited back into drafts.
func (doc workspaceDocument) validatePost(p, prior workspacePost, seen receipts, now time.Time) error {
	a := doc.S.Accounts[p.A]
	if err := p.preserveRelease(prior); err != nil {
		return err
	}
	if err := p.validateLinksAndDate(); err != nil {
		return err
	}
	if err := p.preserveHistory(prior); err != nil {
		return err
	}
	switch p.St {
	case "Draft", "Review", "Canceled", "Held":
		return nil
	case "Scheduled", "Uncertain":
		if p != prior {
			return errors.New("Review and reserve the exact handoff through the release controls.")
		}
		return nil
	case "Published":
		if err := p.confirmPublication(prior, a, now); err != nil {
			return err
		}
		return seen.record(p.Receipt, a, p.External)
	default:
		return errors.New("Unknown post status.")
	}
}

func (p workspacePost) preserveRelease(prior workspacePost) error {
	if p.ReleaseID != prior.ReleaseID || p.OutcomeSource != prior.OutcomeSource || p.ScheduledAt != prior.ScheduledAt || p.PublishedAt != prior.PublishedAt || prior.ReleaseID != "" && prior != p {
		return errors.New("use the release controls to change a linked post")
	}
	return nil
}

func (p workspacePost) preserveHistory(prior workspacePost) error {
	if prior.St == "Published" && prior != p {
		return errors.New("Published posts and receipts are permanent. Create a follow-up.")
	}
	if prior.St == "Uncertain" && p.St != "Published" && prior != p {
		return errors.New("Keep the original attempt on hold until evidence is available.")
	}
	if p.St != "Published" && (p.Receipt != "" || p.External) {
		return errors.New("Only published posts can have receipts.")
	}
	return nil
}

func (p workspacePost) confirmPublication(prior workspacePost, a workspaceAccount, now time.Time) error {
	if p == prior {
		return nil
	}
	if p.External {
		if prior.ID != 0 || a.Mode == "Setup" || strings.TrimSpace(p.Copy) == "" {
			return errors.New("Import existing posts separately with their original caption.")
		}
		return nil
	}
	// An interrupted pre-migration post can be reconciled here only by
	// preserving the original attempt and supplying its public permalink.
	if prior.St != "Uncertain" || receiptKey(p.Receipt, a, true) == "" {
		return errors.New("Use the original handoff and public post URL.")
	}
	if err := p.confirmTime(&prior, now); err != nil {
		return err
	}
	prior.St, prior.Receipt = p.St, p.Receipt
	if prior != p {
		return errors.New("Retain the original post and account.")
	}
	return nil
}

func (doc workspaceDocument) observations(posts map[int64]workspacePost) error {
	for _, c := range doc.S.Checks {
		n, err := c.Value.Int64()
		if err != nil || n < 0 || posts[c.ID].St != "Published" || strings.TrimSpace(c.Key) == "" || strings.TrimSpace(c.Ref) == "" {
			return errors.New("Record a nonnegative observation and source on a published post.")
		}
	}
	return nil
}

func (p workspacePost) validateLinksAndDate() error {
	if _, err := time.Parse(time.DateOnly, p.D); err != nil {
		return errors.New("Choose a valid post date.")
	}
	if p.MediaURL != "" {
		if _, ok := httpsURL(p.MediaURL); !ok || p.Released != "" {
			return errors.New("Choose a released asset or a secure media URL.")
		}
	}
	if p.Link != "" {
		if _, ok := httpsURL(p.Link); !ok {
			return errors.New("Enter a secure post destination.")
		}
	}
	return nil
}

func (p workspacePost) confirmTime(prior *workspacePost, now time.Time) error {
	// A manual handoff may happen earlier or later than planned.
	// The actual publication slot must already have elapsed.
	if p.St == "Published" {
		actual, err := time.ParseInLocation(postTimeLayout, p.D+" "+p.T, now.Location())
		if err != nil || actual.After(now) {
			return errors.New("Record a publication time in the past.")
		}
		prior.D, prior.T = p.D, p.T
	}
	return nil
}

const postTimeLayout = "2006-01-02 15:04"
