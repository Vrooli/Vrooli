package agentpolicy

import (
	"crypto/rand"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	maxReviews   = 100
	reviewWindow = 10 * time.Minute
)

// A local review cannot grant an installation capability. Restarting the API
// discards decisions. All callers receive copies so network I/O never holds
// the inbox lock or observes a concurrent decision.
type review struct {
	ID       string    `json:"id"`
	Run      string    `json:"run"`
	Subject  string    `json:"subject"`
	Action   string    `json:"action"`
	Deadline time.Time `json:"deadline"`
	state    string
}
type inbox struct {
	mu    sync.Mutex
	items map[string]*review
	now   func() time.Time
}

func newInbox() *inbox { return &inbox{items: map[string]*review{}, now: time.Now} }

// Call under the inbox lock. Denials and reusable read decisions expire on
// the same schedule as pending requests, measured from first submission.
func (i *inbox) prune(now time.Time) {
	for key, item := range i.items {
		if !now.Before(item.Deadline) {
			delete(i.items, key)
		}
	}
}

// claim atomically consumes a successful write decision before dispatch,
// including when the downstream handler later fails. Only reads can repeat.
func (i *inbox) claim(key, run string, op operation) (review, bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	now := i.now()
	i.prune(now)
	item := i.items[key]
	if item == nil {
		if len(i.items) >= maxReviews {
			return review{}, false
		}
		label := permissions[op.keys[len(op.keys)-1]].label
		if op.locked {
			label += " · protected guide"
		}
		item = &review{ID: rand.Text(), Run: run, Action: label, Subject: op.subject, Deadline: now.Add(reviewWindow)}
		i.items[key] = item
	}
	if item.state == "allow" && (len(op.keys) != 1 || op.keys[0] != read) {
		delete(i.items, key)
	}
	return *item, true
}

func (i *inbox) pending() []review {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.prune(i.now())
	pending := []review{}
	for _, item := range i.items {
		if item.state == "" {
			pending = append(pending, *item)
		}
	}
	slices.SortFunc(pending, func(a, b review) int {
		if order := a.Deadline.Compare(b.Deadline); order != 0 {
			return order
		}
		return strings.Compare(a.ID, b.ID)
	})
	return pending
}

func (i *inbox) decide(id, decision string) bool {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.prune(i.now())
	for _, item := range i.items {
		if item.ID == id && item.state == "" {
			item.state = decision
			return true
		}
	}
	return false
}
