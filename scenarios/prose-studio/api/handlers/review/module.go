// Package review exposes Prose Studio's review ledger over HTTP: the copy Vrooli
// has written, each version's number and who decided it, what is still open, and
// the exact reader-facing text. It is a thin proxy over scripts/review_ledger.py,
// which owns the canonical reading of the shared deliverable records, so the
// studio, the assessment engine and the research climb cannot drift.
//
// The module records only verified operator verdicts, through the same shared
// writer; it never invents a judgement, approves a send or edits a draft.
package review

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"prose-studio/internal/module"
	"prose-studio/internal/prose"
	internal "prose-studio/internal/review"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/studioreview"
)

// Support wires the ledger helper and the owner directory that holds the copy.
type Support struct {
	Studio *prose.Studio
	Worker internal.Worker
	// Owner is the scenario storage entry that owns the reviewable copy.
	Owner        string
	SettingsPath string
	Scheduler    *studioreview.Service
}

var deliverableID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)

// aspectToken matches an aspect id: lowercase, as the declared vocabulary uses.
var aspectToken = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

var digestToken = regexp.MustCompile(`^[a-f0-9]{64}$`)

const maxVerdictBytes = 1 << 16

// Module mounts the review routes on the production router.
func Module(support *Support) module.Module {
	return module.Module{Name: "review", Mount: func(r *mux.Router) {
		if support == nil || support.Worker == nil || support.Owner == "" {
			return
		}
		m := http.NewServeMux()
		m.HandleFunc("GET /api/v1/review/settings", support.settings)
		m.HandleFunc("PUT /api/v1/review/settings", support.settings)
		m.HandleFunc("GET /api/v1/review/items", support.list)
		m.HandleFunc("GET /api/v1/review/items/{id}", support.show)
		m.HandleFunc("POST /api/v1/review/items/{id}/piece", support.piece)
		m.HandleFunc("POST /api/v1/review/items/{id}/verdict", support.verdict)
		m.HandleFunc("GET /api/v1/review/owners", support.owners)
		m.HandleFunc("POST /api/v1/review/items/{id}/flag", support.flag)
		r.PathPrefix("/api/v1/review/").Handler(m)
	}, Endpoints: Endpoints}
}

func (s *Support) list(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, "--owner", s.Owner, "list", "--json")
}

// owners returns the declared improvable owners a process-level finding may name.
func (s *Support) owners(w http.ResponseWriter, r *http.Request) {
	s.forward(w, r, "--owner", s.Owner, "owners", "--json")
}

func (s *Support) show(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !deliverableID.MatchString(id) {
		http.Error(w, "invalid deliverable id", http.StatusBadRequest)
		return
	}
	args := []string{"--owner", s.Owner, "show", id, "--json"}
	if version := r.URL.Query().Get("version"); version != "" {
		args = append(args, "--version="+version)
	}
	s.forward(w, r, args...)
}

func (s *Support) piece(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !deliverableID.MatchString(id) {
		http.Error(w, "invalid deliverable id", http.StatusBadRequest)
		return
	}
	if s.Studio == nil {
		http.Error(w, "Open the original in the review ledger. The writing desk is unavailable.", http.StatusServiceUnavailable)
		return
	}
	args := []string{"--owner", s.Owner, "show", id, "--json"}
	if version := r.URL.Query().Get("version"); version != "" {
		args = append(args, "--version="+version)
	}
	data, err := s.Worker(r.Context(), nil, args...)
	if err != nil {
		http.Error(w, workerMessage(data, err), http.StatusBadGateway)
		return
	}
	var item prose.ReviewCopy
	if json.Unmarshal(data, &item) != nil || item.ID != id || (r.URL.Query().Get("version") != "" && item.Version != r.URL.Query().Get("version")) {
		http.Error(w, "the review original could not be verified", http.StatusConflict)
		return
	}
	link, err := s.Studio.OpenReviewCopy(r.Context(), s.Owner, item)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(link)
}

