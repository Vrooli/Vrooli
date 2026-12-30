package office

import (
	"deployment-manager/internal/authz"
	"deployment-manager/internal/office"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"io"
	"net/http"
	"strconv"
)

// Register wires the Office record and its propose -> approve seam. An
// independent operator applies an edit directly; any other admitted writer
// (the operator's local agent, or a delegated agent) proposes it for the
// operator to approve. A proposal never changes Office until an operator
// approves it, so the final decision stays operator-owned.
func Register(r *mux.Router, s *office.Service) {
	r.HandleFunc("/api/v1/office", endpoint(s)).Methods("GET", "PUT")
	r.HandleFunc("/api/v1/office/proposals", proposals(s)).Methods("GET")
	r.HandleFunc("/api/v1/office/proposals/{id}", proposal(s)).Methods("GET")
	r.HandleFunc("/api/v1/office/proposals/{id}/approve", decide(s, true)).Methods("POST")
	r.HandleFunc("/api/v1/office/proposals/{id}/reject", decide(s, false)).Methods("POST")
}

func endpoint(s *office.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		if authz.RequireRead(ctx) != nil {
			shared.JSONError(w, "Office read permission is required.", 403)
			return
		}
		if r.Method == "PUT" {
			if !applyEdit(w, r, s) {
				return
			}
		}
		view(w, r, s)
	}
}

// applyEdit applies an operator edit or stores an agent proposal. It returns
// false when it has already written a response (a proposal, or an error).
func applyEdit(w http.ResponseWriter, r *http.Request, s *office.Service) bool {
	ctx := r.Context()
	var e office.Edit
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&e) != nil || dec.Decode(new(any)) != io.EOF {
		shared.JSONError(w, "Expected one Office edit.", 400)
		return false
	}
	p, _ := identity.PrincipalFromContext(ctx)

	// An independent operator is the sole applier: the seller, the legal
	// papers and the agent rules they confirm are the operator's attestation.
	if authz.RequireReleaseDecision(ctx) == nil {
		err := s.Save(ctx, p.Subject, e)
		switch {
		case errors.Is(err, office.ErrInvalid):
			shared.JSONError(w, err.Error(), 400)
			return false
		case errors.Is(err, office.ErrConflict):
			shared.JSONError(w, err.Error(), 409)
			return false
		case err != nil:
			shared.JSONError(w, "Could not save Office.", 503)
			return false
		}
		return true // fall through to reading the view
	}

	// Any other admitted writer proposes instead of being refused. This is the
	// same request -> approve seam the release approvals already use.
	if authz.RequireWrite(ctx) != nil {
		shared.JSONError(w, "Office write permission is required.", 403)
		return false
	}
	proposal, err := s.Propose(ctx, p.Subject, e)
	switch {
	case errors.Is(err, office.ErrInvalid):
		shared.JSONError(w, err.Error(), 400)
	case errors.Is(err, office.ErrConflict):
		shared.JSONError(w, err.Error(), 409)
	case err != nil:
		shared.JSONError(w, "Could not save the Office proposal.", 503)
	default:
		shared.JSONSuccess(w, proposal, http.StatusAccepted)
	}
	return false
}

func view(w http.ResponseWriter, r *http.Request, s *office.Service) {
	ctx := r.Context()
	v, err := s.View(ctx)
	if err != nil {
		shared.JSONError(w, "Could not read Office.", 503)
		return
	}
	p, _ := identity.PrincipalFromContext(ctx)
	for i, e := range v.Diary {
		v.Diary[i].Mine = e.Source == "office" && p.Subject != "" && p.Subject == e.Actor
	}
	shared.JSONOK(w, v)
}

func proposals(s *office.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if authz.RequireRead(r.Context()) != nil {
			shared.JSONError(w, "Office read permission is required.", 403)
			return
		}
		list, err := s.Proposals(r.Context())
		if err != nil {
			shared.JSONError(w, "Could not read Office proposals.", 503)
			return
		}
		shared.JSONOK(w, map[string]any{"proposals": list})
	}
}

func proposal(s *office.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if authz.RequireRead(r.Context()) != nil {
			shared.JSONError(w, "Office read permission is required.", 403)
			return
		}
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		p, err := s.Proposal(r.Context(), id)
		switch {
		case errors.Is(err, office.ErrProposalMissing):
			shared.JSONError(w, err.Error(), 404)
		case err != nil:
			shared.JSONError(w, "Could not read the Office proposal.", 503)
		default:
			shared.JSONOK(w, p)
		}
	}
}

// decide approves or rejects one proposal. Only an independent operator may
// decide; an agent cannot approve its own proposal.
func decide(s *office.Service, approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		if authz.RequireReleaseDecision(ctx) != nil {
			shared.JSONError(w, "Only the operator can decide an Office proposal.", 403)
			return
		}
		id, ok := proposalID(w, r)
		if !ok {
			return
		}
		p, _ := identity.PrincipalFromContext(ctx)
		var (
			out office.Proposal
			err error
		)
		if approve {
			out, err = s.ApproveProposal(ctx, id, p.Subject)
		} else {
			out, err = s.RejectProposal(ctx, id, p.Subject)
		}
		switch {
		case errors.Is(err, office.ErrProposalMissing):
			shared.JSONError(w, err.Error(), 404)
		case errors.Is(err, office.ErrProposalStale), errors.Is(err, office.ErrProposalClosed), errors.Is(err, office.ErrConflict):
			shared.JSONError(w, err.Error(), 409)
		case errors.Is(err, office.ErrInvalid):
			shared.JSONError(w, err.Error(), 400)
		case err != nil:
			shared.JSONError(w, "Could not decide the Office proposal.", 503)
		default:
			shared.JSONOK(w, out)
		}
	}
}

func proposalID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	if err != nil || id <= 0 {
		shared.JSONError(w, "Expected one Office proposal id.", 400)
		return 0, false
	}
	return id, true
}
