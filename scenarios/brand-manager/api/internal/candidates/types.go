// Package candidates owns logo candidates: explore, import, refine with
// lineage, pick, reject and restore. A pick promotes a candidate (vectorizing a
// raster pick first) to the brand's canonical mark.
package candidates

import (
	"errors"
	"fmt"
	"time"
)

// Origin records how a candidate was produced.
type Origin string

const (
	OriginGenerated         Origin = "GENERATED"
	OriginImported          Origin = "IMPORTED"
	OriginEdited            Origin = "EDITED"
	OriginObjectRemoved     Origin = "OBJECT_REMOVED"
	OriginBackgroundRemoved Origin = "BACKGROUND_REMOVED"
	OriginVectorized        Origin = "VECTORIZED"
)

func ValidStatus(status Status) bool {
	switch status {
	case StatusProposed, StatusPicked, StatusRejected, StatusSuperseded:
		return true
	default:
		return false
	}
}

func CanTransitionStatus(from, to Status) bool {
	switch from {
	case StatusProposed:
		return to == StatusPicked || to == StatusRejected
	case StatusPicked:
		return to == StatusSuperseded
	case StatusRejected:
		return to == StatusProposed
	case StatusSuperseded:
		return to == StatusProposed || to == StatusPicked
	default:
		return false
	}
}

type ErrInvalidStatusTransition struct{ From, To Status }

func (e ErrInvalidStatusTransition) Error() string {
	return fmt.Sprintf("invalid candidate status transition: %q -> %q", e.From, e.To)
}

type ErrInvalidStatus struct{ Status Status }

func (e ErrInvalidStatus) Error() string {
	return fmt.Sprintf("invalid persisted candidate status %q", e.Status)
}

type ErrStatusConflict struct {
	ID       string
	Expected Status
}

func (e ErrStatusConflict) Error() string {
	return fmt.Sprintf("candidate %q no longer has expected status %q", e.ID, e.Expected)
}

// Status is the candidate lifecycle state.
type Status string

const (
	StatusProposed   Status = "PROPOSED"
	StatusPicked     Status = "PICKED"
	StatusRejected   Status = "REJECTED"
	StatusSuperseded Status = "SUPERSEDED"
)

// Candidate is one proposed mark.
type Candidate struct {
	ID            string
	BrandID       string
	AssetID       string
	MediaType     string
	Concept       string
	Prompt        string
	Role          string
	Model         string
	Seed          int64
	Origin        Origin
	ParentID      string
	Status        Status
	Note          string
	GenerationRef string
	CreatedAt     time.Time
}

func (c *Candidate) TransitionStatus(to Status) error {
	if c == nil || !CanTransitionStatus(c.Status, to) {
		from := Status("")
		if c != nil {
			from = c.Status
		}
		return ErrInvalidStatusTransition{From: from, To: to}
	}
	c.Status = to
	return nil
}

// RefineAction selects the refinement.
type RefineAction struct {
	Instruction      string
	MaskAssetID      string
	RemoveBackground bool
	Vectorize        *VectorizeOptions
}

// VectorizeOptions mirrors the image-tools vectorize parameters.
type VectorizeOptions struct {
	Colors                     int
	KeepColors                 []string
	DropBackgroundLayers       bool
	ClipToLargestRoundedRegion bool
	InsetPx                    float64
	TolerancePx                float64
	Smoothing                  bool
	MinAreaPx                  float64
}

// ExploreInput is one explore request.
type ExploreInput struct {
	BrandID        string
	Brief          string
	Concepts       []string
	Variations     int
	PreferVector   bool
	QualityPolicy  string
	FallbackPolicy string
	// AllowBYOK authorizes a metered request unless FallbackPolicy is local_only.
	AllowBYOK    bool
	AllowLetters bool
	// Role overrides the OpenRouter role concepts render with.
	Role string
	// StyleReferenceBrand (id or slug) makes that brand's approved mark the style
	// reference every concept is rendered to match.
	StyleReferenceBrand string
	// StyleReferenceAssetID uses one asset as the style reference instead.
	StyleReferenceAssetID string
}

// InvalidRequest contains a client-facing validation message.
type InvalidRequest string

func (e InvalidRequest) Error() string { return string(e) }

var ErrNoReferenceMark = errors.New("the brand has no picked mark")