// verdict records one verified operator verdict. The helper validates it against
// the shared rules, so a malformed verdict is refused rather than stored. The
// HTTP surface never accepts a critic identity or an unbound reading.
func (s *Support) verdict(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !deliverableID.MatchString(id) {
		http.Error(w, "invalid deliverable id", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxVerdictBytes))
	if err != nil {
		http.Error(w, "verdict too large", http.StatusRequestEntityTooLarge)
		return
	}
	if !validOperatorVerdict(body, id) {
		http.Error(w, "verdict must name the exact copy, version, ledger binding and operator reviewer", http.StatusBadRequest)
		return
	}
	data, err := s.Worker(r.Context(), bytes.NewReader(body), "--owner", s.Owner, "verdict", "--record", "-")
	if err != nil {
		http.Error(w, workerMessage(data, err), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

type verdictProbe struct {
	DeliverableID string `json:"deliverable_id"`
	Version       string `json:"version"`
	SHA256        string `json:"sha256"`
	Binding       string `json:"review_binding"`
	Judge         string `json:"judge"`
	Source        string `json:"source"`
}

func validOperatorVerdict(body []byte, id string) bool {
	var probe verdictProbe
	if json.Unmarshal(body, &probe) != nil {
		return false
	}
	if probe.DeliverableID != id || probe.Version == "" ||
		!digestToken.MatchString(probe.SHA256) || !digestToken.MatchString(probe.Binding) {
		return false
	}
	if probe.Judge != "" && probe.Judge != "operator" {
		return false
	}
	return probe.Source == "hub" || probe.Source == "operator-chat" || probe.Source == "operator-file"
}

// flagInput is the body of a related-work flag: the aspect the finding is about,
// the related deliverables it opens work on, and an optional severity and note.
type flagInput struct {
	SourceVersion  string            `json:"sourceVersion"`
	TargetVersions map[string]string `json:"targetVersions"`
	Aspect         string            `json:"aspect"`
	Targets        []string          `json:"targets"`
	Severity       string            `json:"severity"`
	Note           string            `json:"note"`
}

// flag records a related-work flag from the finding on this version to each named
// target. It carries no score; it opens work on the targets until each is
// independently assessed for the aspect or dismissed. The source is the version in
// the path, so the flag can never name a different origin than the review showed.
func (s *Support) flag(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !deliverableID.MatchString(id) {
		http.Error(w, "invalid deliverable id", http.StatusBadRequest)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxVerdictBytes))
	if err != nil {
		http.Error(w, "flag too large", http.StatusRequestEntityTooLarge)
		return
	}
	var input flagInput
	if err := json.Unmarshal(body, &input); err != nil {
		http.Error(w, "flag body must be JSON", http.StatusBadRequest)
		return
	}
	if !aspectToken.MatchString(input.Aspect) {
		http.Error(w, "flag must name a lowercase aspect", http.StatusBadRequest)
		return
	}
	args, err := input.flagArguments(s.Owner, id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	switch input.Severity {
	case "low", "medium", "high":
		args = append(args, "--severity", input.Severity)
	case "":
	default:
		http.Error(w, "severity must be low, medium or high", http.StatusBadRequest)
		return
	}
	if input.Note != "" {
		args = append(args, "--note", input.Note)
	}
	s.forward(w, r, args...)
}

// forward streams the helper's JSON to the client, mapping a helper failure to a
// 502 with the helper's own message.
func (s *Support) forward(w http.ResponseWriter, r *http.Request, args ...string) {
	data, err := s.Worker(r.Context(), nil, args...)
	if err != nil {
		http.Error(w, workerMessage(data, err), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func workerMessage(data []byte, err error) string {
	if trimmed := strings.TrimSpace(string(data)); trimmed != "" {
		return trimmed
	}
	return err.Error()
}

// OwnerFromDataDir is the reviewable-copy owner below the scenario's data root.
func OwnerFromDataDir(dataDir string) string {
	return filepath.Join(dataDir, "outreach")
}

func (input flagInput) flagArguments(owner, id string) ([]string, error) {
	seen := map[string]bool{}
	args := []string{"--owner", owner, "flag", "--from", id, "--aspect", input.Aspect}
	for _, target := range input.Targets {
		if !deliverableID.MatchString(target) || target == id || seen[target] {
			continue
		}
		seen[target] = true
		args = append(args, "--to", target)
	}
	if len(seen) == 0 {
		return nil, errors.New("flag must name at least one other deliverable")
	}

	return input.withVersions(args, seen)
}
func (input flagInput) withVersions(args []string, seen map[string]bool) ([]string, error) {
	if input.SourceVersion != "" || input.TargetVersions != nil {
		if input.SourceVersion == "" || len(seen) != len(input.TargetVersions) {
			return nil, errors.New("choose exact versions for the original and related drafts")
		}
		for target := range seen {
			if input.TargetVersions[target] == "" {
				return nil, errors.New("choose a version for each related draft")
			}
		}
		versions, _ := json.Marshal(input.TargetVersions)
		args = append(args, "--source-version="+input.SourceVersion, "--target-versions="+string(versions))
	}
	return args, nil
}
