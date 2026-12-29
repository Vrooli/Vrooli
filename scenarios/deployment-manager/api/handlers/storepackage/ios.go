package storepackage

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"deployment-manager/internal/authz"
	"deployment-manager/internal/storepackage"
	"deployment-manager/shared"
)

type exportRequest struct {
	Action   string                    `json:"action"`
	Identity *storepackage.IOSIdentity `json:"identity"`
	ReviewID string                    `json:"review_id"`
	Confirm  bool                      `json:"confirm_signing"`
}

func (q exportRequest) valid() bool {
	switch q.Action {
	case "review":
		return q.Identity != nil && q.ReviewID == "" && !q.Confirm
	case "export":
		return q.Identity == nil && q.ReviewID != "" && q.Confirm
	}
	return false
}

type iosSession struct {
	Target  storepackage.Target
	Actor   string
	Signer  storepackage.Signer
	Host    appleHost
	Missing []string
}

func (h *Handler) iosExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 150*time.Second)
	defer cancel()
	actor := authz.HumanReporter(ctx)
	if authz.RequireRead(ctx) != nil || (r.Method == http.MethodPost && (actor == "" || authz.RequireReleaseDecision(ctx) != nil)) {
		shared.JSONError(w, "A signed-in operator must review and approve App Store signing.", 403)
		return
	}
	q := r.URL.Query()
	if len(q["app"]) != 1 || len(q["profile"]) != 1 {
		shared.JSONError(w, storepackage.ErrTarget.Error(), 400)
		return
	}
	session := iosSession{Actor: actor, Target: storepackage.Target{App: q.Get("app"), Profile: q.Get("profile"), Shop: "ios"}}
	signer, err := h.store.Signer(ctx, session.Target)
	if err != nil {
		signerResult(w, signer, err)
		return
	}
	session.Signer = signer
	session.check(ctx, h)
	if r.Method == http.MethodGet {
		h.iosStatus(w, ctx, session)
		return
	}
	h.iosAction(w, r.WithContext(ctx), session)
}

func (s *iosSession) check(ctx context.Context, h *Handler) {
	s.Missing = []string{}
	if !h.appleEnrollment(ctx) {
		s.Missing = append(s.Missing, "Record your current Apple membership in Developer account.")
	}
	if s.Signer.Fingerprint == "" {
		s.Missing = append(s.Missing, "Record the distribution certificate in Signing key.")
	}
	host, err := h.apple.connect(ctx)
	if err != nil {
		s.Missing = append(s.Missing, "Start Scenario to iOS on the signing Mac.")
		return
	}
	s.Host = host
	s.Missing = append(s.Missing, host.prerequisites(ctx)...)
}

func (h *Handler) appleEnrollment(ctx context.Context) bool {
	if h.office == nil {
		return false
	}
	settings, papers, err := h.office.Requirements(ctx)
	if err != nil || settings.Seller.Kind == "" {
		return false
	}
	for _, paper := range papers {
		if paper.ID == "Apple Developer Program" {
			return paper.State == "ok" || paper.State == "soon"
		}
	}
	return false
}

func (h *Handler) iosStatus(w http.ResponseWriter, ctx context.Context, s iosSession) {
	latest, err := h.store.LatestIOS(ctx, s.Target)
	if err != nil {
		shared.JSONError(w, "Couldn’t load the export receipt.", 503)
		return
	}
	shared.JSONOK(w, map[string]any{"missing": s.Missing, "latest": latest})
}

func (h *Handler) iosAction(w http.ResponseWriter, r *http.Request, s iosSession) {
	var q exportRequest
	if !decodeSignerEdit(w, r, 2048, &q) || !q.valid() {
		shared.JSONError(w, "Review the store identity, then explicitly confirm signing.", 400)
		return
	}
	if len(s.Missing) > 0 {
		shared.JSONError(w, s.Missing[0], 409)
		return
	}
	dir, err := os.MkdirTemp("", "dm-ios-source-")
	if err != nil {
		shared.JSONError(w, "Couldn’t stage the app bundle.", 503)
		return
	}
	defer os.RemoveAll(dir)
	if q.Action == "review" {
		h.reviewIOS(w, r.Context(), s, dir, *q.Identity)
		return
	}
	h.approveIOS(w, r.Context(), s, dir, q.ReviewID)
}

func (h *Handler) reviewIOS(w http.ResponseWriter, ctx context.Context, s iosSession, dir string, identity storepackage.IOSIdentity) {
	plan, err := s.Host.snapshot(ctx, s.Target.App, dir, identity, s.Signer)
	if err != nil {
		shared.JSONError(w, err.Error(), 400)
		return
	}
	id, err := h.store.ReviewIOS(ctx, s.Target, s.Actor, plan)
	if err != nil {
		shared.JSONError(w, "Couldn’t save this review.", 503)
		return
	}
	shared.JSONOK(w, map[string]any{"plan": plan, "review_id": id})
}

func (h *Handler) approveIOS(w http.ResponseWriter, ctx context.Context, s iosSession, dir, id string) {
	plan, err := h.store.ClaimIOS(ctx, s.Target, s.Actor, id)
	if errors.Is(err, storepackage.ErrReview) {
		shared.JSONError(w, err.Error(), 409)
		return
	}
	if err != nil {
		shared.JSONError(w, "Couldn’t check this approval.", 503)
		return
	}
	current, err := s.Host.snapshot(ctx, s.Target.App, dir, plan.IOSIdentity, s.Signer)
	if err != nil || current != plan {
		_ = h.store.FinishIOS(ctx, id, nil)
		shared.JSONError(w, "The source or signer changed. Review again before signing.", 409)
		return
	}
	receipt, err := s.Host.export(ctx, dir, plan)
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if h.store.FinishIOS(save, id, receipt) != nil || err != nil {
		shared.JSONError(w, "Couldn’t verify the IPA. Check the signing Mac before trying again.", 503)
		return
	}
	shared.JSONOK(w, storepackage.IOSExport{Plan: plan, Receipt: receipt, State: "verified"})
}
