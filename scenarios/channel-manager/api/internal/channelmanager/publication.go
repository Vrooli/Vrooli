package channelmanager

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
)

// A provider adapter must independently qualify the subject and grant for
// this exact action. Production has no implied provider or automatic sender.
// Submit returning nil is acknowledgement only. Lookup is read-only.
type PublicationProvider interface {
	Qualified(CapabilityQuery, IdentityBinding) bool
	Submit(context.Context, ReleasePackage, string) error
	Lookup(context.Context, ReleasePackage, string) (PublicationObservation, error)
}

type ReleaseAttempt struct {
	ID, Actor, State string
	StartedAt        time.Time
}
type PublicationObservation struct {
	ID, AttemptID, Source, PlatformPostID, PublishedURL          string
	Subject, Destination, PackageDigest, Visibility, EvidenceRef string
	FirstCommentStatus, FirstCommentEvidence                     string
	PublishedAt, ObservedAt                                      time.Time
	DeliveryStatus                                               string
}

func (s *Service) FindRelease(id string) *ReleaseReceipt {
	for _, r := range s.Releases {
		if r.ID == id {
			return r
		}
	}
	return nil
}
func (s *Service) byAction(id string) *ReleaseReceipt {
	for _, r := range s.Releases {
		if r.ActionID == id {
			return r
		}
	}
	return nil
}

func (s *Service) LookupRequest(key, requestDigest string) (*ReleaseReceipt, error) {
	if strings.TrimSpace(key) == "" || len(key) > 256 {
		return nil, errors.New("a release key is required")
	}
	r := s.Releases[key]
	if r != nil && (r.Package == nil || r.Package.RequestDigest != requestDigest) {
		return nil, errors.New("this key already belongs to a different release")
	}
	return r, nil
}

// Admit is the only executable publication reservation, for either origin.
// There is no fallback to an immediate slot when a requested slot is unsafe.
func (s *Service) Admit(p ReleasePackage, key string) (*ReleaseReceipt, error) {
	if prior, err := s.LookupRequest(key, p.RequestDigest); prior != nil || err != nil {
		return prior, err
	}
	at, err := s.validatePackage(p)
	if err != nil {
		return nil, err
	}
	if !at.After(s.clock.Now()) {
		return nil, errors.New("the approved slot has elapsed. Review a future time")
	}
	if !sha256Text.MatchString(p.RequestDigest) {
		return nil, errors.New("missing request digest")
	}
	for _, prior := range s.Releases {
		if err := prior.checkReservation(p); err != nil {
			return nil, err
		}
	}
	if err := s.checkSlot(p, at, ""); err != nil {
		return nil, err
	}
	return s.reservePackage(p, key, at)
}

func (r *ReleaseReceipt) checkReservation(p ReleasePackage) error {
	held := r.Package
	if held != nil && p.Origin == held.Origin && p.DecisionID == held.DecisionID {
		return errors.New("this decision already has a release")
	}
	if r.Status == "cancelled" {
		return nil
	}
	if held != nil && p.samePlacement(*held) {
		return errors.New("this post or placement already has a release")
	}
	if r.IdentityID == p.IdentityID && !r.Complete() && r.sameDraft(p) {
		return errors.New("reconcile the existing release before reserving the same post")
	}
	return nil
}

func (r *ReleaseReceipt) sameDraft(p ReleasePackage) bool {
	return r.DraftID == p.DraftID || r.Package != nil && r.Package.comparableBody() == p.comparableBody()
}

func (p ReleasePackage) samePlacement(held ReleasePackage) bool {
	return p.Placement != "" && p.Placement == held.Placement || p.WorkspacePostID != 0 && p.WorkspacePostID == held.WorkspacePostID
}

func (s *Service) reservePackage(p ReleasePackage, key string, at time.Time) (*ReleaseReceipt, error) {
	var ids []string
	for _, m := range p.Media {
		ids = append(ids, m.ID)
	}
	r, err := s.ReleaseWithOptions(p.IdentityID, p.Lane, p.DraftID, key, ReleaseOptions{AssetIDs: ids, DisclosureVisible: p.DisclosureVisible, DraftRevisionID: p.Revision}, at)
	if err != nil {
		return nil, err
	}
	r.Package = &p
	r.CreatedAt = s.clock.Now().UTC()
	if p.FirstComment != "" {
		r.FirstCommentStatus = "pending"
	}
	return r, nil
}

