// Package shopper judges automated walks and stores independent phone reports.
// A phone report never counts as a verified walk.
package shopper

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"deployment-manager/shared"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

type Service struct {
	db      shared.RoutedDBTX
	device  Device
	refresh func(context.Context, *ramp.JourneyResult, []ramp.ListingFrame) (int, error)
}

func New(db shared.RoutedDBTX, device Device) *Service { return &Service{db: db, device: device} }

// WithListingRefresh connects approved captures to draft storage only. A listing
// failure is reported separately and cannot turn a failed walk into a pass.
func (s *Service) WithListingRefresh(refresh func(context.Context, *ramp.JourneyResult, []ramp.ListingFrame) (int, error)) *Service {
	s.refresh = refresh
	return s
}

// MissingReason describes an absent receipt without starting a walk or
// treating provider configuration as proof that a guest is available.
func (s *Service) MissingReason() string {
	if s.device == nil {
		return "No walk has checked this file. Device Control needs an isolated Linux shopper with a separate test checkout before it can run."
	}
	return "No walk has verified this file on an isolated device."
}

type Candidate struct {
	App, Shop, Platform, Version, Digest string
	PreviousVersion                      string
	Offer                                ramp.ObservedOffer
	Action, Expected                     string
}

// Device is the trusted Device Control boundary. Acquire runs isolation
// probes only. The session must not visit a page until admission succeeds.
type Device interface {
	Acquire(context.Context) (Session, Isolation, error)
}
type Isolation struct {
	Device, SystemVersion, ImageSHA256, BootID                                 string
	FreshDisk, CleanBrowser, HostDenied, LANDenied, NoHostShares, EgressLogged bool
}

func (i Isolation) ready() bool {
	return i.Device != "" && i.SystemVersion != "" && digestOK(i.ImageSHA256) && i.BootID != "" &&
		i.FreshDisk && i.CleanBrowser && i.HostDenied && i.LANDenied && i.NoHostShares && i.EgressLogged
}

type Session interface {
	// VerifyTestCheckout checks that a separate test-only copy is ready before purchase.
	VerifyTestCheckout(context.Context, Candidate) error
	Observe(context.Context, Candidate, string) (Observation, error)
	// Destroy returns the complete destination log after disposing of the disk.
	Destroy(context.Context) ([]string, error)
}

// Observation contains redacted measurements, never a device-supplied pass.
// A failed measurement returns an error. False means an observed negative.
type Observation struct {
	// Hostnames measured for the app process, never inferred from guest traffic.
	AppHosts                               []string
	Offer                                  *ramp.ObservedOffer
	Pictures                               []ramp.EvidenceReference
	ListingFrames                          []ramp.ListingFrame
	Words                                  string
	Found, PriceLink, CardField            bool
	DownloadSHA256                         string
	Warning, Opened                        bool
	Action                                 string
	TestMode, TestOrder, Unlocked, Receipt bool
	PreviousVersion, CurrentVersion        string
	Automatic, SavedDataKept               bool
	Cancelled, Refunded, Removed           bool
}

const planID = "website-linux.v1"

var steps = [...]string{"finds", "gets", "opens", "pays", "updates", "leaves"}

func digestOK(value string) bool {
	b, err := hex.DecodeString(strings.TrimPrefix(value, "sha256:"))
	return err == nil && len(b) == 32
}

func sameDigest(a, b string) bool {
	return digestOK(a) && strings.EqualFold(strings.TrimPrefix(a, "sha256:"), strings.TrimPrefix(b, "sha256:"))
}

func (c Candidate) valid() bool {
	return strings.TrimSpace(c.App) != "" && (c.Shop == "website" || c.Shop == "linux") && c.Platform == "linux" && strings.TrimSpace(c.Version) != "" && digestOK(c.Digest)
}

const shopperCapability = "website.shopper"

func (s *Service) Run(ctx context.Context, c Candidate) (*ramp.JourneyResult, error) {
	if !c.valid() {
		return nil, errors.New("a Linux website version with a SHA-256 fingerprint is required")
	}
	r := &ramp.JourneyResult{
		SchemaVersion: ramp.JourneySchemaVersion, EvidenceVersion: ramp.JourneyEvidenceVersion,
		ScenarioName: c.App, Platform: c.Platform, CreatedAt: time.Now().UTC(),
		Disposition: ramp.DispositionUnavailable, Capability: shopperCapability, PlanID: planID,
		Walk: &ramp.WalkEvidence{
			ID: rand.Text(), Shop: c.Shop, Version: c.Version, CandidateSHA256: c.Digest,
			PreviousVersion: c.PreviousVersion, ExpectedOffer: &c.Offer,
			Reason: "No completed walk for this version.",
		},
	}
	for _, id := range steps {
		r.Steps = append(r.Steps, ramp.JourneyStep{ID: id, Name: id, Action: id, Disposition: ramp.StepNotRun, Decision: &ramp.WalkDecision{Verdict: "not_yet", Judge: "rule", Money: "none"}})
	}
	// Commit a non-passing attempt before any action. A crash or power loss
	// cannot leave an older success at the head of this candidate's history.
	if err := s.start(ctx, c, r); err != nil {
		return nil, err
	}

	var frames []ramp.ListingFrame
	s.walk(ctx, c, r, &frames, func(boot string) bool {
		_, err := s.db.ExecContext(ctx, "INSERT INTO shopper_boots(id) VALUES(?)", boot)
		return err == nil
	})
	r.CompletedAt = time.Now().UTC()

	s.refreshPictures(ctx, c, r, frames)
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.finish(save, r); err != nil {
		return nil, err
	}
	return r, nil
}

