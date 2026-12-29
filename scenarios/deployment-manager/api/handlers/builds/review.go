package builds

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
)

func (h *Handler) RegisterReview(r *mux.Router) {
	r.HandleFunc(route+"/{id}/review/{key:build-[a-f0-9]{64}}", h.readDecision).Methods("GET")
	r.HandleFunc(route+"/{id}/review", h.review).Methods("POST")
	r.HandleFunc("/api/v1/build-pauses/{app}", h.phasePauses).Methods("GET", "POST")
}

// A decision retains local validation evidence privately. Release notes are
// customer-facing. The release operation stores the decision key instead.
// This record cannot authorize publication or satisfy a readiness criterion.
type reviewDecision struct {
	Platforms []string  `json:"platforms,omitempty"`
	Key       string    `json:"key"`
	Review    string    `json:"review"`
	Build     Build     `json:"build"`
	Accepted  bool      `json:"accepted"`
	Subject   string    `json:"subject"`
	At        time.Time `json:"at"`
}

func (h *Handler) review(w http.ResponseWriter, r *http.Request) {
	if authz.RequireReleaseDecision(r.Context()) != nil {
		shared.JSONError(w, "A release operator must confirm these results.", 403)
		return
	}
	var input reviewInput
	if !input.decode(w, r) {
		shared.JSONError(w, "A candidate review is required.", 400)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	run, ok := h.reviewBuild(w, mux.Vars(r)["id"], input)
	if !ok {
		return
	}
	actor, _ := identity.PrincipalFromContext(r.Context())
	key := fmt.Sprintf("build-%x", sha256.Sum256([]byte(run.ID+"\n"+input.Review)))
	record := reviewDecision{Key: key, Review: input.Review, Build: run, Platforms: input.Platforms, Accepted: input.Accepted, Subject: actor.Subject, At: time.Now().UTC()}
	h.saveDecision(w, record)
}

type reviewInput struct {
	Platforms []string
	Review    string
	Digest    string
	Accepted  bool
}

// Older clients reviewed every target. An explicit list narrows the decision
// to desktop downloads without losing the original build or shared checks.
func (q *reviewInput) decode(w http.ResponseWriter, r *http.Request) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	return d.Decode(q) == nil && d.Decode(new(any)) == io.EOF && strings.TrimSpace(q.Review) != "" && (q.Platforms == nil || len(q.Platforms) > 0)
}

func (h *Handler) reviewBuild(w http.ResponseWriter, id string, input reviewInput) (Build, bool) {
	run, err := h.Get(id)
	if err != nil || run.FinishedAt == nil || run.Commit == "" {
		shared.JSONError(w, "Choose a finished build with a source revision.", 409)
		return Build{}, false
	}
	if input.Digest != run.Digest {
		shared.JSONError(w, "The build results changed. Reload before deciding.", 409)
		return Build{}, false
	}
	scope := run
	if input.Platforms != nil {
		if !validDownloads(run.Platforms, input.Platforms) {
			shared.JSONError(w, "Select desktop packages from this build.", 409)
			return Build{}, false
		}
		scope.Platforms = input.Platforms
	}
	needsAcceptance, ready := reviewable(scope)
	if !ready || needsAcceptance && !input.Accepted {
		shared.JSONError(w, "Complete packaging and acknowledge outstanding checks first.", 409)
		return Build{}, false
	}
	return run, true
}

func (h *Handler) saveDecision(w http.ResponseWriter, record reviewDecision) {
	key := record.Key
	path := filepath.Join(h.dir, "reviews", key+".json")
	if data, err := h.readRecord(filepath.Join("reviews", key+".json")); err == nil {
		var saved reviewDecision
		if json.Unmarshal(data, &saved) != nil || !saved.matches(record) {
			shared.JSONError(w, "A prior decision exists for different results. Check release history before starting a new build.", 409)
			return
		}
	} else if !os.IsNotExist(err) {
		shared.JSONError(w, "Couldn’t read saved decision.", 500)
		return
	} else {
		data, err := json.Marshal(record)
		if err != nil || storage.WriteFileAtomic(path, data, 0600) != nil {
			shared.JSONError(w, "Couldn’t save release decision.", 500)
			return
		}
	}
	shared.JSONOK(w, map[string]string{"key": key})
}

func (d reviewDecision) matches(other reviewDecision) bool {
	return slices.Equal(d.downloads(), other.downloads()) && d.Accepted == other.Accepted &&
		d.Key == other.Key && d.Review == other.Review && d.Build.ID == other.Build.ID && d.Build.Digest == other.Build.Digest
}

func (d reviewDecision) downloads() []string {
	if d.Platforms == nil {
		return d.Build.Platforms
	}
	return d.Platforms
}

func suitePassed(t BuildTrack) bool {
	if t.State != "completed" || t.JobID == "" {
		return false
	}
	for _, step := range t.Steps {
		if step.State != "completed" {
			return false
		}
	}
	return true
}

func validDownloads(plan, selected []string) bool {
	seen := map[string]bool{}
	for _, id := range selected {
		if !desktop(id) || seen[id] || !slices.Contains(plan, id) {
			return false
		}
		seen[id] = true
	}
	return len(selected) > 0
}

func reviewable(run Build) (needsAcceptance, ready bool) {
	needsAcceptance = slices.ContainsFunc(run.Platforms, func(id string) bool { return slices.Contains(run.Gaps, id) })
	packed := map[string]bool{}
	hasSuite := false
	for _, t := range run.Tracks {
		if t.ID == "test-genie" {
			hasSuite = true
			needsAcceptance = needsAcceptance || !suitePassed(t)
		} else {
			packed[t.ID] = t.State == "completed" && len(t.Artifacts) > 0
		}
	}
	for _, p := range run.Platforms {
		if !packed[p] {
			return needsAcceptance, false
		}
	}
	return needsAcceptance || !hasSuite, len(run.Platforms) > 0
}

func (h *Handler) readDecision(w http.ResponseWriter, r *http.Request) {
	if authz.RequireRead(r.Context()) != nil {
		shared.JSONError(w, "Deployment read access required", 403)
		return
	}
	key := mux.Vars(r)["key"]
	var record reviewDecision
	data, err := h.readRecord(filepath.Join("reviews", key+".json"))
	if h.dir == "" || err != nil || json.Unmarshal(data, &record) != nil || record.Build.ID != mux.Vars(r)["id"] || record.Key != key {
		shared.JSONError(w, "Release decision unavailable.", 404)
		return
	}
	shared.JSONOK(w, record)
}