func (a *Action) conflictsWith(at time.Time, gap time.Duration) bool {
	if a.Kind != "publish" {
		return false
	}
	when := a.cadenceTime()
	return when.Equal(at) || when.Sub(at).Abs() < gap
}

func (s *Service) checkSlot(p ReleasePackage, at time.Time, exclude string) error {
	if err := s.checkAccountDay(s.Identities[p.IdentityID], "publish", at, exclude); err != nil {
		return err
	}
	if next, deferred := s.nextPortfolioSlot(at, exclude); deferred {
		return fmt.Errorf("the reviewed portfolio slot conflicts. Review %s or later", next.Format(time.RFC3339))
	}
	return nil
}

func (r *ReleaseReceipt) unstarted() bool {
	return r != nil && r.Package != nil && r.Status == "queued" && r.Attempt == nil && r.ProviderState == ""
}

func (a *Action) dueAt(at, now, expiry time.Time) bool {
	return a != nil && a.Kind == "publish" && a.Window.Equal(at) && !now.Before(at) && now.Before(expiry)
}

func (s *Service) BeginRelease(r *ReleaseReceipt, actor string) error {
	if actor == "" {
		return errors.New("choose an approved release")
	}
	if !r.unstarted() {
		return ErrReconcile
	}
	a := s.Actions[r.ActionID]
	at, err := s.validatePackage(*r.Package)
	if err != nil {
		return err
	}
	now := s.clock.Now().UTC()
	if !a.dueAt(at, now, r.Package.ExpiresAt) {
		return errors.New("release is outside its approved handoff window")
	}
	if err := s.checkSlot(*r.Package, now, a.ID); err != nil {
		return err
	}
	if err := s.beginAction(a); err != nil {
		return err
	}
	a.StartedAt = now
	a.Executor = r.Package.Route
	a.AttemptCount++
	r.Attempt = &ReleaseAttempt{ID: "attempt-" + rand.Text(), Actor: actor, StartedAt: now, State: "unknown"}
	r.Status = "reconcile"
	s.appendActivity(ActivityEvent{EventType: "release.handoff_started", OccurredAt: now, IdentityID: a.IdentityID, ActionID: a.ID, ReleaseID: r.ID, ActorType: "operator", ExecutorType: a.Executor, CorrelationID: r.Attempt.ID})
	return nil
}

func (s *Service) CancelRelease(r *ReleaseReceipt) error {
	if !r.unstarted() {
		return ErrReconcile
	}
	a := s.Actions[r.ActionID]
	if a == nil || a.Status != Scheduled && a.Status != Due {
		return ErrReconcile
	}
	if err := s.transitionAction(a, ActionCancel); err != nil {
		return err
	}
	r.Status = "cancelled"
	s.appendActivity(ActivityEvent{EventType: "release.cancelled", OccurredAt: s.clock.Now().UTC(), IdentityID: a.IdentityID, ActionID: a.ID, ReleaseID: r.ID, ActorType: "operator"})
	return nil
}

func (o PublicationObservation) validReceipt(start, now time.Time) bool {
	u, err := url.Parse(o.PublishedURL)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || strings.TrimSpace(o.PlatformPostID) == "" {
		return false
	}
	return !o.PublishedAt.Before(start.Truncate(time.Second)) && !o.PublishedAt.After(o.ObservedAt) && !o.ObservedAt.After(now)
}

func (o PublicationObservation) commentMatches(p *ReleasePackage) bool {
	if p.FirstComment == "" {
		return o.FirstCommentStatus == "not_requested" && o.FirstCommentEvidence == ""
	}
	return slices.Contains([]string{"failed", "succeeded"}, o.FirstCommentStatus) && strings.TrimSpace(o.FirstCommentEvidence) != ""
}

func (o PublicationObservation) proves(p *ReleasePackage) error {
	if !o.commentMatches(p) {
		return errors.New("record the requested first comment separately with its result and evidence")
	}
	switch o.Source {
	case "verified_provider_receipt":
		if o.PackageDigest != p.Digest || o.Subject != p.IdentityID || o.Destination != p.Destination || o.Visibility != p.Visibility || o.EvidenceRef == "" {
			return errors.New("provider evidence does not prove this exact public release")
		}
		return nil
	case "manual_owner_report":
		if p.Route == "manual" {
			return nil
		}
	}
	return errors.New("unrecognized publication source")
}

