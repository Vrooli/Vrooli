package portfolioread

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/vrooli/api-core/database"
)

const ScheduleContract = "portfolio.schedule"

type ScheduleSource struct {
	ID           string    `json:"id"`
	Revision     string    `json:"revision"`
	ObservedAt   time.Time `json:"observedAt"`
	Availability string    `json:"availability"`
	Completeness string    `json:"completeness"`
}

type scheduleSourceContent struct {
	ID           string `json:"id"`
	Revision     string `json:"revision"`
	Availability string `json:"availability"`
	Completeness string `json:"completeness"`
}

// ScheduleRejection is the producer's privacy-bounded diagnostic vocabulary.
// DecodeSchedule accepts only the fixed Portfolio contract values below.
type ScheduleRejection struct {
	ID       *string `json:"id"`
	SourceID string  `json:"sourceId"`
	Field    string  `json:"field"`
	Status   string  `json:"status"`
	Reason   string  `json:"reason"`
}

var scheduleRejectionID = regexp.MustCompile(`^[a-z0-9-]+$`)

type ScheduleEnvelope struct {
	Contract     string              `json:"contract,omitempty"`
	Producer     string              `json:"producer,omitempty"`
	Version      int                 `json:"version"`
	// MinorVersion 1 adds per-event timeMeaning and the plannable
	// Milestones, Reviews and Recurring sections (see plan.go).
	MinorVersion int                 `json:"minorVersion,omitempty"`
	Revision     string              `json:"revision,omitempty"`
	ObservedAt   time.Time           `json:"observedAt,omitempty"`
	FreshUntil   time.Time           `json:"freshUntil,omitempty"`
	Availability string              `json:"availability,omitempty"`
	Completeness string              `json:"completeness,omitempty"`
	Timezone     string              `json:"timezone"`
	Events       []json.RawMessage   `json:"events"`
	Roadmap      []json.RawMessage   `json:"roadmap"`
	Sources      []ScheduleSource    `json:"sources,omitempty"`
	Rejections   []ScheduleRejection `json:"rejections,omitempty"`
	OwnerWork    json.RawMessage     `json:"ownerWork,omitempty"`
	Milestones   []json.RawMessage   `json:"milestones,omitempty"`
	Reviews      []json.RawMessage   `json:"reviews,omitempty"`
	Recurring    []json.RawMessage   `json:"recurring,omitempty"`
}

type ScheduleObservation struct {
	State          string     `json:"state"` // fresh, stale, partial, unavailable, incompatible, or legacy
	CheckedAt      time.Time  `json:"checkedAt"`
	ObservedAt     *time.Time `json:"observedAt,omitempty"`
	FreshUntil     *time.Time `json:"freshUntil,omitempty"`
	Freshness      string     `json:"freshness"` // fresh, stale, unknown
	Availability   string     `json:"availability"`
	Completeness   string     `json:"completeness"`
	SourceRevision string     `json:"sourceRevision,omitempty"`
	Error          string     `json:"error,omitempty"`
}

type ScheduleView struct {
	Observation       ScheduleObservation `json:"observation"`
	LastGood          *ScheduleEnvelope   `json:"lastGood"`
	LastGoodFreshness string              `json:"lastGoodFreshness"`
	Current           *ScheduleEnvelope   `json:"current"`
}

type ScheduleStore struct{ db database.SQLExecutor }

func NewScheduleStore(db database.SQLExecutor) *ScheduleStore { return &ScheduleStore{db: db} }

