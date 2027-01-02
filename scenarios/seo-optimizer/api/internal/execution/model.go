// Package execution freezes selected work and runs private checks. A model
// response is never evidence that a visitor interaction passed.
package execution

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

type Task struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Check       string `json:"check,omitempty"`
	Source      string `json:"source,omitempty"`
}
type Brief struct {
	ProjectID string `json:"projectId"`
	CaptureID string `json:"captureId,omitempty"`
	Goal      string `json:"goal"`
	Note      string `json:"note"`
	Tasks     []Task `json:"tasks"`
}
type Review struct {
	Brief
	ReviewID  string    `json:"reviewId"`
	URL       string    `json:"url"`
	Revision  int64     `json:"revision"`
	ExpiresAt time.Time `json:"expiresAt"`
	Effects   []string  `json:"effects"`
	Limits    string    `json:"limits"`
	Runner    string    `json:"runner"`
	SignInURL string    `json:"signInUrl,omitempty"`
	// A salted subject digest links launch and reconnection to the reviewer.
	MissingScopes bool       `json:"missingScopes,omitempty"`
	Reviewer      string     `json:"reviewer,omitempty"`
	Candidate     *Candidate `json:"candidate,omitempty"`
}
type Start struct {
	ProjectID string   `json:"projectId"`
	ReviewID  string   `json:"reviewId"`
	RequestID string   `json:"requestId"`
	Revision  int64    `json:"revision"`
	Effects   []string `json:"effects"`
}
type Item struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
	Artifact string `json:"artifact,omitempty"`
	Check    string `json:"check,omitempty"`
}
type Event struct {
	Sequence int       `json:"sequence"`
	State    string    `json:"state"`
	Message  string    `json:"message"`
	ItemID   string    `json:"itemId,omitempty"`
	At       time.Time `json:"at"`
}
type Batch struct {
	BatchID    string     `json:"batchId"`
	ProjectID  string     `json:"projectId"`
	State      string     `json:"state"`
	Items      []Item     `json:"items"`
	Effects    []string   `json:"effects"`
	Events     []Event    `json:"events"`
	ExpiresAt  time.Time  `json:"expiresAt"`
	Candidate  *Candidate `json:"candidate,omitempty"`
	RunID      string     `json:"runId,omitempty"`
	ReviewURL  string     `json:"reviewUrl,omitempty"`
	SignInURL  string     `json:"signInUrl,omitempty"`
	OwnerState string     `json:"ownerState,omitempty"`
	Progress   int32      `json:"progress,omitempty"`
}

var sensitive = regexp.MustCompile(`(?i)(-----BEGIN [^-]*PRIVATE KEY|bearer\s+\S+|(?:password|api[_-]?key|access[_-]?token|secret)\s*[:=]\s*\S+|https?://[^ /]+@)`)

func (b Brief) Valid() bool {
	if len(b.Tasks) < 1 || len(b.Tasks) > 32 || len(b.Goal) > 1000 || len(b.Note) > 2000 || len(b.CaptureID) > 120 {
		return false
	}
	data, _ := json.Marshal(b)
	if sensitive.Match(data) {
		return false
	}
	seen := map[string]bool{}
	for _, t := range b.Tasks {
		if strings.TrimSpace(t.Title) == "" || len(t.Title) > 512 || len(t.Description) > 2000 || len(t.Check) > 1000 || len(t.Source) > 512 || strings.TrimSpace(t.ID) == "" || len(t.ID) > 200 || seen[t.ID] {
			return false
		}
		seen[t.ID] = true
	}
	return true
}

var ErrConflict = errors.New("The selection, evidence or permissions changed. Review access again.")

func (s Start) Validate(r Review, revision int64) error {
	if s.ProjectID != r.ProjectID || s.ReviewID != r.ReviewID || r.Revision != revision || s.Revision != revision || time.Now().After(r.ExpiresAt) || len(s.Effects) == 0 {
		return ErrConflict
	}
	for i, e := range s.Effects {
		if !slices.Contains(r.Effects, e) || slices.Contains(s.Effects[:i], e) || e == "test" && !slices.Contains(s.Effects, "patch") {
			return ErrConflict
		}
	}
	return nil
}
func Digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }
func (b *Batch) Record(state, id, msg string) {
	if len(b.Events) > 0 {
		last := b.Events[len(b.Events)-1]
		if last.State == state && last.ItemID == id && last.Message == msg {
			return
		}
	}
	b.Events = append(b.Events, Event{len(b.Events) + 1, state, msg, id, time.Now().UTC()})
}
func (b Batch) Has(effect string) bool { return slices.Contains(b.Effects, effect) }
func (b Batch) Active() bool {
	return slices.Contains([]string{"queued", "running", "reconciling", "stopping"}, b.State)
}
func (b *Batch) Finish(state string) {
	b.State = state
	for i := range b.Items {
		item := &b.Items[i]
		if item.State == "queued" || item.State == "running" {
			item.State = state
			item.Detail = "No verified change. Review this task again."
			if state == "completed" {
				item.State = "review"
				item.Detail = "Review the result in Agent Manager. No visitor result is inferred."
			}
			if state == "stopped" {
				item.Detail = "Stopped before a result was confirmed."
			}
		}
		if state == "completed" && (item.State == "blocked" || item.State == "failed") {
			b.State = "partial"
		}
	}
	b.Record(b.State, "", "Private work "+b.State+". No live changes.")
}
func (b *Batch) Prepare(r Review) {
	for i, t := range r.Tasks {
		item := &b.Items[i]
		if item.State != "queued" {
			continue
		}
		if b.Has("draft") {
			u, _ := url.Parse(r.URL)
			item.State = "drafted"
			item.Detail = "Private brief ready for review."
			check := t.Check
			if check == "" {
				check = "Record the visitor action, expected destination and visible result before and after the change."
			}
			item.Artifact = strings.Join([]string{t.Title, u.Redacted(), "Visitor goal: " + r.Goal, t.Description, r.Note, "Check: " + check}, "\n")
			item.Check = check
		}
		if b.Has("patch") && b.Candidate != nil {
			for _, change := range b.Candidate.Changes {
				if change.TaskID != item.ID {
					continue
				}
				item.Artifact += fmt.Sprintf("\n%s → %s", change.From, change.To)
				item.State = "prepared"
				item.Detail = "Private replacement ready. Live behavior remains unverified."
			}
		}
		if item.State == "queued" {
			if b.Has("agent") {
				item.State = "running"
				item.Detail = "Awaiting Agent Manager."
			} else {
				item.State = "blocked"
				item.Detail = "No matching permitted change. Review access or refresh evidence."
			}
		}
		b.Record(item.State, item.ID, item.Detail)
	}
}