func (s *Service) refreshPictures(ctx context.Context, c Candidate, r *ramp.JourneyResult, frames []ramp.ListingFrame) {
	if len(frames) > 0 && s.refresh != nil && r.Walk.Destroyed && !r.Walk.DestinationsIncomplete && len(r.Walk.Destinations) > 0 && sameDigest(c.Digest, r.Walk.DownloadSHA256) && ctx.Err() == nil {
		changed, err := s.refresh(ctx, r, frames)
		if err != nil {
			r.Walk.ListingNote = "Could not refresh listing pictures. Check Office and the capture set."
		} else {
			r.Walk.ListingNote = fmt.Sprintf("%d pictures changed", changed)
		}
	}

}

func (s *Service) walk(ctx context.Context, c Candidate, r *ramp.JourneyResult, frames *[]ramp.ListingFrame, claim func(string) bool) {
	w := r.Walk
	if s.device == nil {
		w.Reason = "Device Control has no isolated Linux shopper available."
		return
	}
	session, i, err := s.device.Acquire(ctx)
	if session != nil {
		defer dispose(session, r)
	}
	if err != nil || ctx.Err() != nil || session == nil {
		w.Reason = "Device Control could not start the shopper."
		return
	}
	w.Device, w.SystemVersion, w.ImageSHA256, w.BootID = i.Device, i.SystemVersion, i.ImageSHA256, i.BootID
	if !i.ready() || !claim(i.BootID) {
		w.Reason = "The device could not prove a fresh, isolated boot."
		return
	}
	w.Reason = ""

	runSteps(ctx, c, r, frames, session)
}

func dispose(session Session, r *ramp.JourneyResult) {
	w := r.Walk
	cleanup, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	addresses, err := session.Destroy(cleanup)
	w.Destinations = addresses
	complete := normalizeContacts(w)
	w.Destroyed = err == nil
	if err != nil || ((!complete || len(w.Destinations) == 0) && r.Disposition == ramp.DispositionPass) {
		r.Disposition = ramp.DispositionUnavailable
		w.Reason = "Device disposal or destination capture could not be verified."
	}

}

func runSteps(ctx context.Context, c Candidate, r *ramp.JourneyResult, frames *[]ramp.ListingFrame, session Session) {
	w := r.Walk
	for n := range r.Steps {
		step := &r.Steps[n]
		if step.ID == "updates" && (!validPredecessor(c.PreviousVersion, c.Version)) {
			step.Decision.Reason = "An earlier public version is required to try the update."
			w.Reason = step.Decision.Reason
			continue
		}

		if !prepareStep(ctx, c, w, step, session) || !observeStep(ctx, c, r, step, session, frames) {
			return
		}
	}
	if ctx.Err() != nil {
		w.Reason = "The walk was interrupted."
		return
	}
	if w.Reason == "" {
		r.Disposition = ramp.DispositionPass
	}
}

func unavailable(w *ramp.WalkEvidence, step *ramp.JourneyStep, reason string) bool {
	w.Reason = reason
	step.Decision.Reason = reason
	step.Decision.Verdict = "could_not_check"
	step.Disposition = ramp.StepUnavailable
	return false
}

func (c Candidate) missingInputs(step ramp.JourneyStep) bool {
	return (step.ID == "opens" && (strings.TrimSpace(c.Action) == "" || strings.TrimSpace(c.Expected) == "")) || (step.ID == "finds" && !validOffer(c.Offer))
}

func prepareStep(ctx context.Context, c Candidate, w *ramp.WalkEvidence, step *ramp.JourneyStep, session Session) bool {
	if step.ID == "opens" {
		step.Action = c.Action
		step.ExpectedState = c.Expected
	}

	if c.missingInputs(*step) {
		return unavailable(w, step, "The app needs monthly offer terms, a useful action and its expected visible result.")
	}
	if ctx.Err() != nil {
		w.Reason = "The walk was interrupted."
		return false
	}
	if step.ID == "pays" {
		if err := session.VerifyTestCheckout(ctx, c); err != nil || ctx.Err() != nil {
			return unavailable(w, step, "A separate test checkout could not be verified.")
		}
	}
	return true
}

