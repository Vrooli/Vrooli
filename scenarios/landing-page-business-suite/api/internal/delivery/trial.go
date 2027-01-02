package delivery

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const trialLimit = 10
const launchDeadline = 10 * time.Minute

var ErrTrialConflict = errors.New("trial does not match the active release")
var ErrTrialInvalid = errors.New("trial needs a compatible newer release and an active stable channel")
var trialToken = regexp.MustCompile("^[0-9a-f]{64}$")
var releaseNumber = regexp.MustCompile("^(0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})$")

// Trials use production X.Y.Z versions. A repair must advance beyond the
// failed version even when the public channel is still several versions back.
func newerRelease(next, previous string) bool {
	if !releaseNumber.MatchString(next) || !releaseNumber.MatchString(previous) {
		return false
	}
	a, b := strings.Split(next, "."), strings.Split(previous, ".")
	for i := range a {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}

type TrialRequest struct {
	CandidateVersion *string `json:"-"`
	App              string  `json:"app_key"`
	Variant          string  `json:"variant_key"`
	Platform         string  `json:"platform"`
	Revision         int64   `json:"expected_revision"`
	Action           string  `json:"action"`
	ArtifactID       int64   `json:"artifact_id"`
	ExpectedID       int64   `json:"expected_trial_artifact_id"`
	Compatibility    string  `json:"data_compatibility"`
	Notes            string  `json:"release_notes"`
	ReleaseID        string  `json:"release_id"`
	Version          string  `json:"version"`
	SHA512           string  `json:"sha512"`
}

type TrialCandidate struct {
	Version  string `json:"version"`
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason"`
}

type TrialSummary struct {
	Candidate     *TrialCandidate `json:"candidate,omitempty"`
	Revision      int64           `json:"revision"`
	State         string          `json:"state"`
	ArtifactID    int64           `json:"artifact_id"`
	Version       string          `json:"version"`
	Admitted      int             `json:"admitted"`
	Opened        int             `json:"opened"`
	Failed        int             `json:"failed"`
	Limit         int             `json:"limit"`
	Reason        string          `json:"reason"`
	StopCause     string          `json:"stop_cause,omitempty"`
	StableVersion string          `json:"stable_version,omitempty"`
}
type TrialOffer struct {
	ID                               int64
	Version, Notes, SHA512, Filename string
	Paid                             bool
}
type trialMember struct {
	State    string
	Deadline time.Time
}
type trialRecord struct {
	Offer     TrialOffer
	Members   map[string]trialMember
	Reason    string
	StopCause string
	Repair    bool
}

// Late launch reports still update the counts, but cannot rewrite the
// first event that stopped offers. A repair starts a fresh observation.
func (t *trialRecord) stop(cause, reason string) {
	if t.Reason == "" {
		t.StopCause, t.Reason = cause, reason
	}
}

func (t *trialRecord) expire(now time.Time) {
	for id, m := range t.Members {
		if m.State == "applying" && !now.Before(m.Deadline) {
			t.Members[id] = trialMember{State: "failed"}
			t.stop("launch_timeout", "An installation did not confirm startup within ten minutes.")
		}
	}
}
func (t *trialRecord) summary(rev int64) TrialSummary {
	s := TrialSummary{Revision: rev, State: "none", ArtifactID: t.Offer.ID, Version: t.Offer.Version, Admitted: len(t.Members), Limit: trialLimit, Reason: t.Reason, StopCause: t.StopCause}
	if t.Offer.ID == 0 {
		return s
	}
	for _, m := range t.Members {
		switch m.State {
		case "opened":
			s.Opened++
		case "failed":
			s.Failed++
		}
	}
	switch {
	case t.Reason != "":
		s.State = "stopped"
	case s.Opened == trialLimit || (t.Repair && s.Opened == s.Admitted && s.Admitted > 0):
		s.State = "ready"
	default:
		s.State = "testing"
	}
	return s
}

// Both preflight and mutation use the same version floors. A preflight
// cannot attest to artifact identity or data compatibility.
func (t *trialRecord) checkVersion(stable, version string) (string, error) {
	if t.Offer.ID != 0 && t.Reason == "" {
		return "A trial is already active.", ErrTrialConflict
	}
	if t.Offer.ID != 0 && !newerRelease(version, t.Offer.Version) {
		return "Choose a version newer than stopped trial " + t.Offer.Version + ".", ErrTrialConflict
	}
	if !releaseNumber.MatchString(version) {
		return "Use a production version in X.Y.Z format.", ErrTrialInvalid
	}
	if !newerRelease(version, stable) {
		return "Choose a version newer than stable " + stable + ".", ErrTrialInvalid
	}
	return "", nil
}

func (t *trialRecord) change(req TrialRequest, stable string, next TrialOffer) error {
	if req.ExpectedID != t.Offer.ID {
		return ErrTrialConflict
	}
	switch req.Action {
	case "stop":
		if t.Offer.ID == 0 {
			return ErrTrialConflict
		}
		t.stop("owner", "Stopped by the release owner.")
		return nil
	case "start":
		if t.Offer.ID != 0 {
			return ErrTrialConflict
		}
	case "repair":
		if t.Offer.ID == 0 || t.Reason == "" {
			return ErrTrialConflict
		}
	default:
		return ErrTrialInvalid
	}
	if _, err := t.checkVersion(stable, next.Version); err != nil {
		return err
	}
	if req.Compatibility != "compatible" || next.ID <= 0 {
		return ErrTrialInvalid
	}
	t.Repair = req.Action == "repair" && len(t.Members) > 0
	if t.Members == nil {
		t.Members = map[string]trialMember{}
	}
	for k := range t.Members {
		t.Members[k] = trialMember{State: "offered"}
	}
	t.Offer = next
	t.Reason, t.StopCause = "", ""
	return nil
}

type TrialVisit struct {
	Token      string
	Event      string
	ArtifactID int64
	Filename   string
	Version    string
}

func (t *trialRecord) visit(v TrialVisit, now time.Time) (*TrialOffer, error) {
	if !trialToken.MatchString(v.Token) || t.Offer.ID == 0 {
		return nil, nil
	}
	id := fmt.Sprintf("%x", sha256.Sum256([]byte(v.Token)))
	m, known := t.Members[id]
	if v.Event == "offer" {
		if t.Reason != "" {
			return nil, nil
		}
		if !known {
			if t.Repair || len(t.Members) >= trialLimit || !newerRelease(t.Offer.Version, v.Version) {
				return nil, nil
			}
			t.Members[id] = trialMember{State: "offered"}
		}
		return &t.Offer, nil
	}
	if !known || v.ArtifactID != t.Offer.ID {
		return nil, ErrTrialConflict
	}
	switch v.Event {
	case "download":
		if v.Filename != t.Offer.Filename || t.Reason != "" {
			return nil, ErrTrialConflict
		}
	case "applying":
		if t.Reason != "" {
			return nil, ErrTrialConflict
		}
		if m.State == "offered" {
			t.Members[id] = trialMember{State: "applying", Deadline: now.Add(launchDeadline)}
		}
	case "opened", "failed":
		if m.State == v.Event {
			break
		}
		if m.State != "applying" {
			return nil, ErrTrialConflict
		}
		t.Members[id] = trialMember{State: v.Event}
		if v.Event == "failed" {
			t.stop("launch_failed", "An installation failed to start.")
		}
	default:
		return nil, ErrTrialInvalid
	}
	return &t.Offer, nil
}

// Trial serializes membership and offer changes with promotion and halt using
// the channel head. The eleventh simultaneous request sees a full group.
func (s *CatalogService) Trial(ctx context.Context, bundle string, r TrialRequest, v *TrialVisit) (TrialSummary, *TrialOffer, error) {
	if r.Variant == "" {
		r.Variant = "default"
	}
	var empty TrialSummary
	if r.App == "" || r.Platform != "linux" || r.Variant != "default" {
		return empty, nil, ErrTrialInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, nil, err
	}
	defer tx.Rollback()
	var rev int64
	var stable string
	var halted bool
	var raw []byte
	err = tx.QueryRowContext(ctx, `
 SELECT h.current_revision,a.release_version FROM download_channel_heads h
 JOIN download_assets a USING(bundle_key,app_key,variant_key)
 WHERE h.bundle_key=$1 AND h.app_key=$2 AND h.variant_key=$3 AND a.platform=$4
 AND a.artifact_id=(h.artifact_set->>a.platform)::bigint FOR UPDATE OF h`, bundle, r.App, r.Variant, r.Platform).Scan(&rev, &stable)
	if errors.Is(err, sql.ErrNoRows) {
		if v != nil && v.Event == "offer" {
			return empty, nil, nil
		}
		return empty, nil, ErrTrialInvalid
	}
	if err != nil {
		return empty, nil, err
	}
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM download_channel_halts WHERE bundle_key=$1 AND app_key=$2 AND variant_key=$3 AND halted),
 COALESCE((SELECT trial FROM download_update_trials WHERE bundle_key=$1 AND app_key=$2 AND variant_key=$3 AND platform=$4 AND revision=$5),'{}'::jsonb)`, bundle, r.App, r.Variant, r.Platform, rev).Scan(&halted, &raw)
	if err != nil {
		return empty, nil, err
	}
	var t trialRecord
	if err = json.Unmarshal(raw, &t); err != nil {
		return empty, nil, err
	}
	before, _ := json.Marshal(t)
	now := time.Now().UTC()
	t.expire(now)
	var offer *TrialOffer
	if v != nil {
		if halted {
			return empty, nil, ErrChannelHalted
		}
		offer, err = t.visit(*v, now)
	} else if r.Action != "" {
		if r.Revision != rev {
			return empty, nil, ErrChannelRevisionConflict
		}
		var next TrialOffer
		if r.Action != "stop" {
			if halted || r.ReleaseID == "" || r.SHA512 == "" {
				return empty, nil, ErrTrialInvalid
			}
			if err = checkRetiredTrial(ctx, tx, bundle, r.App, r.Variant, r.Platform, r.Version); err != nil {
				return empty, nil, err
			}
			next, err = resolveTrialArtifact(ctx, tx, bundle, r)
			if err != nil {
				return empty, nil, err
			}
		}
		previous := t.Offer.Version
		err = t.change(r, stable, next)
		if err == nil && r.Action == "repair" {
			err = retireTrial(ctx, tx, bundle, r.App, r.Variant, r.Platform, previous)
		}
	}
	if err != nil {
		return empty, nil, err
	}
	after, _ := json.Marshal(t)
	if string(before) != string(after) {
		_, err = tx.ExecContext(ctx, `INSERT INTO download_update_trials(bundle_key,app_key,variant_key,platform,revision,trial) VALUES($1,$2,$3,$4,$5,$6::jsonb)
  ON CONFLICT(bundle_key,app_key,variant_key,platform) DO UPDATE SET revision=excluded.revision,trial=excluded.trial`, bundle, r.App, r.Variant, r.Platform, rev, string(after))
		if err != nil {
			return empty, nil, err
		}
	}
	status := t.summary(rev)
	status.StableVersion = stable
	if v == nil && r.Action == "" && r.CandidateVersion != nil {
		version := *r.CandidateVersion
		reason, blocked := t.checkVersion(stable, version)
		if halted {
			reason = "The stable channel is halted."
		} else if blocked == nil {
			err := checkRetiredTrial(ctx, tx, bundle, r.App, r.Variant, r.Platform, version)
			if errors.Is(err, ErrTrialConflict) {
				reason = "This trial version was retired. Choose a new version."
			} else if err != nil {
				return empty, nil, err
			}
		}
		status.Candidate = &TrialCandidate{Version: version, Eligible: reason == "", Reason: reason}
	}
	return status, offer, tx.Commit()
}

func resolveTrialArtifact(ctx context.Context, tx *sql.Tx, bundle string, r TrialRequest) (TrialOffer, error) {
	o := TrialOffer{Version: r.Version, SHA512: r.SHA512, Notes: r.Notes}
	rows, err := tx.QueryContext(ctx, `SELECT id, original_filename,COALESCE((metadata->>'requires_entitlement')::boolean,false)
 FROM download_artifacts WHERE bundle_key=$1 AND app_key=$2 AND platform=$3 AND release_id=$4 AND release_version=$5 AND sha512=$6
 AND sha256<>'' AND size_bytes>0 AND original_filename<>'' LIMIT 2`, bundle, r.App, r.Platform, r.ReleaseID, r.Version, r.SHA512)
	if err != nil {
		return o, err
	}
	defer rows.Close()
	for rows.Next() {
		if o.ID != 0 {
			return o, ErrTrialConflict
		}
		if err = rows.Scan(&o.ID, &o.Filename, &o.Paid); err != nil {
			return o, err
		}
	}
	if err = rows.Err(); err != nil {
		return o, err
	}
	if o.ID == 0 || (r.ArtifactID != 0 && r.ArtifactID != o.ID) || strings.ContainsAny(o.Filename, "/\\?#") {
		return o, ErrTrialConflict
	}
	return o, nil
}

// A repair or a newer public build can supersede a trial. Keep the
// exclusion after a rollback, when the old version would look new again.
func retireTrial(ctx context.Context, tx *sql.Tx, bundle, app, variant, platform, version string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO download_retired_trials(bundle_key,app_key,variant_key,platform,release_version)
 VALUES($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`, bundle, app, variant, platform, version)
	return err
}

