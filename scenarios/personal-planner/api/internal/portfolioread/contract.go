// Package portfolioread defines the read-only boundary for versioned portfolio
// scheduling facts. It deliberately has no dependency on Portfolio internals.
package portfolioread

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

const Contract = "portfolio.schedule-projection"
const Version = 1

var (
	ErrOutOfOrder    = errors.New("out-of-order Portfolio observation")
	ErrRevisionReuse = errors.New("Portfolio revision reused for different content")
)

type Projection struct {
	Contract      string    `json:"contract"`
	Producer      string    `json:"producer"`
	Version       int       `json:"version"`
	Revision      string    `json:"revision"`
	ObservedAt    time.Time `json:"observedAt"`
	FreshUntil    time.Time `json:"freshUntil"`
	Completeness  string    `json:"completeness"`  // complete or partial
	DateSemantics string    `json:"dateSemantics"` // date-only, with no implied instant or timezone conversion
	Items         []Item    `json:"items"`
}

type Item struct {
	Ref           string         `json:"ref"` // canonical typed Portfolio ref, e.g. step:O10:M3
	Revision      string         `json:"revision"`
	Title         string         `json:"title"`
	Status        string         `json:"status"`
	TargetDate    string         `json:"targetDate,omitempty"` // civil date; no implicit timezone
	Forecast      *DateRange     `json:"forecast,omitempty"`
	TargetHistory *TargetHistory `json:"targetHistory,omitempty"`
	Uncertainty   string         `json:"uncertainty,omitempty"`
	DependsOn     []string       `json:"dependsOn,omitempty"`
	Change        string         `json:"change,omitempty"` // changed or withdrawn
}

type DateRange struct {
	Low   string `json:"low"`
	High  string `json:"high"`
	Basis string `json:"basis,omitempty"`
}

type TargetHistory struct {
	First   string `json:"first,omitempty"`
	Current string `json:"current,omitempty"`
	Moves   int    `json:"moves"`
	Reason  string `json:"reason,omitempty"`
	Who     string `json:"who,omitempty"`
}

// Snapshot is the last accepted complete producer observation. Accepted is a
// local planning decision; refreshing Portfolio facts never clears it.
type Snapshot struct {
	Producer      string    `json:"producer"`
	Version       int       `json:"version"`
	Revision      string    `json:"revision"`
	ObservedAt    time.Time `json:"observedAt"`
	FreshUntil    time.Time `json:"freshUntil"`
	Completeness  string    `json:"completeness"`
	DateSemantics string    `json:"dateSemantics"`
	Items         []Tracked `json:"items"`
}

type Tracked struct {
	Item         Item  `json:"item"`
	Present      bool  `json:"present"`
	Accepted     bool  `json:"accepted,omitempty"`
	AcceptedItem *Item `json:"acceptedItem,omitempty"`
}

type Change struct {
	Ref            string `json:"ref"`
	Kind           string `json:"kind"` // added, changed, restored, withdrawn, omitted, or unchanged
	Before         *Item  `json:"before,omitempty"`
	After          *Item  `json:"after,omitempty"`
	Accepted       bool   `json:"accepted"`
	ScheduleImpact string `json:"scheduleImpact"` // review_required or none
}

