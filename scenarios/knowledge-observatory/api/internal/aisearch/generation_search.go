package aisearch

import (
	"context"
	"errors"
	"fmt"
	"strings"

	pkg "github.com/vrooli/ai-go/search"
)

// SearchBackend is the narrow query/status surface used by generation pinning.
type SearchBackend interface {
	Search(context.Context, pkg.SearchQuery, ...pkg.SearchOption) (pkg.SearchResponse, error)
	Status(context.Context) pkg.StatusReport
}

// SearchBackendFactory builds one query service bound to one physical,
// immutable collection. Callers must not pass the mutable alias here.
type SearchBackendFactory func(collection string) SearchBackend

// GenerationSearch routes a complete query to exactly one catalogued physical
// generation. A hybrid query therefore uses one immutable collection for both
// dense and sparse legs. When no unique active generation can be proven, the
// optional legacy collection remains available but every response is marked
// unknown; it is never presented as generation-backed evidence.
type GenerationSearch struct {
	catalog          pkg.GenerationCatalog
	namespace        string
	alias            string
	legacyCollection string
	factory          SearchBackendFactory
}

func NewGenerationSearch(catalog pkg.GenerationCatalog, namespace, alias, legacyCollection string, factory SearchBackendFactory) (*GenerationSearch, error) {
	if catalog == nil {
		return nil, errors.New("aisearch: generation catalog is required")
	}
	if strings.TrimSpace(namespace) == "" || strings.TrimSpace(alias) == "" {
		return nil, errors.New("aisearch: generation namespace and alias are required")
	}
	if factory == nil {
		return nil, errors.New("aisearch: generation search backend factory is required")
	}
	return &GenerationSearch{catalog: catalog, namespace: strings.TrimSpace(namespace), alias: strings.TrimSpace(alias), legacyCollection: strings.TrimSpace(legacyCollection), factory: factory}, nil
}

func (s *GenerationSearch) active(ctx context.Context) (*pkg.GenerationRecord, error) {
	records, err := s.catalog.ListGenerationRecords(ctx, s.namespace, s.alias)
	if err != nil {
		return nil, fmt.Errorf("list active documentation generations: %w", err)
	}
	var active *pkg.GenerationRecord
	for i := range records {
		if records[i].State != pkg.GenerationStateActive {
			continue
		}
		if active != nil {
			return nil, errors.New("multiple active documentation generations are recorded")
		}
		active = &records[i]
	}
	if active != nil && (strings.TrimSpace(active.Metadata.ID) == "" || strings.TrimSpace(active.CollectionName) == "") {
		return nil, errors.New("active documentation generation is missing identity or collection")
	}
	return active, nil
}

