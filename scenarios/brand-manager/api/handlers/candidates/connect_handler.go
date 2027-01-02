package candidates

import (
	"brand-manager/handlers/internal/rpcerr"
	"brand-manager/internal/assets"
	"brand-manager/internal/brands"
	"context"
	"errors"
	"log"

	"brand-manager/internal/candidates"

	"connectrpc.com/connect"

	candsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
	candsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates/candidates_v1connect"
)

// Deps wires the handler's seams.
type Deps struct {
	Service *candidates.Service
	Logger  *log.Logger
}

type connectHandler struct {
	deps Deps
}

// NewConnectHandler builds the CandidatesService handler.
func NewConnectHandler(d Deps) *connectHandler { return &connectHandler{deps: d} }

var _ candsconnect.CandidatesServiceHandler = (*connectHandler)(nil)

func (h *connectHandler) ExploreCandidates(ctx context.Context, req *connect.Request[candsv1.ExploreCandidatesRequest]) (*connect.Response[candsv1.ExploreCandidatesResponse], error) {
	m := req.Msg
	list, warnings, err := h.deps.Service.Explore(ctx, candidates.ExploreInput{
		BrandID:        m.GetBrandId(),
		Brief:          m.GetBrief(),
		Concepts:       m.GetConcepts(),
		Variations:     int(m.GetVariations()),
		PreferVector:   m.GetPreferVector(),
		QualityPolicy:  m.GetQualityPolicy(),
		FallbackPolicy: m.GetFallbackPolicy(),
		AllowBYOK:      m.GetAllowByok(),
		AllowLetters:   req.Header().Get("X-Brand-Allow-Letters") == "1",
		Role:           m.GetRole(),
		// Style references resolve before any generation starts, so a bad
		// reference fails the call before anything is paid for.
		StyleReferenceBrand:   m.GetStyleReferenceBrand(),
		StyleReferenceAssetID: m.GetStyleReferenceAssetId(),
	})
	if err != nil {
		return nil, h.translate("candidates.ExploreCandidates", err)
	}
	resp := &candsv1.ExploreCandidatesResponse{Warnings: warnings}
	for _, c := range list {
		resp.Candidates = append(resp.Candidates, candidateToProto(c))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) ImportCandidate(ctx context.Context, req *connect.Request[candsv1.ImportCandidateRequest]) (*connect.Response[candsv1.ImportCandidateResponse], error) {
	m := req.Msg
	c, err := h.deps.Service.Import(ctx, m.GetBrandId(), m.GetAssetId(), m.GetConcept(), m.GetParentId(), m.GetNote())
	if err != nil {
		return nil, h.translate("candidates.ImportCandidate", err)
	}
	return connect.NewResponse(&candsv1.ImportCandidateResponse{Candidate: candidateToProto(c)}), nil
}

func (h *connectHandler) ListCandidates(ctx context.Context, req *connect.Request[candsv1.ListCandidatesRequest]) (*connect.Response[candsv1.ListCandidatesResponse], error) {
	list, err := h.deps.Service.List(ctx, req.Msg.GetBrandId(), statusFromProto(req.Msg.GetStatus()), int(req.Msg.GetLimit()), int(req.Msg.GetOffset()))
	if err != nil {
		return nil, h.translate("candidates.ListCandidates", err)
	}
	resp := &candsv1.ListCandidatesResponse{}
	for _, c := range list {
		resp.Candidates = append(resp.Candidates, candidateToProto(c))
	}
	return connect.NewResponse(resp), nil
}

func (h *connectHandler) GetCandidate(ctx context.Context, req *connect.Request[candsv1.GetCandidateRequest]) (*connect.Response[candsv1.GetCandidateResponse], error) {
	c, err := h.deps.Service.Get(ctx, req.Msg.GetId())
	if err != nil {
		return nil, h.translate("candidates.GetCandidate", err)
	}
	return connect.NewResponse(&candsv1.GetCandidateResponse{Candidate: candidateToProto(c)}), nil
}

func (h *connectHandler) RefineCandidate(ctx context.Context, req *connect.Request[candsv1.RefineCandidateRequest]) (*connect.Response[candsv1.RefineCandidateResponse], error) {
	m := req.Msg
	action := candidates.RefineAction{}
	switch a := m.GetAction().(type) {
	case *candsv1.RefineCandidateRequest_Instruction:
		action.Instruction = a.Instruction
	case *candsv1.RefineCandidateRequest_MaskAssetId:
		action.MaskAssetID = a.MaskAssetId
	case *candsv1.RefineCandidateRequest_RemoveBackground:
		action.RemoveBackground = a.RemoveBackground
	case *candsv1.RefineCandidateRequest_Vectorize:
		action.Vectorize = vectorizeFromProto(a.Vectorize)
	}
	c, err := h.deps.Service.Refine(ctx, m.GetCandidateId(), action)
	if err != nil {
		return nil, h.translate("candidates.RefineCandidate", err)
	}
	return connect.NewResponse(&candsv1.RefineCandidateResponse{Candidate: candidateToProto(c)}), nil
}

func (h *connectHandler) PickCandidate(ctx context.Context, req *connect.Request[candsv1.PickCandidateRequest]) (*connect.Response[candsv1.PickCandidateResponse], error) {
	c, markID, vectorized, err := h.deps.Service.Pick(ctx, req.Msg.GetCandidateId())
	if err != nil {
		return nil, h.translate("candidates.PickCandidate", err)
	}
	return connect.NewResponse(&candsv1.PickCandidateResponse{Candidate: candidateToProto(c), MarkAssetId: markID, Vectorized: vectorized}), nil
}

func (h *connectHandler) RejectCandidate(ctx context.Context, req *connect.Request[candsv1.RejectCandidateRequest]) (*connect.Response[candsv1.RejectCandidateResponse], error) {
	c, err := h.deps.Service.Reject(ctx, req.Msg.GetCandidateId(), req.Msg.GetNote())
	if err != nil {
		return nil, h.translate("candidates.RejectCandidate", err)
	}
	return connect.NewResponse(&candsv1.RejectCandidateResponse{Candidate: candidateToProto(c)}), nil
}

func (h *connectHandler) RestoreCandidate(ctx context.Context, req *connect.Request[candsv1.RestoreCandidateRequest]) (*connect.Response[candsv1.RestoreCandidateResponse], error) {
	c, err := h.deps.Service.Restore(ctx, req.Msg.GetCandidateId())
	if err != nil {
		return nil, h.translate("candidates.RestoreCandidate", err)
	}
	return connect.NewResponse(&candsv1.RestoreCandidateResponse{Candidate: candidateToProto(c)}), nil
}

func (h *connectHandler) translate(op string, err error) error {
	if e, ok := errors.AsType[candidates.InvalidRequest](err); ok {
		return connect.NewError(connect.CodeInvalidArgument, e)
	}
	if e, ok := errors.AsType[candidates.ErrNotFound](err); ok {
		return connect.NewError(connect.CodeNotFound, e)
	}
	if e, ok := errors.AsType[candidates.ErrInvalidStatusTransition](err); ok {
		return connect.NewError(connect.CodeFailedPrecondition, e)
	}
	if e, ok := errors.AsType[candidates.ErrStatusConflict](err); ok {
		return connect.NewError(connect.CodeAborted, e)
	}
	if e, ok := errors.AsType[assets.ErrInvalidAsset](err); ok {
		return connect.NewError(connect.CodeInvalidArgument, e)
	}
	if e, ok := errors.AsType[assets.ErrAssetNotFound](err); ok {
		return connect.NewError(connect.CodeNotFound, e)
	}
	if e, ok := errors.AsType[brands.ErrBrandNotFound](err); ok {
		return connect.NewError(connect.CodeNotFound, e)
	}
	if e, ok := errors.AsType[brands.ErrInvalidBrand](err); ok {
		return connect.NewError(connect.CodeInvalidArgument, e)
	}
	if errors.Is(err, candidates.ErrNoReferenceMark) {
		return connect.NewError(connect.CodeFailedPrecondition, candidates.ErrNoReferenceMark)
	}
	if e, ok := errors.AsType[brands.ErrVersionConflict](err); ok {
		return connect.NewError(connect.CodeFailedPrecondition, e)
	}
	return rpcerr.Image(h.deps.Logger, op, err)
}