func (s *Service) replayEvidence(o PublicationObservation) (bool, error) {
	for _, r := range s.Releases {
		for _, prior := range r.Evidence {
			if o.ID != prior.ID {
				continue
			}
			prior.DeliveryStatus = ""
			if o.Source == "manual_owner_report" {
				o.ObservedAt = prior.ObservedAt
			}
			if prior != o {
				return false, errors.New("observation ID already recorded with different evidence")
			}
			return true, nil
		}
	}
	return false, nil
}

func (s *Service) ObservePublication(r *ReleaseReceipt, o PublicationObservation) error {
	if r == nil || !r.matchesAttempt(o) {
		return errors.New("no matching attempt")
	}
	o.PublishedAt = o.PublishedAt.UTC()
	o.ObservedAt = o.ObservedAt.UTC()
	if !o.validReceipt(r.Attempt.StartedAt, s.clock.Now()) {
		return errors.New("receipt must identify a public post and valid publication and observation times")
	}
	if err := o.proves(r.Package); err != nil {
		return err
	}
	if replay, err := s.replayEvidence(o); replay || err != nil {
		return err
	}
	if err := s.applyObservation(r, o); err != nil {
		return err
	}
	r.trackObservation(o)
	return nil
}

func (r *ReleaseReceipt) matchesAttempt(o PublicationObservation) bool {
	return r.Package != nil && r.Attempt != nil && r.Attempt.ID == o.AttemptID && o.ID != ""
}

func (s *Service) applyObservation(r *ReleaseReceipt, o PublicationObservation) error {
	if r.Complete() && (!r.CompletedAt.Equal(o.PublishedAt) || r.OutcomeSource == o.Source || r.OutcomeSource == "verified_provider_receipt") {
		return errors.New("conflicting publication evidence")
	}
	record := s.CompleteRelease
	if o.Source == "verified_provider_receipt" {
		record = s.RecordVerifiedReleaseOutcome
	}
	_, err := record(r.ActionID, o.PlatformPostID, o.PublishedURL, o.FirstCommentStatus, o.FirstCommentEvidence, o.PublishedAt)
	return err
}

func (r *ReleaseReceipt) trackObservation(o PublicationObservation) {
	r.Attempt.State = "reported"
	if o.Source == "verified_provider_receipt" {
		r.Attempt.State = "verified"
	}
	o.DeliveryStatus = "not_required"
	if r.Package.Origin == "content-desk" {
		o.DeliveryStatus = "pending"
	}
	r.Evidence = append(r.Evidence, o)
	r.DeliveryStatus = o.DeliveryStatus
	r.DeliveryError = ""
}

func (r *ReleaseReceipt) NextAction(now time.Time) string {
	if r.Package == nil {
		return "inspect_legacy"
	}
	if r.DeliveryStatus == "pending" {
		return "deliver"
	}
	if r.Complete() {
		if r.OutcomeSource == "manual_owner_report" {
			return "check_report"
		}
		return "done"
	}
	if r.Status == "cancelled" {
		return "cancelled"
	}
	if !r.unstarted() {
		return "reconcile"
	}
	if !now.Before(r.Package.ExpiresAt) {
		return "review_new_window"
	}
	at, err := r.Package.Slot()
	if err != nil || now.Before(at) {
		return "wait"
	}
	return "begin"
}

type PublishedPlacement struct {
	Title                                         string
	WorkspacePostID                               int64
	ReleaseID, DestinationURL, Source, PlatformID string
	PublishedAt                                   time.Time
}

func (s Store) PublishedPlacements(ctx context.Context) ([]PublishedPlacement, error) {
	svc, err := s.Snapshot(ctx, &Service{})
	if err != nil {
		return nil, err
	}
	var out []PublishedPlacement
	for _, r := range svc.Releases {
		p := r.Package
		if p != nil && r.Complete() && p.Placement != "" {
			out = append(out, PublishedPlacement{Title: p.Title, WorkspacePostID: p.WorkspacePostID, ReleaseID: r.ID, DestinationURL: p.DestinationURL, Source: r.OutcomeSource, PlatformID: p.PlatformID, PublishedAt: r.CompletedAt})
		}
	}
	return out, nil
}