// Reconcile computes a proposal view without changing local acceptance. It
// decodes the envelope itself so partial, stale, or incompatible bytes cannot
// reach state reconciliation. An omitted item remains tracked and is labeled
// omitted; omission is not treated as withdrawal.
func Reconcile(previous Snapshot, data []byte, now time.Time) (Snapshot, []Change, error) {
	next, err := Decode(data, now)
	if err != nil {
		return previous, nil, err
	}
	if previous.Revision != "" {
		if previous.ObservedAt.IsZero() || next.ObservedAt.Before(previous.ObservedAt) {
			return previous, nil, ErrOutOfOrder
		}
		if next.Revision == previous.Revision {
			if next.Producer != previous.Producer || next.Version != previous.Version ||
				next.Completeness != previous.Completeness || next.DateSemantics != previous.DateSemantics ||
				!equivalent(previous.Items, next.Items) {
				return previous, nil, ErrRevisionReuse
			}
		}
	}
	old := make(map[string]Tracked, len(previous.Items))
	for _, row := range previous.Items {
		old[row.Item.Ref] = row
	}
	current := make(map[string]Item, len(next.Items))
	for _, item := range next.Items {
		current[item.Ref] = item
	}
	changes := make([]Change, 0, len(old)+len(current))
	tracked := make([]Tracked, 0, len(old)+len(current))
	for ref, item := range current {
		prior, exists := old[ref]
		kind := "added"
		var before *Item
		var acceptedItem *Item
		accepted := false
		if exists {
			copy := prior.Item
			before = &copy
			accepted = prior.Accepted
			acceptedItem = prior.AcceptedItem
			if accepted && acceptedItem == nil {
				acceptedItem = &copy
			}
			if item.Change == "withdrawn" {
				kind = "withdrawn"
			} else if !prior.Present {
				kind = "restored"
			} else if sameItem(prior.Item, item) {
				kind = "unchanged"
			} else {
				kind = "changed"
			}
		}
		after := item
		impact := "none"
		if accepted && (acceptedItem == nil || !sameScheduleFacts(*acceptedItem, item) || item.Change == "withdrawn") {
			impact = "review_required"
		}
		changes = append(changes, Change{Ref: ref, Kind: kind, Before: before, After: &after, Accepted: accepted, ScheduleImpact: impact})
		var acceptedItemCopy *Item
		if acceptedItem != nil {
			v := *acceptedItem
			acceptedItemCopy = &v
		}
		tracked = append(tracked, Tracked{Item: item, Present: true, Accepted: accepted, AcceptedItem: acceptedItemCopy})
	}
	for ref, prior := range old {
		if _, exists := current[ref]; exists {
			continue
		}
		before := prior.Item
		impact := "none"
		if prior.Accepted {
			impact = "review_required"
		}
		changes = append(changes, Change{Ref: ref, Kind: "omitted", Before: &before, Accepted: prior.Accepted, ScheduleImpact: impact})
		prior.Present = false
		tracked = append(tracked, prior)
	}
	nextSnapshot := Snapshot{Producer: next.Producer, Version: next.Version, Revision: next.Revision,
		ObservedAt: next.ObservedAt, FreshUntil: next.FreshUntil, Completeness: next.Completeness,
		DateSemantics: next.DateSemantics, Items: tracked}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Ref < changes[j].Ref })
	sort.Slice(tracked, func(i, j int) bool { return tracked[i].Item.Ref < tracked[j].Item.Ref })
	nextSnapshot.Items = tracked
	return nextSnapshot, changes, nil
}

func sameItem(a, b Item) bool {
	// JSON producers can represent no dependencies as either an omitted field
	// or an empty array. Those have the same contract meaning.
	if !slices.Equal(a.DependsOn, b.DependsOn) {
		return false
	}
	a.DependsOn, b.DependsOn = nil, nil
	return reflect.DeepEqual(a, b)
}

func sameScheduleFacts(a, b Item) bool {
	return a.Ref == b.Ref && a.Title == b.Title && a.TargetDate == b.TargetDate &&
		a.Status == b.Status && reflect.DeepEqual(a.Forecast, b.Forecast) && a.Uncertainty == b.Uncertainty &&
		slices.Equal(a.DependsOn, b.DependsOn)
}

func equivalent(rows []Tracked, items []Item) bool {
	present := 0
	for _, row := range rows {
		if row.Present {
			present++
		}
	}
	if present != len(items) {
		return false
	}
	byRef := make(map[string]Item, len(rows))
	for _, row := range rows {
		if row.Present {
			byRef[row.Item.Ref] = row.Item
		}
	}
	for _, item := range items {
		prior, ok := byRef[item.Ref]
		if !ok || !sameItem(prior, item) {
			return false
		}
	}
	return true
}

