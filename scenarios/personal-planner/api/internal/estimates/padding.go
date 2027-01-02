package estimates

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// PaddingKind is one kind's padding state: the owner's switch and the
// multiplier history supports today.
type PaddingKind struct {
	Kind                  string
	Enabled               bool
	MultiplierBasisPoints int64
	SampleCount           int
	EnoughEvidence        bool
	// OfferDismissed: the owner said "Not now" and no task of the kind has
	// finished on a later day since.
	OfferDismissed bool
}

// Padding is the workspace padding document. Revision guards concurrent edits.
type Padding struct {
	Kinds    []PaddingKind
	Revision int64
}

// Offer is the strongest padding history supports that the owner has neither
// switched on nor dismissed since its newest evidence.
func (p Padding) Offer() *PaddingKind {
	var best *PaddingKind
	for i := range p.Kinds {
		k := &p.Kinds[i]
		if k.Enabled || k.OfferDismissed || k.MultiplierBasisPoints < 11500 {
			continue
		}
		if best == nil || k.MultiplierBasisPoints > best.MultiplierBasisPoints {
			best = k
		}
	}
	return best
}

// PaddingChoice turns padding on or off for one kind. DismissOffer records
// "Not now" against the kind's evidence so far; enabling clears it.
type PaddingChoice struct {
	Kind         string
	Enabled      bool
	DismissOffer bool
}

// paddingSettings is the stored row: enabled kinds, and per kind the newest
// finished-task date seen when its offer was dismissed.
type paddingSettings struct {
	enabled   []string
	dismissed map[string]string
	revision  int64
}

type ErrInvalidPadding struct{ Reason string }

func (e ErrInvalidPadding) Error() string { return e.Reason }

type ErrPaddingConflict struct{}

func (ErrPaddingConflict) Error() string { return "estimate padding changed; reload before updating" }

var kindPattern = regexp.MustCompile(`^[a-z][a-z_]{0,31}$`)

// ReadPadding derives each kind's multiplier from the last PaddingWindowDays
// of finished work in zone. Kinds appear when history or a choice names them.
func ReadPadding(ctx context.Context, db database.SQLExecutor, clock schedule.Clock, zone *time.Location) (Padding, error) {
	settings, err := readSettings(ctx, db)
	if err != nil {
		return Padding{}, err
	}
	ratios, err := paddingEvidence(ctx, db, clock, zone)
	if err != nil {
		return Padding{}, err
	}
	newest := newestSamples(ratios)
	out := Padding{Revision: settings.revision, Kinds: []PaddingKind{}}
	seen := map[string]bool{}
	for _, s := range Summaries(ratios) {
		seen[s.Kind] = true
		seenThrough, dismissed := settings.dismissed[s.Kind]
		out.Kinds = append(out.Kinds, PaddingKind{Kind: s.Kind, Enabled: slices.Contains(settings.enabled, s.Kind),
			MultiplierBasisPoints: s.PaddingMultiplierBasisPoints, SampleCount: s.Count, EnoughEvidence: s.EnoughEvidence,
			OfferDismissed: dismissed && newest[s.Kind] <= seenThrough})
	}
	for _, kind := range settings.enabled {
		if !seen[kind] {
			out.Kinds = append(out.Kinds, PaddingKind{Kind: kind, Enabled: true, MultiplierBasisPoints: 10000})
		}
	}
	slices.SortFunc(out.Kinds, func(a, b PaddingKind) int { return strings.Compare(a.Kind, b.Kind) })
	return out, nil
}

// paddingEvidence is the finished work padding learns from: the last
// PaddingWindowDays in zone.
func paddingEvidence(ctx context.Context, db database.SQLExecutor, clock schedule.Clock, zone *time.Location) ([]Ratio, error) {
	today := clock.Now().In(zone)
	return ReadRatios(ctx, db, zone, today.AddDate(0, 0, 1-PaddingWindowDays).Format(time.DateOnly), today.Format(time.DateOnly))
}

// newestSamples maps each kind to the local date its latest task finished.
func newestSamples(ratios []Ratio) map[string]string {
	out := map[string]string{}
	for _, r := range ratios {
		out[r.Kind] = max(out[r.Kind], r.LocalDate)
	}
	return out
}