func DecodeSchedule(data []byte, now time.Time) (ScheduleEnvelope, ScheduleObservation, error) {
	var feed ScheduleEnvelope
	if len(data) == 0 || len(data) > 1<<20 {
		return feed, ScheduleObservation{}, errors.New("Portfolio schedule size is invalid")
	}
	if err := json.Unmarshal(data, &feed); err != nil {
		return feed, ScheduleObservation{}, fmt.Errorf("Portfolio schedule JSON is invalid: %w", err)
	}
	if feed.Timezone == "" || feed.Events == nil || feed.Roadmap == nil {
		return feed, ScheduleObservation{}, errors.New("Portfolio schedule is missing required schedule fields")
	}
	checked := now.UTC()
	obs := ScheduleObservation{CheckedAt: checked, Availability: "available", Freshness: "unknown", Completeness: "unknown"}
	switch feed.Version {
	case 1:
		// V1 has no source revision or freshness fields. It remains useful data,
		// but must never be presented as a verified current observation.
		obs.State, obs.Availability, obs.Completeness = "legacy", "unknown", "unknown"
		return feed, obs, nil
	case 2:
		if feed.Contract != ScheduleContract || feed.Producer != "portfolio" || feed.Revision == "" ||
			feed.ObservedAt.IsZero() || feed.FreshUntil.IsZero() || feed.Availability != "available" ||
			(feed.Completeness != "complete" && feed.Completeness != "partial") || feed.Sources == nil {
			return feed, obs, errors.New("Portfolio schedule v2 envelope is incomplete or incompatible")
		}
		if err := validateScheduleRejections(data, feed.Rejections); err != nil {
			return feed, obs, err
		}
		if len(feed.Rejections) > 0 && feed.Completeness != "partial" {
			return feed, obs, errors.New("Portfolio schedule rejection diagnostics are inconsistent")
		}
		for _, source := range feed.Sources {
			if source.ID == "" || source.Revision == "" || source.ObservedAt.IsZero() ||
				(source.Availability != "available" && source.Availability != "unavailable") ||
				(source.Completeness != "complete" && source.Completeness != "partial") {
				return feed, obs, errors.New("Portfolio schedule contains invalid source observation metadata")
			}
		}
		observed, freshUntil := feed.ObservedAt.UTC(), feed.FreshUntil.UTC()
		obs.ObservedAt, obs.FreshUntil = &observed, &freshUntil
		obs.SourceRevision, obs.Availability, obs.Completeness = feed.Revision, feed.Availability, feed.Completeness
		if feed.Completeness == "partial" {
			obs.State = "partial"
			obs.Freshness = freshness(checked, freshUntil)
		} else {
			obs.Freshness = freshness(checked, freshUntil)
			obs.State = "fresh"
			if obs.Freshness == "stale" || observed.After(checked) {
				obs.State = "stale"
			}
		}
		return feed, obs, nil
	default:
		return feed, obs, fmt.Errorf("Portfolio schedule version %d is unsupported", feed.Version)
	}
}

func validateScheduleRejections(data []byte, rejections []ScheduleRejection) error {
	var envelope map[string]json.RawMessage
	if json.Unmarshal(data, &envelope) != nil {
		return errors.New("Portfolio schedule rejection diagnostics are invalid")
	}
	raw, present := envelope["rejections"]
	if !present {
		return nil
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) || rejections == nil {
		return errors.New("Portfolio schedule rejection diagnostics are invalid")
	}
	var rows []json.RawMessage
	if json.Unmarshal(raw, &rows) != nil || len(rows) != len(rejections) {
		return errors.New("Portfolio schedule rejection diagnostics are invalid")
	}
	fieldForReason := map[string]string{
		"invalid-draft-path": "draft", "missing-draft": "draft",
		"invalid-channel-or-timezone": "channel-or-timezone",
		"invalid-plan-reference":      "line-or-milestone",
		"invalid-event-id":            "id", "invalid-event": "event",
	}
	for index, rawRow := range rows {
		var fields map[string]json.RawMessage
		if json.Unmarshal(rawRow, &fields) != nil || len(fields) != 5 ||
			fields["id"] == nil || fields["sourceId"] == nil || fields["field"] == nil || fields["status"] == nil || fields["reason"] == nil {
			return errors.New("Portfolio schedule rejection diagnostics are invalid")
		}
		var id *string
		if !bytes.Equal(bytes.TrimSpace(fields["id"]), []byte("null")) {
			var value string
			if json.Unmarshal(fields["id"], &value) != nil || !scheduleRejectionID.MatchString(value) {
				return errors.New("Portfolio schedule rejection diagnostics are invalid")
			}
			id = &value
		}
		row := rejections[index]
		if row.ID == nil != (id == nil) || (id != nil && *row.ID != *id) ||
			row.SourceID != "portfolio.operator-schedule" || row.Status != "rejected" ||
			fieldForReason[row.Reason] == "" || row.Field != fieldForReason[row.Reason] {
			return errors.New("Portfolio schedule rejection diagnostics are invalid")
		}
	}
	return nil
}

func freshness(now, until time.Time) string {
	if !until.IsZero() && !now.After(until) {
		return "fresh"
	}
	return "stale"
}

func (s *ScheduleStore) Observe(ctx context.Context, raw []byte, now time.Time) (ScheduleView, error) {
	feed, observation, err := DecodeSchedule(raw, now)
	if err != nil {
		state := "incompatible"
		observation = ScheduleObservation{State: state, CheckedAt: now.UTC(), Availability: "available", Freshness: "unknown", Completeness: "unknown", Error: err.Error()}
		if saveErr := s.saveObservation(ctx, observation); saveErr != nil {
			return ScheduleView{}, saveErr
		}
		return s.CurrentAt(ctx, now)
	}
	// Retain every valid observation. Only complete v2 snapshots replace the
	// durable last-good projection; partial and legacy data remain a fallback.
	complete := feed.Version == 2 && feed.Completeness == "complete" && !feed.ObservedAt.After(now)
	if err := s.saveObserved(ctx, raw, feed, observation, complete); err != nil {
		observation = ScheduleObservation{State: "incompatible", CheckedAt: now.UTC(), Availability: "available", Freshness: "unknown", Completeness: feed.Completeness, SourceRevision: feed.Revision, Error: err.Error()}
	} else {
		return s.CurrentAt(ctx, now)
	}
	if err := s.saveObservation(ctx, observation); err != nil {
		return ScheduleView{}, err
	}
	return s.CurrentAt(ctx, now)
}

