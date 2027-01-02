package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"seo-optimizer-api/internal/capture"
	ex "seo-optimizer-api/internal/execution"
	"seo-optimizer-api/internal/settings"
	"seo-optimizer-api/internal/workspace"
)

type executionServer struct {
	db      *sql.DB
	workers chan struct{}
	cancels sync.Map
}

func registerExecutionRoutes(db *sql.DB) {
	s := &executionServer{db: db, workers: make(chan struct{}, 3)}
	for pattern, action := range map[string]string{"GET /history": "history", "POST /review": "review", "POST /start": "start", "GET /{id}": "read", "GET /{id}/candidate": "candidate", "POST /{id}/stop": "stop"} {
		method, path, _ := strings.Cut(pattern, " ")
		handler := func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			actor, ok := workspaceActor(w, r)
			if !ok {
				return
			}
			result, e := s.execute(w, r, actor, action)
			if e != nil {
				code, message := 500, "Could not save private work."
				switch {
				case errors.Is(e, sql.ErrNoRows):
					code, message = 404, "This project or run is unavailable."
				case errors.Is(e, ex.ErrConflict), errors.Is(e, workspace.ErrActive):
					code, message = 409, e.Error()
				case errors.Is(e, settings.ErrDenied), errors.Is(e, errReviewer):
					code, message = 403, e.Error()
				case errors.Is(e, errBrief):
					code, message = 400, e.Error()
				default:
					log.Printf("execution %s failed (%T)", action, e)
				}
				w.WriteHeader(code)
				result = map[string]string{"error": message}
			}
			// Resolve the link for this connection. A local link must never
			// be replayed to a tunnel client from a stored batch.
			if b, ok := result.(ex.Batch); ok && b.RunID != "" {
				ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
				defer cancel()
				if url, err := discovery.DefaultResolver().OwnerUIResolver(r)(ctx, "agent-manager"); err == nil && url != "" {
					if authn.FromThisComputer(r) {
						url = localOwnerURL(r, "agent-manager", "")
					}
					if url != "" {
						b.ReviewURL = strings.TrimRight(url, "/") + "/runs/" + b.RunID
					}
					result = b
				}
			}
			_ = json.NewEncoder(w).Encode(result)
		}
		http.HandleFunc(method+" /api/v1/execution"+path, requireSameOrigin(handler))
	}
}