func observeStep(ctx context.Context, c Candidate, r *ramp.JourneyResult, step *ramp.JourneyStep, session Session, frames *[]ramp.ListingFrame) bool {
	w := r.Walk
	step.StartedAt = time.Now().UTC()
	o, err := session.Observe(ctx, c, step.ID)
	step.CompletedAt = time.Now().UTC()
	if step.ID == "gets" {
		w.DownloadSHA256 = o.DownloadSHA256
	}
	if err != nil || ctx.Err() != nil || !capturesOK(o.Pictures) {
		return unavailable(w, step, "Device Control could not verify this step.")
	}
	step.Evidence = o.Pictures
	step.BeforeCaptureID = o.Pictures[0].ID
	step.AfterCaptureID = o.Pictures[len(o.Pictures)-1].ID
	step.ObservedState = o.Words
	if (step.ID == "finds" || step.ID == "pays") && o.Offer != nil {
		// A device may reuse its measurement buffer on the next step.
		terms := *o.Offer
		step.Decision.Offer = &terms
	}
	if (step.ID == "pays" || step.ID == "leaves") && o.TestMode {
		step.Decision.Money = "test"
	}
	step.Decision.Measurements = measurements(c, step.ID, o)
	if reason := failure(*step, w); reason != "" {
		step.Disposition = ramp.StepFailed
		step.Decision.Verdict = "turned_back"
		step.Decision.Reason = reason
		r.Disposition = ramp.DispositionFailed
		w.Reason = reason
		return false
	}
	if step.ID == "opens" {
		w.AppHosts = append([]string(nil), o.AppHosts...)
		*frames = o.ListingFrames
	}
	step.Disposition = ramp.StepPassed
	step.Decision.Verdict = "got_through"
	return true
}

func capturesOK(refs []ramp.EvidenceReference) bool {
	if len(refs) < 2 || refs[0].ID == refs[len(refs)-1].ID {
		return false
	}
	for _, p := range refs {
		if p.ID == "" || !p.Redacted || !strings.HasPrefix(p.URI, "device-control://") || !digestOK(p.Checksum) {
			return false
		}
	}
	return true
}

func validPredecessor(previous, current string) bool {
	return strings.TrimSpace(previous) != "" && previous == strings.TrimSpace(previous) && previous != strings.TrimSpace(current)
}

// Only retain fields from the step that measured them. In particular the
// device action itself may contain private input.
func measurements(c Candidate, id string, o Observation) *ramp.WalkMeasurements {
	m := &ramp.WalkMeasurements{Warning: o.Warning}
	switch id {
	case "finds":
		m.Found, m.PriceLink, m.CardField = o.Found, o.PriceLink, o.CardField
	case "opens":
		m.Opened, m.ActionMatched = o.Opened, o.Action == c.Action
	case "pays":
		m.TestOrder, m.Unlocked, m.Receipt = o.TestOrder, o.Unlocked, o.Receipt
	case "updates":
		m.PreviousVersion, m.CurrentVersion = o.PreviousVersion, o.CurrentVersion
		m.Automatic, m.SavedDataKept = o.Automatic, o.SavedDataKept
	case "leaves":
		m.Cancelled, m.Refunded, m.Removed = o.Cancelled, o.Refunded, o.Removed
	}
	return m
}

// Live decisions and reads of saved passes use the same evidence rules.
func failure(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
	m := step.Decision.Measurements
	if m == nil {
		return "The device measurements are missing."
	}
	if m.Warning {
		return "The device showed a warning."
	}
	rule, ok := checks[step.ID]
	if !ok {
		return "Unknown step."
	}
	return rule(step, w)
}

var checks = map[string]func(ramp.JourneyStep, *ramp.WalkEvidence) string{
	"finds": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		o := step.Decision.Measurements
		if w.ExpectedOffer == nil || !validOffer(*w.ExpectedOffer) || !o.Found || !o.PriceLink || !o.CardField || step.Decision.Offer == nil || *step.Decision.Offer != *w.ExpectedOffer {
			return "The public terms or checkout link did not match the offer."
		}
		return ""
	},
	"gets": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		if !sameDigest(w.CandidateSHA256, w.DownloadSHA256) {
			return "The download did not match this version."
		}
		return ""
	},
	"opens": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		o := step.Decision.Measurements
		if strings.TrimSpace(step.Action) == "" || strings.TrimSpace(step.ExpectedState) == "" || !o.Opened || !o.ActionMatched || !strings.Contains(step.ObservedState, step.ExpectedState) {
			return "The app did not show the expected result."
		}
		return ""
	},
	"pays": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		o := step.Decision.Measurements
		if step.Decision.Money != "test" || !o.TestOrder || !o.Unlocked || !o.Receipt || step.Decision.Offer == nil || w.ExpectedOffer == nil || *step.Decision.Offer != *w.ExpectedOffer {
			return "The test purchase did not match the offer, unlock the app and produce a receipt."
		}
		return ""
	},
	"updates": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		o := step.Decision.Measurements
		if !validPredecessor(o.PreviousVersion, w.Version) || o.PreviousVersion != w.PreviousVersion || o.CurrentVersion != w.Version || !o.Automatic || !o.SavedDataKept {
			return "The automatic update did not reach this version with saved data intact."
		}
		return ""
	},
	"leaves": func(step ramp.JourneyStep, w *ramp.WalkEvidence) string {
		o := step.Decision.Measurements
		if step.Decision.Money != "test" || !o.Cancelled || !o.Refunded || !o.Removed {
			return "Cancellation, refund or removal failed."
		}
		return ""
	},
}