func (s *ScheduleStore) MarkUnavailable(ctx context.Context, now time.Time, reason string) (ScheduleView, error) {
	obs := ScheduleObservation{State: "unavailable", CheckedAt: now.UTC(), Availability: "unavailable", Freshness: "unknown", Completeness: "unknown", Error: reason}
	if err := s.saveObservation(ctx, obs); err != nil {
		return ScheduleView{}, err
	}
	return s.CurrentAt(ctx, now)
}

func (s *ScheduleStore) Current(ctx context.Context) (ScheduleView, error) {
	return s.CurrentAt(ctx, time.Now().UTC())
}

func (s *ScheduleStore) CurrentAt(ctx context.Context, now time.Time) (ScheduleView, error) {
	view := ScheduleView{}
	var rawObs string
	var rawFeed sql.NullString
	var rawCurrent sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT observation_json,last_good_json,last_observed_json FROM portfolio_schedule_state WHERE id=1`).Scan(&rawObs, &rawFeed, &rawCurrent)
	if errors.Is(err, sql.ErrNoRows) {
		view.Observation = ScheduleObservation{State: "unavailable", Availability: "unknown", Freshness: "unknown", Completeness: "unknown"}
		return view, nil
	}
	if err != nil {
		return view, err
	}
	if err := json.Unmarshal([]byte(rawObs), &view.Observation); err != nil {
		return view, fmt.Errorf("read Portfolio schedule observation: %w", err)
	}
	if rawFeed.Valid {
		var feed ScheduleEnvelope
		if err := json.Unmarshal([]byte(rawFeed.String), &feed); err != nil {
			return view, fmt.Errorf("read saved Portfolio schedule: %w", err)
		}
		view.LastGood = &feed
		// Keep current-source status distinct from the saved snapshot's age.
		if feed.Version == 2 && !feed.FreshUntil.IsZero() {
			view.LastGoodFreshness = freshness(now.UTC(), feed.FreshUntil.UTC())
			if view.LastGoodFreshness == "stale" && view.Observation.State == "fresh" {
				view.Observation.State = "stale"
			}
		} else {
			view.LastGoodFreshness = "unknown"
		}
	}
	if rawCurrent.Valid {
		var feed ScheduleEnvelope
		if err := json.Unmarshal([]byte(rawCurrent.String), &feed); err != nil {
			return view, fmt.Errorf("read latest Portfolio schedule observation: %w", err)
		}
		view.Current = &feed
	}
	return view, nil
}

func (s *ScheduleStore) saveObserved(ctx context.Context, raw []byte, feed ScheduleEnvelope, observation ScheduleObservation, complete bool) error {
	if feed.Version == 2 {
		var existingRaw string
		err := s.db.QueryRowContext(ctx, `SELECT last_observed_json FROM portfolio_schedule_state WHERE id=1 AND last_observed_json IS NOT NULL`).Scan(&existingRaw)
		if err == nil {
			var existing ScheduleEnvelope
			if json.Unmarshal([]byte(existingRaw), &existing) == nil {
				if feed.ObservedAt.Before(existing.ObservedAt) {
					return errors.New("out-of-order Portfolio schedule observation")
				}
				if feed.Revision == existing.Revision && !sameScheduleContent(feed, existing) {
					return errors.New("Portfolio reused a schedule revision for different content")
				}
				if sameOwnerWorkRevision(feed.OwnerWork, existing.OwnerWork) &&
					!sameOwnerWorkRevisionContent(feed.OwnerWork, existing.OwnerWork) {
					return errors.New("Portfolio reused an owner-work revision for different content")
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	rawObservation, err := json.Marshal(observation)
	if err != nil {
		return err
	}
	if complete {
		_, err = s.db.ExecContext(ctx, `INSERT INTO portfolio_schedule_state(id,last_good_json,last_observed_json,observation_json) VALUES(1,?,?,?)
			ON CONFLICT(id) DO UPDATE SET last_good_json=excluded.last_good_json,last_observed_json=excluded.last_observed_json,observation_json=excluded.observation_json`, string(raw), string(raw), string(rawObservation))
	} else {
		_, err = s.db.ExecContext(ctx, `INSERT INTO portfolio_schedule_state(id,last_observed_json,observation_json) VALUES(1,?,?)
			ON CONFLICT(id) DO UPDATE SET last_observed_json=excluded.last_observed_json,observation_json=excluded.observation_json`, string(raw), string(rawObservation))
	}
	return err
}

func sameOwnerWorkRevision(a, b json.RawMessage) bool {
	var left, right struct {
		Revision string `json:"revision"`
	}
	if len(a) == 0 || len(b) == 0 || json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	return left.Revision != "" && left.Revision == right.Revision
}

func sameScheduleContent(a, b ScheduleEnvelope) bool {
	return bytes.Equal(canonicalJSON(scheduleContent(a)), canonicalJSON(scheduleContent(b)))
}

// scheduleContent is every field the producer's schedule revision covers.
func scheduleContent(feed ScheduleEnvelope) []byte {
	raw, _ := json.Marshal(struct {
		Contract     string                  `json:"contract"`
		Producer     string                  `json:"producer"`
		Version      int                     `json:"version"`
		MinorVersion int                     `json:"minorVersion"`
		Availability string                  `json:"availability"`
		Completeness string                  `json:"completeness"`
		Timezone     string                  `json:"timezone"`
		Events       []json.RawMessage       `json:"events"`
		Roadmap      []json.RawMessage       `json:"roadmap"`
		Sources      []scheduleSourceContent `json:"sources"`
		Rejections   []ScheduleRejection     `json:"rejections"`
		Milestones   []json.RawMessage       `json:"milestones"`
		Reviews      []json.RawMessage       `json:"reviews"`
		Recurring    []json.RawMessage       `json:"recurring"`
	}{feed.Contract, feed.Producer, feed.Version, feed.MinorVersion, feed.Availability, feed.Completeness, feed.Timezone,
		feed.Events, feed.Roadmap, stableScheduleSources(feed.Sources), feed.Rejections, feed.Milestones, feed.Reviews, feed.Recurring})
	return raw
}

// The portfolio.schedule v2 revision covers this outer projection, including
// source identity/revision/availability/completeness, while omitting only
// observation timestamps and freshUntil. Embedded ownerWork is a distinct
// portfolio.owner-work contract with its own revision and replay boundary.
func stableScheduleSources(sources []ScheduleSource) []scheduleSourceContent {
	stable := make([]scheduleSourceContent, 0, len(sources))
	for _, source := range sources {
		stable = append(stable, scheduleSourceContent{
			ID: source.ID, Revision: source.Revision,
			Availability: source.Availability, Completeness: source.Completeness,
		})
	}
	return stable
}

// ownerWork's producer revision ignores its top-level observedAt, sourceStates
// observedAt, and item sourceObservedAt. Compare every other stable field so a
// reused nested revision cannot conceal changed owner-work content.
func sameOwnerWorkRevisionContent(a, b json.RawMessage) bool {
	return bytes.Equal(canonicalJSON(withoutOwnerWorkObservationTimes(a)), canonicalJSON(withoutOwnerWorkObservationTimes(b)))
}

func withoutOwnerWorkObservationTimes(raw json.RawMessage) []byte {
	var owner map[string]any
	if json.Unmarshal(raw, &owner) != nil {
		return raw
	}
	delete(owner, "observedAt")
	if states, ok := owner["sourceStates"].([]any); ok {
		for _, value := range states {
			if state, ok := value.(map[string]any); ok {
				delete(state, "observedAt")
			}
		}
	}
	if items, ok := owner["items"].([]any); ok {
		for _, value := range items {
			if item, ok := value.(map[string]any); ok {
				delete(item, "sourceObservedAt")
			}
		}
	}
	stable, err := json.Marshal(owner)
	if err != nil {
		return raw
	}
	return stable
}

func canonicalJSON(raw []byte) []byte {
	var value any
	if json.Unmarshal(raw, &value) != nil {
		return raw
	}
	canonical, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	return canonical
}

func (s *ScheduleStore) saveObservation(ctx context.Context, observation ScheduleObservation) error {
	raw, err := json.Marshal(observation)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO portfolio_schedule_state(id,observation_json) VALUES(1,?)
		ON CONFLICT(id) DO UPDATE SET observation_json=excluded.observation_json`, string(raw))
	return err
}

// ObserveSchedule records one read of Portfolio's schedule: the bytes, or
// readErr when the read failed. The reader's error is already bounded and
// sanitized (ExecReader keeps only a redacted stderr tail), so the saved
// reason is diagnosable without a host shell.
func ObserveSchedule(ctx context.Context, db database.SQLExecutor, now time.Time, raw []byte, readErr error) (ScheduleView, error) {
	store := NewScheduleStore(db)
	if readErr != nil {
		return store.MarkUnavailable(ctx, now, "Portfolio schedule could not be read: "+readErr.Error())
	}
	return store.Observe(ctx, raw, now)
}