func (s *GenerationSearch) Search(ctx context.Context, query pkg.SearchQuery, opts ...pkg.SearchOption) (pkg.SearchResponse, error) {
	collection := s.legacyCollection
	resp := pkg.SearchResponse{GenerationState: "unknown", SemanticState: "unknown", SourceCoverageState: "unknown", DegradationCode: "generation_unavailable"}
	var resolveErr error
	if query.Mode == pkg.ModeText {
		resp.GenerationState = "not_applicable"
		resp.SemanticState = "not_requested"
		resp.DegradationCode = ""
	} else {
		active, err := s.active(ctx)
		resolveErr = err
		if resolveErr == nil && active != nil {
			collection = active.CollectionName
			resp.GenerationID = active.Metadata.ID
			resp.GenerationCollection = active.CollectionName
			resp.GenerationState = "active"
			resp.DegradationCode = ""
			resp.SourceDigest = active.Metadata.SourceDigest
			resp.SourceCount = active.Metadata.SourceCount
			resp.SourceExclusionDigest = active.Metadata.SourceExclusionDigest
			resp.ExcludedSourceCount = active.Metadata.ExcludedSourceCount
			resp.SourceCoverageState = coverageStatus(active.Metadata)
		}
	}
	if collection == "" {
		resp.GenerationState = "unavailable"
		if query.Mode == pkg.ModeText {
			resp.SemanticState = "not_requested"
		}
		if resolveErr != nil {
			return resp, resolveErr
		}
		return resp, errors.New("no active or legacy documentation collection is available")
	}
	backend := s.factory(collection)
	if backend == nil {
		resp.GenerationState = "unavailable"
		return resp, errors.New("documentation search backend is unavailable")
	}
	result, err := backend.Search(ctx, query, opts...)
	if err != nil {
		resp.DegradationCode = "search_unavailable"
		if query.Mode == pkg.ModeText {
			resp.SemanticState = "not_requested"
		}
		return resp, err
	}
	result.GenerationID = resp.GenerationID
	result.GenerationCollection = resp.GenerationCollection
	result.GenerationState = resp.GenerationState
	result.SourceDigest = resp.SourceDigest
	result.SourceCount = resp.SourceCount
	result.SourceExclusionDigest = resp.SourceExclusionDigest
	result.ExcludedSourceCount = resp.ExcludedSourceCount
	result.SourceCoverageState = resp.SourceCoverageState
	if result.DegradationCode == "" {
		result.DegradationCode = resp.DegradationCode
	}
	if query.Mode == pkg.ModeText {
		result.GenerationID = ""
		result.GenerationCollection = ""
		result.GenerationState = "not_applicable"
		result.SemanticState = "not_requested"
		result.SourceDigest = ""
		result.SourceCount = 0
		result.SourceExclusionDigest = ""
		result.ExcludedSourceCount = 0
	} else if resp.GenerationState != "active" || result.Method == "text" {
		result.SemanticState = "unknown"
		if result.DegradationCode == "" {
			result.DegradationCode = "semantic_fallback"
		}
	} else {
		result.SemanticState = "available"
	}
	return result, nil
}

// Status reports backend state plus the same durable generation identity used
// by Search. It does not infer an active generation from Qdrant aliases.
func (s *GenerationSearch) Status(ctx context.Context) pkg.StatusReport {
	active, err := s.active(ctx)
	collection := s.legacyCollection
	status := pkg.StatusReport{GenerationState: "unknown", SourceCoverageState: "unknown"}
	if err == nil && active != nil {
		collection = active.CollectionName
		status.GenerationID = active.Metadata.ID
		status.GenerationCollection = active.CollectionName
		status.SourceDigest = active.Metadata.SourceDigest
		status.SourceCount = active.Metadata.SourceCount
		status.SourceExclusionDigest = active.Metadata.SourceExclusionDigest
		status.ExcludedSourceCount = active.Metadata.ExcludedSourceCount
		status.SourceCoverageState = coverageStatus(active.Metadata)
		status.GenerationState = "active"
	}
	if collection == "" {
		status.GenerationState = "unavailable"
		return status
	}
	backend := s.factory(collection)
	if backend == nil {
		status.GenerationState = "unavailable"
		return status
	}
	status = backend.Status(ctx)
	if err == nil && active != nil {
		status.GenerationID = active.Metadata.ID
		status.GenerationCollection = active.CollectionName
		status.SourceDigest = active.Metadata.SourceDigest
		status.SourceCount = active.Metadata.SourceCount
		status.SourceExclusionDigest = active.Metadata.SourceExclusionDigest
		status.ExcludedSourceCount = active.Metadata.ExcludedSourceCount
		status.SourceCoverageState = coverageStatus(active.Metadata)
		status.GenerationState = "active"
	} else {
		status.GenerationID = ""
		status.GenerationCollection = ""
		status.SourceDigest = ""
		status.SourceCount = 0
		status.SourceExclusionDigest = ""
		status.ExcludedSourceCount = 0
		status.SourceCoverageState = "unknown"
		status.GenerationState = "unknown"
	}
	return status
}

func coverageStatus(metadata pkg.GenerationMetadata) string {
	if strings.TrimSpace(metadata.SourceExclusionDigest) == "" {
		return "unknown"
	}
	return "metadata_sealed"
}
