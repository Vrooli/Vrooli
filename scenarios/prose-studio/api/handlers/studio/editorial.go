package studio

import (
	"errors"
	"net/http"
	"prose-studio/internal/module"
	"prose-studio/internal/prose"
)

var editorialEndpoints = []module.EndpointDescriptor{
	endpoint("studio_feedback", "POST", "studio/pieces/{id}/requests", "Save feedback or request a local revision of the exact working copy"),
	endpoint("studio_requests", "GET", "studio/pieces/{id}/requests", "List feedback and proposal states for one piece"),
	endpoint("studio_request", "GET", "studio/requests/{id}", "Read the original feedback, base and proposed alternatives"),
	endpoint("studio_compare", "POST", "studio/pieces/{id}/compare", "Compare a proposal or historical text with the working copy"),
	endpoint("studio_decision", "POST", "studio/requests/{id}/decisions", "Save choices, apply selected changes, discard a proposal or cancel waiting work"),
	endpoint("studio_project_handback", "POST", "studio/projects/{id}/handback", "Freeze chapter order and clean manuscript in a single transaction"),
	endpoint("studio_handback", "POST", "studio/pieces/{id}/handback", "Freeze a clean copy for private export"),
}

func editorial(s *prose.Studio, op string, r *http.Request, decode func(any) error) (any, error) {
	result, err := handleEditorial(s, op, r, decode)
	if errors.Is(err, prose.ErrDeskStale) {
		id := r.PathValue("id")
		if op == "studio_decision" {
			if req, ok := result.(prose.EditorialRequest); ok {
				id = req.PieceID
			} else {
				return result, err
			}
		}
		resource := "studio_piece"
		if op == "studio_project_handback" {
			resource = "studio_project"
		}
		if current, readErr := s.DeskRead(r.Context(), resource, id, nil); readErr == nil {
			return current, err
		}
	}
	return result, err
}

func handleEditorial(s *prose.Studio, op string, r *http.Request, decode func(any) error) (any, error) {
	ctx, id, key := r.Context(), r.PathValue("id"), r.Header.Get("Idempotency-Key")
	switch op {
	case "studio_requests":
		return s.EditorialRequests(ctx, id)
	case "studio_request":
		return s.EditorialRequest(ctx, id)
	}
	gen, err := deskGeneration(r)
	if err != nil {
		return nil, err
	}
	switch op {
	case "studio_feedback":
		return withInput(decode, func(in prose.Feedback) (any, error) { return s.RequestFeedback(ctx, id, gen, key, in) })
	case "studio_compare":
		return withInput(decode, func(in prose.ComparisonInput) (any, error) { return s.CompareProposal(ctx, id, gen, in) })
	case "studio_decision":
		return withInput(decode, func(in prose.EditorialDecision) (any, error) { return s.DecideProposal(ctx, id, gen, key, in) })
	case "studio_project_handback":
		return withInput(decode, func(in prose.HandbackInput) (any, error) { return s.ProjectHandback(ctx, id, gen, key, in) })
	case "studio_handback":
		if err = decode(&struct{}{}); err != nil {
			return nil, err
		}
		return s.CleanHandback(ctx, id, gen, key)
	}
	return nil, errors.New("unknown editorial operation")
}
