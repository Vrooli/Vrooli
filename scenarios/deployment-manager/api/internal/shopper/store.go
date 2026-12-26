package shopper

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

func normalize(d string) string { return strings.ToLower(strings.TrimPrefix(d, "sha256:")) }

func (s *Service) start(ctx context.Context, c Candidate, r *ramp.JourneyResult) error {
	content, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO shopper_walks(id,app,shop,platform,version,digest,result) VALUES(?,?,?,?,?,?,?)", r.Walk.ID, c.App, c.Shop, c.Platform, c.Version, normalize(c.Digest), content)
	return err
}

func (s *Service) finish(ctx context.Context, r *ramp.JourneyResult) error {
	content, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE shopper_walks SET result=? WHERE id=?", content, r.Walk.ID)
	return err
}

// Latest never falls back to the most recent success. Sequence is allocated
// before device acquisition so an older, slower job cannot overwrite a retry.
func (s *Service) Latest(ctx context.Context, app, shop, platform, version, digest string) (*ramp.JourneyResult, error) {
	var content []byte
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT id,result FROM shopper_walks WHERE app=? AND shop=? AND platform=? AND version=? AND digest=? ORDER BY seq DESC LIMIT 1", app, shop, platform, version, normalize(digest)).Scan(&id, &content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeWalk(content, id, app, shop, platform, version, digest)
}

func decodeWalk(content []byte, id, app, shop, platform, version, digest string) (*ramp.JourneyResult, error) {
	var err error
	var r ramp.JourneyResult
	if err = json.Unmarshal(content, &r); err != nil {
		return nil, err
	}
	if r.Walk == nil || r.Walk.ID != id || r.ScenarioName != app || r.Walk.Shop != shop || r.Platform != platform || r.Walk.Version != version || !sameDigest(r.Walk.CandidateSHA256, digest) {
		return nil, errors.New("shopper evidence does not match this version")
	}
	normalizeContacts(r.Walk)
	// Readers and opening decisions must agree. Keep the stored record intact
	// for diagnosis, but never serve an inconsistent pass or its captures.
	if r.Disposition == ramp.DispositionPass && !(completed(&r) && verifiedDevice(r.Walk) && r.Walk.Reason == "" && verifiedPrefix(&r, len(steps))) {
		r.Disposition = ramp.DispositionUnavailable
		r.Walk.Reason = "The saved evidence is incomplete or inconsistent. Run the shopper again."
		r.Steps = nil
	}
	return &r, nil
}

// PassedForOffer compares the verified public and checkout terms with
// the current listing again at release time.
func (s *Service) PassedForOffer(ctx context.Context, app, shop, platform, version, digest string, price ramp.ListingPrice) (bool, error) {
	previous, err := s.VerifiedPredecessor(ctx, app, shop, platform, version, digest, price)
	return previous != "", err
}

// VerifiedPredecessor reads both the offer and update path from one attempt.
// Never combine a newer price check with the previous walk's update.
func (s *Service) VerifiedPredecessor(ctx context.Context, app, shop, platform, version, digest string, price ramp.ListingPrice) (string, error) {
	r, err := s.Latest(ctx, app, shop, platform, version, digest)
	if err != nil || r == nil || r.Disposition != ramp.DispositionPass {
		return "", err
	}
	if *r.Walk.ExpectedOffer != price.Offer() {
		return "", nil
	}
	return r.Walk.PreviousVersion, nil
}

func validOffer(o ramp.ObservedOffer) bool {
	p := ramp.ListingPrice{MonthlyCents: o.AmountMinor, TrialDays: o.TrialDays, Audience: o.Audience}
	return p.ValidDraft() && p.Audience != "" && p.Offer() == o
}

func completed(r *ramp.JourneyResult) bool {
	return r.SchemaVersion == ramp.JourneySchemaVersion && r.EvidenceVersion == ramp.JourneyEvidenceVersion &&
		r.Capability == shopperCapability && r.PlanID == planID && !r.CreatedAt.IsZero() && len(r.Steps) == len(steps) && !r.CompletedAt.Before(r.CreatedAt)
}

func verifiedDevice(w *ramp.WalkEvidence) bool {
	return !w.DestinationsIncomplete && w.ID != "" && w.Device != "" && w.SystemVersion != "" && w.BootID != "" && digestOK(w.ImageSHA256) && w.Destroyed && len(w.Destinations) > 0
}

func orderedStep(r *ramp.JourneyResult, i int) bool {
	previous := r.CreatedAt
	if i > 0 {
		previous = r.Steps[i-1].CompletedAt
	}
	step := r.Steps[i]
	return step.ID == steps[i] && !step.StartedAt.Before(previous) && !step.CompletedAt.Before(step.StartedAt) && !step.CompletedAt.After(r.CompletedAt)
}

// A failed step need not meet its success criteria. All earlier steps must.
func verifiedPrefix(r *ramp.JourneyResult, count int) bool {
	for i, step := range r.Steps[:count] {
		if !orderedStep(r, i) || !passedStep(step) || failure(step, r.Walk) != "" {
			return false
		}
	}
	return true
}

func passedStep(step ramp.JourneyStep) bool {
	d := step.Decision
	expectedMoney := "none"
	if step.ID == "pays" || step.ID == "leaves" {
		expectedMoney = "test"
	}

	return step.Disposition == ramp.StepPassed && d != nil && d.Judge == "rule" && d.Verdict == "got_through" && capturesOK(step.Evidence) &&
		step.BeforeCaptureID == step.Evidence[0].ID && step.AfterCaptureID == step.Evidence[len(step.Evidence)-1].ID && d.Money == expectedMoney
}

// History distinguishes missing attempts from unavailable evidence without
// reading large walk reports into every portfolio row. An attempt may have
// failed or still be in progress. Only the full judge can attest a pass.
func (s *Service) History(ctx context.Context, c Candidate) string {
	if c.App == "" || c.Shop == "" || c.Platform == "" || c.Version == "" || !digestOK(c.Digest) {
		return "unknown"
	}
	var started bool
	if err := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM shopper_walks WHERE app=? AND shop=? AND platform=? AND version=? AND digest=?)", c.App, c.Shop, c.Platform, c.Version, normalize(c.Digest)).Scan(&started); err != nil {
		return "unknown"
	}
	if started {
		return "attempted"
	}
	return "untried"
}
