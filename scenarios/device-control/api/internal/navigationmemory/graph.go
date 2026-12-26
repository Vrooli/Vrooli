// Package navigationmemory stores semantic screen transitions and plans
// deterministic routes through previously observed device screens.
package navigationmemory

import (
	"context"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

//go:embed schema.sql
var schema string

func Schema() string { return schema }

// Fingerprint identifies a screen from stable, non-editable accessibility
// semantics. Bounds and volatile focus are excluded so minor layout shifts do
// not fragment memory; selection is retained because it changes D-pad context.
func Fingerprint(snapshot strategy.SemanticSnapshot) string {
	// A truncated hierarchy is not a complete screen identity. Reusing its
	// fingerprint could replay an edge learned from a different hidden portion
	// of the UI that happened to share the same visible prefix.
	if snapshot.Truncated {
		return ""
	}
	parts := make([]string, 0, len(snapshot.Elements))
	for _, element := range snapshot.Elements {
		if element.Editable {
			continue
		}
		if strings.TrimSpace(element.ResourceID) == "" && strings.TrimSpace(element.Class) == "" && strings.TrimSpace(element.Text) == "" && strings.TrimSpace(element.Description) == "" {
			continue
		}
		stable := strings.Join([]string{
			element.ResourceID, element.Class, element.Text, element.Description,
		}, "\x1f")
		// Trait flags without a stable semantic anchor describe many unrelated
		// unlabeled nodes identically. Do not let an empty or fully redacted
		// hierarchy collapse onto one replayable screen identity.
		identity := stable + fmt.Sprintf("\x1fclick=%t;focusable=%t;scroll=%t;enabled=%t", element.Clickable, element.Focusable, element.Scrollable, element.Enabled)
		if element.Selected != nil {
			identity += fmt.Sprintf(";selected=%t", *element.Selected)
		}
		if element.Checked != nil {
			identity += fmt.Sprintf(";checked=%t", *element.Checked)
		}
		parts = append(parts, identity)
	}
	if len(parts) == 0 {
		return ""
	}
	sort.Strings(parts)
	hash := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(hash[:])
}

// ComparisonFingerprint is a source-independent key for pairing measurement
// rows across semantic transports. It retains privacy-safe visible anchors and
// state that can change their meaning, while ignoring source labels, class-only
// wrappers, duplicate serialized nodes, layout, focus, unlabelled structural
// wrappers, and non-actionable resource-ID-only nodes that one transport may
// omit.
// It is deliberately separate from Fingerprint: navigation replay uses the
// stronger identity above and must not silently adopt this looser equivalence.
func ComparisonFingerprint(snapshot strategy.SemanticSnapshot) string {
	return SummarizeComparisonAnchors(snapshot, nil).Fingerprint
}

func normalizedSemanticAnchor(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

// Transition records one observed, reversible semantic action between two
// screen fingerprints. It deliberately excludes coordinate and destructive
// actions from automatic replay.
type Transition struct {
	From      string `json:"from"`
	Action    string `json:"action"`
	Target    string `json:"target"`
	To        string `json:"to"`
	Evidence  string `json:"evidence"`
	Confirmed bool   `json:"confirmed"`
}

// Graph is an immutable snapshot suitable for concurrent route planning.
type Graph struct {
	adjacency map[string][]Transition
}

// GoalPlanner is a read-only graph snapshot for one device/task goal. Loading
// it once per agent run avoids repeating durable-store queries for every edge
// while the run advances through freshly observed screens.
type GoalPlanner struct {
	graph Graph
	goals map[string]bool
}

// DB is the small SQLite surface needed by the navigation-memory repository.
type DB interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type Store struct{ db DB }

func NewStore(db DB) Store { return Store{db: db} }

// Record persists only confirmed reversible transitions with evidence. A
// repeated edge refreshes its evidence timestamp rather than growing copies.
func (s Store) Record(ctx context.Context, deviceID string, edge Transition, observedAt time.Time) error {
	if strings.TrimSpace(deviceID) == "" || !edge.Confirmed || edge.From == "" || edge.To == "" || edge.Target == "" || strings.TrimSpace(edge.Evidence) == "" || !reversible(edge.Action) {
		return fmt.Errorf("navigation transition is incomplete, unconfirmed, or not safely replayable")
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO device_navigation_transitions
  (device_id, from_fingerprint, action, target, to_fingerprint, evidence, observed_at_ms, confirmed)
VALUES (?, ?, ?, ?, ?, ?, ?, 1)
ON CONFLICT(device_id, from_fingerprint, action, target, to_fingerprint)
DO UPDATE SET evidence = excluded.evidence, observed_at_ms = excluded.observed_at_ms, confirmed = 1`,
		deviceID, edge.From, edge.Action, edge.Target, edge.To, edge.Evidence, observedAt.UnixMilli())
	return err
}

// Load returns the newest bounded set of confirmed edges for one exact device.
func (s Store) Load(ctx context.Context, deviceID string, limit int) ([]Transition, error) {
	if limit <= 0 || limit > 10000 {
		limit = 2000
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT from_fingerprint, action, target, to_fingerprint, evidence, confirmed
FROM device_navigation_transitions
WHERE device_id = ?
ORDER BY observed_at_ms DESC, sequence DESC LIMIT ?`, deviceID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make([]Transition, 0)
	for rows.Next() {
		var edge Transition
		if err := rows.Scan(&edge.From, &edge.Action, &edge.Target, &edge.To, &edge.Evidence, &edge.Confirmed); err != nil {
			return nil, err
		}
		result = append(result, edge)
	}
	return result, rows.Err()
}

// RecordVerifiedGoal associates a stable task/goal key with an observed
// terminal screen only after the caller independently verified its typed
// assertion. Evidence is an opaque local receipt reference, never screen text.
func (s Store) RecordVerifiedGoal(ctx context.Context, deviceID, goalKey string, terminal strategy.SemanticSnapshot, evidence string, observedAt time.Time) error {
	deviceID, goalKey, evidence = strings.TrimSpace(deviceID), strings.TrimSpace(goalKey), strings.TrimSpace(evidence)
	fingerprint := Fingerprint(terminal)
	if deviceID == "" || goalKey == "" || evidence == "" || terminal.Truncated || len(terminal.Elements) == 0 || fingerprint == "" {
		return fmt.Errorf("verified goal screen requires device, goal key, semantics, and evidence reference")
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO device_navigation_goal_screens (device_id, goal_key, screen_fingerprint, evidence, observed_at_ms)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(device_id, goal_key, screen_fingerprint)
DO UPDATE SET evidence = excluded.evidence, observed_at_ms = excluded.observed_at_ms`,
		deviceID, goalKey, fingerprint, evidence, observedAt.UnixMilli())
	return err
}

func (s Store) GoalScreens(ctx context.Context, deviceID, goalKey string, limit int) (map[string]bool, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT screen_fingerprint FROM device_navigation_goal_screens
WHERE device_id = ? AND goal_key = ?
ORDER BY observed_at_ms DESC LIMIT ?`, deviceID, goalKey, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	goals := make(map[string]bool)
	for rows.Next() {
		var fingerprint string
		if err := rows.Scan(&fingerprint); err != nil {
			return nil, err
		}
		goals[fingerprint] = true
	}
	return goals, rows.Err()
}

// LoadGoalPlanner reads the bounded graph and exact goal destinations once so
// callers can plan multiple turns without paying a database scan per edge.
func (s Store) LoadGoalPlanner(ctx context.Context, deviceID, goalKey string) (GoalPlanner, bool, error) {
	goals, err := s.GoalScreens(ctx, deviceID, goalKey, 20)
	if err != nil {
		return GoalPlanner{}, false, err
	}
	if len(goals) == 0 {
		return GoalPlanner{}, false, nil
	}
	transitions, err := s.Load(ctx, deviceID, 2000)
	if err != nil {
		return GoalPlanner{}, false, err
	}
	return NewGoalPlanner(transitions, goals), true, nil
}

func New(transitions []Transition) Graph {
	g := Graph{adjacency: make(map[string][]Transition)}
	valid := make([]Transition, 0, len(transitions))
	destinations := make(map[transitionChoice]map[string]struct{})
	for _, edge := range transitions {
		if !edge.Confirmed || edge.From == "" || edge.To == "" || edge.Target == "" || strings.TrimSpace(edge.Evidence) == "" || !reversible(edge.Action) {
			continue
		}
		valid = append(valid, edge)
		choice := transitionChoiceFor(edge)
		if destinations[choice] == nil {
			destinations[choice] = make(map[string]struct{})
		}
		destinations[choice][edge.To] = struct{}{}
	}
	for _, edge := range valid {
		choice := transitionChoiceFor(edge)
		if len(destinations[choice]) > 1 {
			// The same visible action has led to different screens. Its result
			// depends on unrepresented context, so it is not safe to replay.
			continue
		}
		g.adjacency[edge.From] = append(g.adjacency[edge.From], edge)
	}
	for from := range g.adjacency {
		sort.Slice(g.adjacency[from], func(i, j int) bool {
			a, b := g.adjacency[from][i], g.adjacency[from][j]
			if a.Action != b.Action {
				return a.Action < b.Action
			}
			if a.Target != b.Target {
				return a.Target < b.Target
			}
			if a.To != b.To {
				return a.To < b.To
			}
			return a.Evidence < b.Evidence
		})
	}
	return g
}

func NewGoalPlanner(transitions []Transition, goals map[string]bool) GoalPlanner {
	goalCopy := make(map[string]bool, len(goals))
	for fingerprint, enabled := range goals {
		if enabled && fingerprint != "" {
			goalCopy[fingerprint] = true
		}
	}
	return GoalPlanner{graph: New(transitions), goals: goalCopy}
}

// Route plans from a fresh semantic screen snapshot to a previously verified
// terminal screen using the planner's immutable graph snapshot.
func (p GoalPlanner) Route(snapshot strategy.SemanticSnapshot) ([]Transition, bool) {
	fingerprint := Fingerprint(snapshot)
	if fingerprint == "" {
		return nil, false
	}
	return p.graph.Route(fingerprint, p.goals)
}

type transitionChoice struct {
	from, action, target string
}

func transitionChoiceFor(edge Transition) transitionChoice {
	action := strings.ToLower(normalizedSemanticAnchor(edge.Action))
	if action == "tap" {
		// Both recorded action names compile to the same semantic-target actuation.
		action = "click"
	}
	return transitionChoice{from: edge.From, action: action, target: strings.ToLower(normalizedSemanticAnchor(edge.Target))}
}

// Route returns the shortest known route to any goal screen. Ties are stable
// by action and target; no model inference or device I/O occurs here.
func (g Graph) Route(from string, goals map[string]bool) ([]Transition, bool) {
	if from == "" || len(goals) == 0 {
		return nil, false
	}
	queue := []string{from}
	previous := map[string]Transition{}
	seen := map[string]bool{from: true}
	goal := ""
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if goals[current] {
			goal = current
			break
		}
		for _, edge := range g.adjacency[current] {
			if seen[edge.To] {
				continue
			}
			seen[edge.To] = true
			previous[edge.To] = edge
			queue = append(queue, edge.To)
		}
	}
	if goal == "" {
		return nil, false
	}
	path := make([]Transition, 0)
	for goal != from {
		edge, ok := previous[goal]
		if !ok {
			return nil, false
		}
		path = append(path, edge)
		goal = edge.From
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path, true
}

func reversible(action string) bool {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "tap", "click", "dpad_up", "dpad_down", "dpad_left", "dpad_right", "back", "home", "scroll_forward", "scroll_backward":
		return true
	default:
		return false
	}
}
