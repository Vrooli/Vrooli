package agentpolicy

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A local review can only relax an explicit workspace preference. It cannot
// grant an installation capability. Restarting discards pending decisions.
type review struct {
	ID       string    `json:"id"`
	Run      string    `json:"run"`
	Subject  string    `json:"subject"`
	Action   string    `json:"action"`
	Deadline time.Time `json:"deadline"`
	state    string
}
type inbox struct {
	sync.Mutex
	items map[string]*review
	now   func() time.Time
}

func newInbox() *inbox { return &inbox{items: map[string]*review{}, now: time.Now} }
func (i *inbox) prune() {
	now := i.now()
	for key, item := range i.items {
		if !now.Before(item.Deadline) {
			delete(i.items, key)
		}
	}
}
func (i *inbox) check(w http.ResponseWriter, key, run string, op operation) bool {
	i.Lock()
	defer i.Unlock()
	i.prune()
	item := i.items[key]
	if item == nil {
		if len(i.items) >= 100 {
			refuse(w, 429, "Too many agent requests are waiting for review.")
			return false
		}
		label := permissions[op.keys[len(op.keys)-1]].label
		if op.locked {
			label += " · protected guide"
		}
		item = &review{ID: rand.Text(), Run: run, Action: label, Subject: op.subject, Deadline: i.now().Add(10 * time.Minute)}
		i.items[key] = item
	}
	switch item.state {
	case "allow":
		// Several consecutive CLI steps can need the same read. Writes always
		// consume the decision before dispatch, including failed attempts.
		if op.keys[0] != read {
			delete(i.items, key)
		}
		return true
	case "deny":
		refuse(w, 403, "The operator declined this request.")
	default:
		refuse(w, 428, "Review "+item.ID+" in Settings → Agents and connections, then retry the same operation.")
	}
	return false
}
func (i *inbox) handle(w http.ResponseWriter, r *http.Request, route string) {
	i.Lock()
	defer i.Unlock()
	i.prune()
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if route == requests && r.Method == "GET" {
		pending := []*review{}
		for _, item := range i.items {
			if item.state == "" {
				pending = append(pending, item)
			}
		}
		json.NewEncoder(w).Encode(pending)
		return
	}
	i.decide(w, r, route)
}

// decide runs under the inbox lock so only one operator can resolve a request.
func (i *inbox) decide(w http.ResponseWriter, r *http.Request, route string) {
	id, decision, ok := strings.Cut(strings.TrimPrefix(route, requests+"/"), "/")
	if !ok || r.Method != "POST" || (decision != "allow" && decision != "deny") || r.Header.Get("Content-Type") != "application/json" {
		refuse(w, 400, "Invalid review decision.")
		return
	}
	for _, item := range i.items {
		if item.ID == id && item.state == "" {
			item.state = decision
			json.NewEncoder(w).Encode(document{"decision": decision})
			return
		}
	}
	refuse(w, 404, "This request was already reviewed or expired.")
}