// A host-only sign-in cookie is shared across ports but not between
// localhost and 127.0.0.1. Discover the port and preserve the browser host.
func signInURL(r *http.Request) string {
	if !workspaceAccessPolicy.trustedDevice || !authn.FromThisComputer(r) {
		return ""
	}
	return localOwnerURL(r, "scenario-authenticator", "/auth/login")
}
func localOwnerURL(r *http.Request, scenario, path string) string {
	browser := &url.URL{Host: discovery.ExternalHost(r)}
	host := browser.Hostname()
	if host != "localhost" && !net.ParseIP(host).IsLoopback() {
		return ""
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	port, e := discovery.DefaultResolver().ResolveScenarioPort(ctx, scenario, discovery.UIPortKey)
	if e != nil || port < 1 || port > 65535 {
		return ""
	}
	u := url.URL{Scheme: "http", Host: net.JoinHostPort(host, strconv.Itoa(port)), Path: path}
	return u.String()
}

var errReviewer = errors.New("Sign in as the owner who reviewed this run, with Agent Manager read and write access.")
var errBrief = errors.New("Select 1–32 distinct tasks, omit credentials and check the project and brief.")

func (s *executionServer) execute(w http.ResponseWriter, r *http.Request, actor, action string) (any, error) {
	ctx := r.Context()
	var brief ex.Brief
	var start ex.Start
	var stop struct {
		ProjectID string `json:"projectId"`
	}
	project := r.URL.Query().Get("projectId")
	if r.Method == "POST" {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
		d.DisallowUnknownFields()
		var input any
		switch action {
		case "review":
			input = &brief
		case "start":
			input = &start
		case "stop":
			input = &stop
		}
		if d.Decode(input) != nil || d.Decode(new(any)) != io.EOF {
			return nil, errBrief
		}
		switch action {
		case "review":
			project = brief.ProjectID
		case "start":
			project = start.ProjectID
		case "stop":
			project = stop.ProjectID
		}
	}
	if action == "review" && !brief.Valid() {
		return nil, errBrief
	}
	var owner *ex.Owner
	var ownerError error
	if action == "review" || action == "start" && slices.Contains(start.Effects, "agent") {
		owner, ownerError = ex.Supervised(r, workspaceAccessPolicy.auth, actor, true, false)
	} else if action == "stop" {
		owner, ownerError = ex.Supervised(r, workspaceAccessPolicy.auth, actor, false, true)
	}
	tx, p, e := workspace.Begin(ctx, s.db, actor, project)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	scope := ex.Scope{Tx: tx, Actor: actor, Project: p}
	if action == "history" {
		return scope.Recent(ctx)
	}
	if action == "review" {
		policy, _, e := settings.ReadPolicy(ctx, tx, p)
		if e != nil {
			return nil, e
		}
		if !policy.Allows(settings.Investigate) {
			return nil, settings.ErrDenied
		}
		review := ex.Review{Effects: []string{}, Brief: brief, URL: p.URL, Revision: p.Revision, ReviewID: uuid.NewString(), ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
			Limits: "One run · 10 minutes · no publication, workspace writes or funded services. Protected investigation uses at most 8 turns and 30,000 weighted tokens.",
			Runner: "Private checks run locally. Sign in with Agent Manager access for protected investigation."}
		if policy.Allows(settings.Draft) {
			review.Effects = []string{"draft"}
			if report, raw, ok := capture.Lookup(brief.CaptureID); ok && report.Actor == actor && report.ProjectID == project && report.URL == p.URL {
				review.URL = report.URL
				var links []ex.Link
				for _, l := range report.Links {
					links = append(links, ex.Link{Href: l.Href, Status: l.Status})
				}
				review.Candidate = ex.Propose(raw, report.URL, brief.Tasks, links)
				if review.Candidate != nil {
					review.Effects = append(review.Effects, "patch")
					if policy.Allows(settings.Browser) {
						review.Effects = append(review.Effects, "test")
					}
				}
			}
		}
		if owner != nil {
			review.Runner = "Agent Manager checks protected runner availability at launch. Private checks run independently."
			review.Effects = append(review.Effects, "agent")
			review.Reviewer = owner.Reviewer(review.ReviewID)
		} else if errors.Is(ownerError, authn.ErrCapability) {
			review.Runner = "This account needs Agent Manager read and write access. After the owner grants access, sign in again."
			review.MissingScopes = true
		} else if !errors.Is(ownerError, authn.ErrHumanRequired) {
			review.Runner = "Agent Manager is unavailable. Recheck access when it’s running."
		}
		if e = scope.SaveReview(ctx, review); e != nil {
			return nil, e
		}
		if e = tx.Commit(); e != nil {
			return nil, e
		}
		review.Reviewer = ""
		if owner == nil && (errors.Is(ownerError, authn.ErrHumanRequired) || review.MissingScopes) && actor == "trusted-device" {
			review.SignInURL = signInURL(r)
			if review.SignInURL != "" && !review.MissingScopes {
				review.Runner = "For a protected agent, sign in as the installation owner in a new tab, then check access here."
			}
		}
		return review, nil
	}
	var lease ex.Lease
	launch := action == "start"
	if launch {
		var fresh bool
		lease, fresh, e = scope.Reserve(ctx, start)
		if e != nil {
			return nil, e
		}
		if !fresh {
			return lease.Batch, nil
		}
		if lease.Has("agent") && (owner == nil || lease.Review.Reviewer != owner.Reviewer(lease.Review.ReviewID)) {
			return nil, errReviewer
		}
		if lease.Has("patch") {
			report, raw, ok := capture.Lookup(lease.Review.CaptureID)
			if !ok || report.Actor != actor || report.ProjectID != project || report.URL != p.URL || lease.Candidate == nil || ex.Digest(raw) != lease.Candidate.BaseDigest {
				return nil, ex.ErrConflict
			}
		}
	} else {
		lease, e = scope.Load(ctx, r.PathValue("id"))
		// No history is an ordinary first visit. Do not hide an inaccessible
		// project, a missing candidate or a stale batch link behind this case.
		if action == "read" && r.PathValue("id") == "latest" && errors.Is(e, sql.ErrNoRows) {
			return nil, nil
		}
		if e != nil {
			return nil, e
		}
		if action == "candidate" {
			if lease.Candidate == nil {
				return nil, sql.ErrNoRows
			}
			return lease.Candidate, nil
		}
		if !lease.Active() {
			return lease.Batch, nil
		}
		if action == "stop" && lease.Has("agent") && (owner == nil || lease.Review.Reviewer != owner.Reviewer(lease.Review.ReviewID)) {
			return nil, errReviewer
		}
		if action == "stop" || time.Now().After(lease.ExpiresAt) {
			lease.State = "stopping"
			lease.Record("stopping", "", "Stop requested. Checking outstanding work.")
			if !lease.Has("agent") {
				lease.Finish("stopped")
			}
		} else if lease.Busy {
			return lease.Batch, nil
		}
		if e = scope.Save(ctx, &lease, lease.Active()); e != nil {
			return nil, e
		}
	}
	if lease.State != "stopping" && lease.Active() {
		if e = authorizeExecution(ctx, scope, lease.Batch); e != nil {
			return nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, e
	}
	if action == "stop" || lease.State == "stopping" {
		if cancel, ok := s.cancels.Load(lease.BatchID); ok {
			cancel.(context.CancelFunc)()
		}
	}
	if !lease.Active() {
		return lease.Batch, nil
	}
	if lease.Has("agent") && !slices.Contains([]string{"review", "failed", "stopped"}, lease.OwnerState) {
		if !launch && action != "stop" {
			owner, _ = ex.Supervised(r, workspaceAccessPolicy.auth, actor, false, lease.State == "stopping")
		}
		if owner == nil || lease.Review.Reviewer != owner.Reviewer(lease.Review.ReviewID) {
			if lease.State != "stopping" {
				lease.State = "reconciling"
			}
			lease.Record(lease.State, "", "Sign in as the same owner to confirm Agent Manager progress.")
		} else {
			owner.Sync(ctx, &lease.Batch, lease.Review, launch)
		}
	}
	if lease.State != "stopping" {
		if lease.State == "queued" {
			lease.State = "running"
		}
		lease.Prepare(lease.Review)
	}
	needsCheck := lease.State != "stopping" && lease.Has("test") && lease.Candidate != nil && len(lease.Candidate.Checks) == 0
	if !needsCheck {
		settleExecution(&lease.Batch)
	}
	if e = s.persist(actor, &lease, needsCheck); e != nil {
		return nil, e
	}
	if !needsCheck && lease.Active() && lease.Has("agent") && actor == "trusted-device" && (owner == nil || lease.Review.Reviewer != owner.Reviewer(lease.Review.ReviewID)) {
		lease.SignInURL = signInURL(r)
	}
	if needsCheck {
		// Copy the response before the local worker starts mutating its own receipt.
		response, e := json.Marshal(lease.Batch)
		if e != nil {
			return nil, e
		}
		select {
		case s.workers <- struct{}{}:
			go s.verify(actor, lease)
		default:
			lease.Candidate.Checks = []string{"The private browser is at capacity. Retry this check."}
			for i := range lease.Items {
				if lease.Items[i].State == "prepared" {
					lease.Items[i].State = "blocked"
					lease.Items[i].Detail = lease.Candidate.Checks[0]
				}
			}
			settleExecution(&lease.Batch)
			return lease.Batch, s.persist(actor, &lease, false)
		}
		return json.RawMessage(response), nil
	}
	return lease.Batch, nil
}

func authorizeExecution(ctx context.Context, s ex.Scope, b ex.Batch) error {
	permission := settings.Investigate
	if b.Has("patch") || b.Has("draft") {
		permission = settings.Draft
	}
	if b.Has("test") {
		if e := settings.Allows(ctx, s.Tx, s.Project, settings.Browser); e != nil {
			return e
		}
	}
	return settings.Allows(ctx, s.Tx, s.Project, permission)
}

func settleExecution(b *ex.Batch) {
	if !b.Has("agent") {
		b.Finish("completed")
		return
	}
	switch b.OwnerState {
	case "failed":
		b.Finish("failed")
	case "stopped":
		b.Finish("stopped")
	case "review":
		b.Finish("completed")
	}
}

func (s *executionServer) persist(actor string, l *ex.Lease, claim bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tx, p, e := workspace.Begin(ctx, s.db, actor, l.ProjectID)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	scope := ex.Scope{Tx: tx, Actor: actor, Project: p}
	if l.State != "stopping" && l.State != "stopped" {
		if e = authorizeExecution(ctx, scope, l.Batch); e != nil {
			return e
		}
	}
	if e = scope.Save(ctx, l, claim); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *executionServer) verify(actor string, l ex.Lease) {
	defer func() { <-s.workers }()
	ctx, cancel := context.WithDeadline(context.Background(), l.ExpiresAt)
	defer cancel()
	s.cancels.Store(l.BatchID, cancel)
	defer s.cancels.Delete(l.BatchID)
	report, raw, ok := capture.Lookup(l.Review.CaptureID)
	if !ok || report.Actor != actor || report.ProjectID != l.ProjectID || report.URL != l.Review.URL {
		raw = nil
	}
	l.Check(ctx, l.Review.URL, raw)
	settleExecution(&l.Batch)
	if e := s.persist(actor, &l, false); e != nil && !errors.Is(e, sql.ErrNoRows) {
		log.Printf("private verification could not commit (%T)", e)
	}
}
