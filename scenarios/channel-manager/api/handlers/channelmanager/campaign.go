package channelmanager

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Decode the fields that govern publication. Presentation preferences and
// editor metadata travel with the original JSON so the UI can evolve separately.
type workspaceDocument struct {
	S struct {
		Name, URL string
		Accounts  []workspaceAccount
		Posts     []workspacePost
		Msgs      []workspaceMessage
		Logs      [][]string
		Checks    []struct {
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

type workspaceAccount struct {
	P, H, Mode, Proof, URL string
	Sample                 bool
}
type workspacePost struct {
	Campaign, Disclosure          string
	ID                            int64
	A, Rev, Art                   int
	Name, Copy, D, T, St          string
	Link, MediaURL, Alt, Released string
	Receipt, Permalink, Source    string
	External                      bool
}
type workspaceMessage struct {
	ID, From                       int64
	N, Q, Sent, Receipt, SourceURL string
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

func (doc workspaceDocument) validate(old workspaceDocument, now time.Time) (map[string][]string, error) {
	if !doc.complete() {
		return nil, errors.New("Supply campaign name, accounts, posts, inbox, activity, observations and preferences.")
	}
	if err := doc.destination(old); err != nil {
		return nil, err
	}
	zone, gap, err := doc.schedulePreferences()
	if err != nil {
		return nil, err
	}
	if err := doc.accounts(old); err != nil {
		return nil, err
	}
	previous, err := doc.previousPosts(old, zone)
	if err != nil {
		return nil, err
	}
	seen := receipts{}
	posts, assets, err := doc.validatePosts(previous, seen, now.In(zone), gap)
	if err != nil {
		return nil, err
	}
	if err := doc.messages(old, posts, seen); err != nil {
		return nil, err
	}
	if err := doc.observations(posts); err != nil {
		return nil, err
	}
	return assets, nil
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
	return prior.Mode == "Setup" || (prior.H == a.H && prior.P == a.P && prior.URL == a.URL)
}

func (doc workspaceDocument) accounts(old workspaceDocument) error {
	s := doc.S
	for i, a := range s.Accounts {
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
			priorZone, err := time.LoadLocation(old.Prefs.Zone)
			if err != nil {
				return nil, err
			}
			at, err := time.ParseInLocation(postTimeLayout, p.D+" "+p.T, priorZone)
			if err != nil {
				return nil, err
			}
			p.D, p.T = at.In(zone).Format(time.DateOnly), at.In(zone).Format("15:04")
		}
		previous[p.ID] = p
	}

	return previous, nil
}

func (p workspacePost) reservesSlot() bool {
	return slices.Contains([]string{"Published", "Scheduled", "Uncertain"}, p.St)
}

func (doc workspaceDocument) validatePosts(previous map[int64]workspacePost, seen receipts, now time.Time, gap time.Duration) (map[int64]workspacePost, map[string][]string, error) {
	s := doc.S
	posts := map[int64]workspacePost{}
	assets := map[string][]string{}
	for _, p := range s.Posts {
		if !p.validID(posts, len(s.Accounts)) {
			return nil, nil, errors.New("Each post needs a unique ID and existing account.")
		}
		if p.Campaign == "" {
			p.Campaign = s.Name
		}
		if err := doc.validatePost(p, previous[p.ID], seen, assets, now, gap); err != nil {
			return nil, nil, err
		}
		posts[p.ID] = p
		delete(previous, p.ID)
	}
	for _, p := range previous {
		if p.reservesSlot() {
			return nil, nil, errors.New("Retain publication history and cancel scheduled reminders explicitly.")
		}
	}
	return posts, assets, nil
}

func (p workspacePost) validID(posts map[int64]workspacePost, accounts int) bool {
	return p.ID > 0 && p.ID <= 9007199254740991 && posts[p.ID].ID == 0 && p.A >= 0 && p.A < accounts
}

func (doc workspaceDocument) validatePost(p, prior workspacePost, seen receipts, assets map[string][]string, now time.Time, gap time.Duration) error {
	s := doc.S
	a := s.Accounts[p.A]
	if err := p.transition(prior, a, s.Paused || s.Broken && s.URL == p.Link, seen, now); err != nil {
		return err
	}
	if p.St == "Scheduled" && p != prior {
		if prior.St == "Scheduled" && p.Rev <= prior.Rev {
			return errors.New("Approve edits as a new revision.")
		}
		if err := p.schedule(a, s.Posts, now, now.Location(), gap); err != nil {
			return err
		}
		if p.Released != "" {
			assets[p.Released] = append(assets[p.Released], p.Copy)
		}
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

func (p workspacePost) validateHistory(prior workspacePost) error {
	if prior.St == "Published" && prior != p {
		return errors.New("Published posts and receipts are permanent. Create a follow-up.")
	}
	if prior.St == "Uncertain" && p.St != "Draft" && p.St != "Published" && p != prior {
		return errors.New("Check for a receipt before editing this post.")
	}
	if p.St != "Published" && (p.Receipt != "" || p.External) {
		return errors.New("Only published posts can have receipts.")
	}
	return nil
}

func (p workspacePost) transition(prior workspacePost, a workspaceAccount, blocked bool, seen receipts, now time.Time) error {
	if err := p.validateLinksAndDate(); err != nil {
		return err
	}
	if err := p.validateHistory(prior); err != nil {
		return err
	}
	switch p.St {
	case "Draft", "Review", "Canceled", "Held":
		return nil
	case "Scheduled":
		if p != prior && (a.Mode != "Ready" || blocked) {
			return errors.New("Resume the account and campaign before scheduling.")
		}

	case "Published", "Uncertain":
		return p.handoff(prior, a, blocked, seen, now)
	default:
		return errors.New("Unknown post status.")
	}
	return nil
}

func (p workspacePost) handoff(prior workspacePost, a workspaceAccount, blocked bool, seen receipts, now time.Time) error {
	if prior != p {
		if p.External {
			if prior.ID != 0 || a.Mode == "Setup" || strings.TrimSpace(p.Copy) == "" {
				return errors.New("Import existing posts separately with their original caption.")
			}
		} else if err := p.confirmApproval(prior, a, blocked, now); err != nil {
			return err
		}
	}
	if p.St == "Published" {
		return seen.record(p.Receipt, a, p.External)
	}
	return nil
}

func (p workspacePost) confirmApproval(prior workspacePost, a workspaceAccount, blocked bool, now time.Time) error {
	if prior.St != "Scheduled" && prior.St != "Uncertain" {
		return errors.New("Approve this post before recording a handoff.")
	}
	if prior.St == "Scheduled" && (a.Mode != "Ready" || blocked) {
		return errors.New("Handoffs are paused for this post.")
	}

	if err := p.confirmTime(&prior, now); err != nil {
		return err
	}
	prior.St, prior.Receipt = p.St, p.Receipt
	if prior != p {
		return errors.New("Review changed content before recording a handoff.")
	}
	return nil
}

func (p workspacePost) confirmTime(prior *workspacePost, now time.Time) error {
	// A manual handoff may happen earlier or later than planned.
	// The actual publication slot must already have elapsed.
	if p.St == "Published" && (prior.D != p.D || prior.T != p.T) {
		actual, err := time.ParseInLocation(postTimeLayout, p.D+" "+p.T, now.Location())
		if err != nil || actual.After(now) {
			return errors.New("Record a publication time in the past.")
		}
		prior.D, prior.T = p.D, p.T
	}
	return nil
}

const postTimeLayout = "2006-01-02 15:04"

func (p workspacePost) schedule(a workspaceAccount, posts []workspacePost, now time.Time, zone *time.Location, gap time.Duration) error {
	slot := p.D + " " + p.T
	when, err := time.ParseInLocation(postTimeLayout, slot, zone)
	if err != nil || when.Format(postTimeLayout) != slot || !when.After(now) {
		return errors.New("Choose a future time in your time zone.")
	}

	if err := p.validateCaption(a); err != nil {
		return err
	}
	if err := p.validateMedia(a); err != nil {
		return err
	}
	return p.cadence(a, posts, when, zone, gap)
}

func (p workspacePost) validateCaption(a workspaceAccount) error {
	if strings.TrimSpace(p.Copy) == "" || strings.TrimSpace(p.Name) == "" {
		return errors.New("Add a title and caption before approval.")
	}
	if !strings.Contains(p.Copy, p.Disclosure) {
		return errors.New("Include the media disclosure.")
	}
	if a.P == "X" {
		length := len(utf16.Encode([]rune(p.Copy)))
		if p.Link != "" {
			length += 24
		}
		if length > 280 {
			return errors.New("Keep the caption and link within 280 characters.")
		}
	}
	return nil
}

func (p workspacePost) validateMedia(a workspaceAccount) error {
	if p.Art != 4 && strings.TrimSpace(p.Alt) == "" {
		return errors.New("Describe the media before approval.")
	}
	if a.P == "YouTube" && p.Art != 2 || a.P == "Instagram" && p.Art == 4 {
		return errors.New("Select compatible media for this channel.")
	}
	return nil
}

func (p workspacePost) cadence(a workspaceAccount, posts []workspacePost, when time.Time, zone *time.Location, gap time.Duration) error {
	limit := 3
	if a.P == "LinkedIn" {
		limit = 1
	}
	for _, other := range posts {
		if other.A != p.A || other.ID == p.ID || !other.reservesSlot() {
			continue
		}
		if other.D == p.D {
			limit--
		}
		if t, err := time.ParseInLocation(postTimeLayout, other.D+" "+other.T, zone); err == nil && t.Sub(when).Abs() < gap {
			return errors.New("Leave the configured interval between posts.")
		}
	}
	if limit <= 0 {
		return errors.New("Choose another day. The account has reached its daily limit.")
	}
	return nil
}

func (doc workspaceDocument) messages(old workspaceDocument, posts map[int64]workspacePost, seen receipts) error {
	prior := map[int64]workspaceMessage{}
	for _, m := range old.S.Msgs {
		prior[m.ID] = m
	}
	ids := map[int64]bool{}
	sources := map[string]bool{}
	for _, m := range doc.S.Msgs {
		p := posts[m.From]
		if err := m.validateSource(p, ids, sources); err != nil {
			return err
		}
		if err := m.validateReply(prior[m.ID], doc.S.Accounts[p.A], doc.S.Paused, seen); err != nil {
			return err
		}
		delete(prior, m.ID)
	}
	for _, m := range prior {
		if m.Sent != "" {
			return errors.New("Keep the conversation for recorded replies.")
		}
	}
	return nil
}

func (m workspaceMessage) validateSource(p workspacePost, ids map[int64]bool, sources map[string]bool) error {
	if m.ID <= 0 || ids[m.ID] || p.St != "Published" || strings.TrimSpace(m.N) == "" || strings.TrimSpace(m.Q) == "" {
		return errors.New("Each conversation needs a unique ID, sender, question and published post.")
	}
	ids[m.ID] = true
	if m.SourceURL != "" {
		if _, ok := httpsURL(m.SourceURL); !ok || sources[m.SourceURL] {
			return errors.New("Use a unique secure conversation link.")
		}
		sources[m.SourceURL] = true
	}
	return nil
}

func (m workspaceMessage) validateReply(previous workspaceMessage, a workspaceAccount, paused bool, seen receipts) error {
	if previous.Sent != "" && previous != m {
		return errors.New("Recorded replies cannot be changed.")
	}
	if m.Sent != "" || m.Receipt != "" {
		if strings.TrimSpace(m.Sent) == "" || previous.Sent == "" && (paused || a.Mode != "Ready") {
			return errors.New("Review the reply and resume handoffs first.")
		}
		return seen.record(m.Receipt, a, false)
	}
	return nil
}