func checkRetiredTrial(ctx context.Context, tx *sql.Tx, bundle, app, variant, platform, version string) error {
	var retired bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM download_retired_trials
 WHERE bundle_key=$1 AND app_key=$2 AND variant_key=$3 AND platform=$4 AND release_version=$5)`, bundle, app, variant, platform, version).Scan(&retired); err != nil {
		return err
	}
	if retired {
		return ErrTrialConflict
	}
	return nil
}

// The caller holds the channel head lock and commits both transitions
// together. A metadata change or a new build on another platform must
// preserve the Linux group, its startup deadlines and its stop decision.
// A newer build may replace an untouched offer. Once any installation
// starts applying a file, only that group's verified artifact can go public.
// A repair retains the original group even before its first launch.
func (t trialRecord) canPromote(id int64, version, sha512 string) bool {
	if t.Offer.ID <= 0 || t.Offer.Version == "" {
		return false
	}
	if t.summary(0).State == "ready" {
		// Wider delivery gets its own authorization and may stage a new
		// artifact row. Bind the launch evidence to the bytes and version.
		return id > 0 && version == t.Offer.Version && sha512 != "" && sha512 == t.Offer.SHA512
	}
	if t.Repair || t.Reason != "" || id == t.Offer.ID || !newerRelease(version, t.Offer.Version) {
		return false
	}
	for _, member := range t.Members {
		if member.State != "offered" {
			return false
		}
	}
	return true
}

func advanceTrial(ctx context.Context, tx *sql.Tx, req ChannelPromotionRequest, platform string, id int64, version, sha512 string) error {
	if platform != "linux" || req.VariantKey != "default" || req.ExpectedRevision == 0 {
		return nil
	}
	if err := checkRetiredTrial(ctx, tx, req.BundleKey, req.AppKey, req.VariantKey, platform, version); err != nil {
		return err
	}
	var raw []byte
	var stable int64
	err := tx.QueryRowContext(ctx, `SELECT t.trial, a.artifact_id
 FROM download_update_trials t JOIN download_assets a USING(bundle_key,app_key,variant_key,platform)
 WHERE t.bundle_key=$1 AND t.app_key=$2 AND t.variant_key=$3 AND t.platform=$4 AND t.revision=$5`, req.BundleKey, req.AppKey, req.VariantKey, platform, req.ExpectedRevision).Scan(&raw, &stable)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var trial trialRecord
	if err = json.Unmarshal(raw, &trial); err != nil {
		return err
	}
	if id == stable {
		_, err = tx.ExecContext(ctx, `UPDATE download_update_trials SET revision=revision+1
 WHERE bundle_key=$1 AND app_key=$2 AND variant_key=$3 AND platform=$4 AND revision=$5`, req.BundleKey, req.AppKey, req.VariantKey, platform, req.ExpectedRevision)
		return err
	}
	if !trial.canPromote(id, version, sha512) {
		return fmt.Errorf("%w: check the original group in Versions before opening to everyone", ErrTrialConflict)
	}
	if version != trial.Offer.Version {
		if err = retireTrial(ctx, tx, req.BundleKey, req.AppKey, req.VariantKey, platform, trial.Offer.Version); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM download_update_trials
 WHERE bundle_key=$1 AND app_key=$2 AND variant_key=$3 AND platform=$4 AND revision=$5`, req.BundleKey, req.AppKey, req.VariantKey, platform, req.ExpectedRevision)
	return err
}