func unchanged(rows []Tracked) []Change {
	out := make([]Change, 0, len(rows))
	for _, row := range rows {
		item := row.Item
		before := item
		if row.AcceptedItem != nil {
			before = *row.AcceptedItem
		}
		kind, impact := "unchanged", "none"
		if !row.Present {
			kind = "omitted"
		}
		if row.Accepted && (row.AcceptedItem == nil || !sameScheduleFacts(*row.AcceptedItem, item) || item.Change == "withdrawn") {
			impact = "review_required"
		}
		change := Change{Ref: item.Ref, Kind: kind, Before: &before, Accepted: row.Accepted, ScheduleImpact: impact}
		if row.Present {
			change.After = &item
		}
		out = append(out, change)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

// CurrentChanges reconstructs the review view from persisted accepted facts,
// so a restart or repeated upstream read cannot hide an unresolved slip.
func CurrentChanges(snapshot Snapshot) []Change {
	out := make([]Change, 0, len(snapshot.Items))
	for _, row := range snapshot.Items {
		kind, impact := "added", "none"
		var before, after *Item
		if row.AcceptedItem != nil {
			v := *row.AcceptedItem
			before = &v
		}
		if row.Present {
			v := row.Item
			after = &v
			if row.AcceptedItem != nil {
				if !sameScheduleFacts(*row.AcceptedItem, row.Item) {
					kind, impact = "changed", "review_required"
				} else {
					kind = "unchanged"
				}
			}
		} else {
			kind = "omitted"
			if row.Accepted {
				impact = "review_required"
			}
		}
		if row.Present && row.Item.Change == "withdrawn" {
			kind = "withdrawn"
			if row.Accepted {
				impact = "review_required"
			}
		}
		out = append(out, Change{Ref: row.Item.Ref, Kind: kind, Before: before, After: after,
			Accepted: row.Accepted, ScheduleImpact: impact})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Ref < out[j].Ref })
	return out
}

var typedRef = regexp.MustCompile(`^(step:[A-Z0-9]+:M[0-9]+[a-z]?|line:[A-Z0-9]+)$`)
var revision = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// Decode validates the envelope before callers reconcile it with accepted work.
// Any partial or expired snapshot is returned as an error, so callers cannot
// accidentally interpret omission as withdrawal.
func Decode(data []byte, now time.Time) (Projection, error) {
	var p Projection
	if err := rejectDuplicateJSONKeys(data); err != nil {
		return Projection{}, fmt.Errorf("decode portfolio projection: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	if err := dec.Decode(&p); err != nil {
		return Projection{}, fmt.Errorf("decode portfolio projection: %w", err)
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return Projection{}, fmt.Errorf("decode portfolio projection: trailing data")
	}
	if p.Contract != Contract || p.Producer != "portfolio" || p.Version != Version {
		return Projection{}, fmt.Errorf("unsupported portfolio projection contract/version")
	}
	if p.DateSemantics != "date-only" {
		return Projection{}, fmt.Errorf("portfolio projection must declare date-only semantics")
	}
	if !revision.MatchString(p.Revision) || p.ObservedAt.IsZero() || !p.FreshUntil.After(p.ObservedAt) {
		return Projection{}, fmt.Errorf("portfolio projection revision and freshness are required")
	}
	if p.ObservedAt.After(now.Add(2*time.Minute)) || p.FreshUntil.Sub(p.ObservedAt) > 7*24*time.Hour {
		return Projection{}, fmt.Errorf("portfolio projection observation time or freshness window is invalid")
	}
	if p.Completeness != "complete" || now.After(p.FreshUntil) {
		return Projection{}, fmt.Errorf("portfolio projection is partial or stale")
	}
	seen := make(map[string]bool, len(p.Items))
	for _, item := range p.Items {
		if !typedRef.MatchString(item.Ref) || !revision.MatchString(item.Revision) ||
			(item.Change != "withdrawn" && strings.TrimSpace(item.Title) == "") || seen[item.Ref] {
			return Projection{}, fmt.Errorf("portfolio item identity, revision, title, or uniqueness is invalid")
		}
		seen[item.Ref] = true
		if item.Change != "" && item.Change != "changed" && item.Change != "withdrawn" {
			return Projection{}, fmt.Errorf("unsupported portfolio item change")
		}
		if item.Change == "withdrawn" {
			continue
		}
		if item.Status != "active" && item.Status != "next" && item.Status != "later" && item.Status != "blocked" && item.Status != "done" && item.Status != "dropped" {
			return Projection{}, fmt.Errorf("portfolio item status is unsupported")
		}
		if item.Uncertainty != "known" && item.Uncertainty != "range" && item.Uncertainty != "unknown" && item.Uncertainty != "unverified" {
			return Projection{}, fmt.Errorf("portfolio item uncertainty must be explicit")
		}
		if item.TargetDate != "" && !civilDate(item.TargetDate) {
			return Projection{}, fmt.Errorf("portfolio target must be a civil date")
		}
		if item.TargetHistory != nil && ((item.TargetHistory.First != "" && !civilDate(item.TargetHistory.First)) ||
			(item.TargetHistory.Current != "" && !civilDate(item.TargetHistory.Current)) || item.TargetHistory.Moves < 0 ||
			len(item.TargetHistory.Reason) > 500 || len(item.TargetHistory.Who) > 120) {
			return Projection{}, fmt.Errorf("portfolio target history is invalid")
		}
		if item.Forecast != nil && (!civilDate(item.Forecast.Low) || !civilDate(item.Forecast.High) || item.Forecast.High < item.Forecast.Low) {
			return Projection{}, fmt.Errorf("portfolio forecast range is invalid")
		}
		if item.Forecast != nil && (item.Uncertainty != "range" || strings.TrimSpace(item.Forecast.Basis) == "") {
			return Projection{}, fmt.Errorf("portfolio forecast range needs explicit uncertainty and basis")
		}
		if item.Uncertainty == "range" && item.Forecast == nil {
			return Projection{}, fmt.Errorf("range uncertainty needs a forecast range")
		}
		seenDeps := make(map[string]bool, len(item.DependsOn))
		for _, dep := range item.DependsOn {
			if !typedRef.MatchString(dep) || dep == item.Ref || seenDeps[dep] {
				return Projection{}, fmt.Errorf("portfolio dependencies must be unique typed references")
			}
			seenDeps[dep] = true
		}
	}
	return p, nil
}

// rejectDuplicateJSONKeys prevents encoding/json's normal last-value-wins
// behavior from making a contract field ambiguous. Unknown additive fields
// remain allowed for compatible evolution; only repeated keys are rejected.
func rejectDuplicateJSONKeys(data []byte) error {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	var value func() error
	value = func() error {
		token, err := dec.Token()
		if err != nil {
			return err
		}
		delim, isDelim := token.(json.Delim)
		if !isDelim {
			return nil
		}
		switch delim {
		case '{':
			seen := make(map[string]struct{})
			for dec.More() {
				keyToken, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := keyToken.(string)
				if !ok {
					return errors.New("object key is not a string")
				}
				if _, exists := seen[key]; exists {
					return fmt.Errorf("duplicate JSON object key %q", key)
				}
				seen[key] = struct{}{}
				if err := value(); err != nil {
					return err
				}
			}
			_, err = dec.Token()
			return err
		case '[':
			for dec.More() {
				if err := value(); err != nil {
					return err
				}
			}
			_, err = dec.Token()
			return err
		default:
			return fmt.Errorf("unexpected JSON delimiter %q", delim)
		}
	}
	if err := value(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing JSON value")
		}
		return err
	}
	return nil
}

func civilDate(v string) bool {
	d, err := time.Parse("2006-01-02", v)
	return err == nil && d.Format("2006-01-02") == v
}