// SavePadding applies the owner's choices at the expected revision. A
// dismissal is recorded against the kind's newest evidence in zone.
func SavePadding(ctx context.Context, db database.SQLTxExecutor, clock schedule.Clock, zone *time.Location, choices []PaddingChoice, expectedRevision int64) error {
	if len(choices) == 0 {
		return ErrInvalidPadding{"choose at least one kind"}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	settings, err := readSettings(ctx, tx)
	if err != nil {
		return err
	}
	if settings.revision != expectedRevision {
		return ErrPaddingConflict{}
	}
	var newest map[string]string
	for _, choice := range choices {
		kind := NormalizeKind(choice.Kind)
		if !kindPattern.MatchString(kind) {
			return ErrInvalidPadding{fmt.Sprintf("kind %q is not a task kind", choice.Kind)}
		}
		if choice.Enabled && choice.DismissOffer {
			return ErrInvalidPadding{fmt.Sprintf("kind %q cannot be switched on and dismissed at once", kind)}
		}
		settings.enabled = slices.DeleteFunc(settings.enabled, func(k string) bool { return k == kind })
		switch {
		case choice.Enabled:
			settings.enabled = append(settings.enabled, kind)
			delete(settings.dismissed, kind)
		case choice.DismissOffer:
			if newest == nil {
				ratios, err := paddingEvidence(ctx, tx, clock, zone)
				if err != nil {
					return err
				}
				newest = newestSamples(ratios)
			}
			settings.dismissed[kind] = newest[kind]
		}
	}
	slices.Sort(settings.enabled)
	kinds, err := json.Marshal(settings.enabled)
	if err != nil {
		return err
	}
	dismissed, err := json.Marshal(settings.dismissed)
	if err != nil {
		return err
	}
	now := clock.Now().UTC().Format(time.RFC3339Nano)
	if settings.revision == 0 {
		_, err = tx.ExecContext(ctx, `INSERT INTO estimate_padding_settings(id,kinds_json,dismissed_offers_json,revision,updated_at) VALUES('workspace',?,?,1,?)`,
			string(kinds), string(dismissed), now)
	} else {
		_, err = tx.ExecContext(ctx, `UPDATE estimate_padding_settings SET kinds_json=?,dismissed_offers_json=?,revision=revision+1,updated_at=? WHERE id='workspace' AND revision=?`,
			string(kinds), string(dismissed), now, settings.revision)
	}
	if err != nil {
		return fmt.Errorf("save estimate padding: %w", err)
	}
	return tx.Commit()
}

// Pad applies the owner's padding for kind to a newly entered estimate and
// returns the padded minutes (rounded to 5) with the multiplier used. When
// padding is off for the kind, minutes are returned unchanged at 10000.
func Pad(ctx context.Context, db database.SQLExecutor, clock schedule.Clock, zone *time.Location, kind string, minutes int64) (int64, int64, error) {
	if minutes <= 0 {
		return minutes, 10000, nil
	}
	settings, err := readSettings(ctx, db)
	if err != nil {
		return 0, 0, err
	}
	kind = NormalizeKind(kind)
	if !slices.Contains(settings.enabled, kind) {
		return minutes, 10000, nil
	}
	padding, err := ReadPadding(ctx, db, clock, zone)
	if err != nil {
		return 0, 0, err
	}
	for _, k := range padding.Kinds {
		if k.Kind == kind {
			return ApplyMultiplier(minutes, k.MultiplierBasisPoints), k.MultiplierBasisPoints, nil
		}
	}
	return minutes, 10000, nil
}

// ApplyMultiplier scales minutes by basis points and rounds to 5 minutes,
// never below the original estimate.
func ApplyMultiplier(minutes, basisPoints int64) int64 {
	if basisPoints <= 10000 {
		return minutes
	}
	padded := int64(math.Round(float64(minutes)*float64(basisPoints)/10000/5)) * 5
	return max(padded, minutes)
}

func readSettings(ctx context.Context, db database.SQLExecutor) (paddingSettings, error) {
	settings := paddingSettings{enabled: []string{}, dismissed: map[string]string{}}
	var kinds, dismissed string
	err := db.QueryRowContext(ctx, `SELECT kinds_json,dismissed_offers_json,revision FROM estimate_padding_settings WHERE id='workspace'`).
		Scan(&kinds, &dismissed, &settings.revision)
	if errors.Is(err, sql.ErrNoRows) {
		return settings, nil
	}
	if err != nil {
		return paddingSettings{}, fmt.Errorf("read estimate padding: %w", err)
	}
	if err := json.Unmarshal([]byte(kinds), &settings.enabled); err != nil {
		return paddingSettings{}, fmt.Errorf("decode estimate padding: %w", err)
	}
	if err := json.Unmarshal([]byte(dismissed), &settings.dismissed); err != nil {
		return paddingSettings{}, fmt.Errorf("decode dismissed padding offers: %w", err)
	}
	if settings.dismissed == nil {
		settings.dismissed = map[string]string{}
	}
	return settings, nil
}
