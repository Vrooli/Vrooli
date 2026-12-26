// Package scholarly retrieves public prior-work and theorem candidates.
package scholarly

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
	"google.golang.org/protobuf/types/known/timestamppb"

	"web-search/internal/httpc"
)

const (
	arxiv         = "arxiv"
	openAlex      = "openalex"
	delphi        = "delphi"
	crossref      = "crossref"
	dataCite      = "datacite"
	europePMC     = "europepmc"
	theoremSearch = "theoremsearch"
	matlas        = "matlas"

	statusOK          = "ok"
	statusEmpty       = "empty"
	statusUnavailable = "unavailable"
	statusTimeout     = "timeout"
	statusQuota       = "quota"

	paperSearchTimeout = 3400 * time.Millisecond

	defaultLimit = 10
	maxLimit     = 20
	maxQuery     = 1024
)

var ErrInvalidInput = errors.New("invalid scholarly input")

type Service struct {
	doer          httpc.Doer
	now           func() time.Time
	arxivGate     chan struct{}
	arxivNext     time.Time
	crossrefPace  requestPace
	dataCitePace  requestPace
	europePMCPace requestPace
	slots         chan struct{}
}

func NewService(doer httpc.Doer) *Service {
	if doer == nil {
		doer = newPublicClient()
	}
	return &Service{
		doer:      doer,
		now:       time.Now,
		arxivGate: make(chan struct{}, 1),
		slots:     make(chan struct{}, 8),
	}
}

func (s *Service) SearchPapers(ctx context.Context, req *pb.SearchPapersRequest) (*pb.SearchPapersResponse, error) {
	query, limit, err := searchInput(req.GetQuery(), req.GetLimit())
	if err != nil {
		return nil, err
	}
	provider := strings.TrimSpace(req.GetProvider())
	var providers []string
	if provider == "" {
		// Keep the default federated route bounded; slower or domain-specific
		// indexes remain available through explicit provider selection.
		providers = []string{arxiv, openAlex, delphi}
	} else {
		providers, err = selectProviders(provider, arxiv, openAlex, delphi, crossref, dataCite, europePMC)
		if err != nil {
			return nil, err
		}
	}
	dates, err := parseDates(req.GetPublishedFrom(), req.GetPublishedTo())
	if err != nil {
		return nil, err
	}
	category := strings.TrimSpace(req.GetArxivCategory())
	if category != "" {
		category = arxivCategories[strings.ToLower(category)]
		if category == "" {
			return nil, fmt.Errorf("%w: enter a recognized arXiv category (for example math.NT)", ErrInvalidInput)
		}
	}
	// Keep federated lookups responsive. An explicit retry has no other
	// providers to wait on and may spend 3s in the arXiv pacing queue.
	timeout := paperSearchTimeout
	if len(providers) == 1 {
		timeout = providerTimeout
	}
	observations := observe(ctx, s, providers, timeout, func(ctx context.Context, provider string) ([]*pb.PaperCandidate, error) {
		switch provider {
		case arxiv:
			return s.arxivPapers(ctx, query, "", limit, dates, category)
		case crossref:
			if category != "" {
				return nil, providerFailure{statusUnavailable, "Crossref does not support arXiv categories"}
			}
			return s.crossrefPapers(ctx, query, "", limit, dates)
		case dataCite:
			if category != "" {
				return nil, providerFailure{statusUnavailable, "DataCite does not support arXiv categories"}
			}
			return s.dataCitePapers(ctx, query, "", limit, dates)
		case europePMC:
			if category != "" {
				return nil, providerFailure{statusUnavailable, "Europe PMC does not support arXiv categories"}
			}
			return s.europePMCPapers(ctx, query, "", limit, dates)
		case openAlex:
			if category != "" {
				return nil, providerFailure{statusUnavailable, "OpenAlex does not support the arXiv category scope"}
			}
			return s.openAlexPapers(ctx, query, "", limit, dates)
		default:
			return s.delphiPapers(ctx, query, limit, dates, category)
		}
	})
	for _, o := range observations {
		o.coverage.ArxivCategory = category
	}
	papers, coverage, degradations := paperResponse(observations, limit)
	return &pb.SearchPapersResponse{Papers: papers, Coverage: coverage, Degradations: degradations}, nil
}

func (s *Service) LookupPaper(ctx context.Context, req *pb.LookupPaperRequest) (*pb.LookupPaperResponse, error) {
	rawID := req.GetId()
	if len(rawID) > maxQuery || !utf8.ValidString(rawID) {
		return nil, fmt.Errorf("%w: identifier exceeds input limit", ErrInvalidInput)
	}
	id, provider := normalizeArxiv(rawID), arxiv
	if id == "" {
		id, provider = normalizeDOI(rawID), openAlex
	}
	if id == "" {
		return nil, fmt.Errorf("%w: enter an arXiv identifier or DOI", ErrInvalidInput)
	}
	selected := strings.ToLower(strings.TrimSpace(req.GetProvider()))
	if selected != "" {
		switch {
		case provider == arxiv && selected == arxiv:
		case provider == openAlex && (selected == openAlex || selected == crossref || selected == dataCite || selected == europePMC):
			provider = selected
		default:
			return nil, fmt.Errorf("%w: provider does not support this identifier", ErrInvalidInput)
		}
	}
	providers, err := selectProviders(provider, provider)
	if err != nil {
		return nil, err
	}
	observations := observe(ctx, s, providers, providerTimeout, func(ctx context.Context, provider string) ([]*pb.PaperCandidate, error) {
		switch provider {
		case arxiv:
			return s.arxivPapers(ctx, "", id, 1, dateRange{}, "")
		case openAlex:
			return s.openAlexPapers(ctx, "", id, 1, dateRange{})
		case crossref:
			return s.crossrefPapers(ctx, "", id, 1, dateRange{})
		case dataCite:
			return s.dataCitePapers(ctx, "", id, 1, dateRange{})
		default:
			return s.europePMCPapers(ctx, "", id, 1, dateRange{})
		}
	})
	papers, coverage, degradations := paperResponse(observations, 1)
	return &pb.LookupPaperResponse{Papers: papers, Coverage: coverage, Degradations: degradations}, nil
}

func (s *Service) SearchLemmas(ctx context.Context, req *pb.SearchLemmasRequest) (*pb.SearchLemmasResponse, error) {
	query, limit, err := searchInput(req.GetQuery(), req.GetLimit())
	if err != nil {
		return nil, err
	}
	providers, err := selectProviders(req.GetProvider(), theoremSearch, matlas)
	if err != nil {
		return nil, err
	}
	providers = providers[:1]
	formality := strings.ToLower(strings.TrimSpace(req.GetFormality()))
	switch formality {
	case "", "informal":
	case "formal", "both":
		if providers[0] == matlas {
			return nil, fmt.Errorf("%w: Matlas supports informal statements", ErrInvalidInput)
		}
	default:
		return nil, fmt.Errorf("%w: formality must be informal, formal, or both", ErrInvalidInput)
	}
	observations := observe(ctx, s, providers, providerTimeout, func(ctx context.Context, provider string) ([]*pb.LemmaCandidate, error) {
		if provider == matlas {
			return s.matlasLemmas(ctx, query, limit)
		}
		return s.theoremSearchLemmas(ctx, query, limit, formality)
	})
	observation := observations[0]
	coverage, degradations := responseCoverage(observations)
	for _, lemma := range observation.results {
		lemma.RetrievedAt = observation.coverage.RetrievedAt
	}
	return &pb.SearchLemmasResponse{Lemmas: observation.results, Coverage: coverage, Degradations: degradations}, nil
}

func searchInput(query string, limit int32) (string, int, error) {
	query = strings.TrimSpace(query)
	if len(query) == 0 || len(query) > maxQuery || !utf8.ValidString(query) ||
		strings.ContainsRune(query, '\x00') {
		return "", 0, fmt.Errorf("%w: query must contain 1–%d bytes of valid UTF-8", ErrInvalidInput, maxQuery)
	}
	if limit < 0 {
		return "", 0, fmt.Errorf("%w: limit must be positive when supplied", ErrInvalidInput)
	}
	if limit == 0 {
		limit = defaultLimit
	}
	return query, min(int(limit), maxLimit), nil
}

func selectProviders(provider string, supported ...string) ([]string, error) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" {
		return supported, nil
	}
	if !slices.Contains(supported, provider) {
		return nil, fmt.Errorf("%w: provider must be one of %s", ErrInvalidInput, strings.Join(supported, ", "))
	}
	return []string{provider}, nil
}

type observation[T any] struct {
	results  []T
	coverage *pb.ProviderCoverage
}

// observe gives each selected provider an independent deadline and stable
// position in the output even when requests finish in a different order.
func observe[T any](ctx context.Context, s *Service, providers []string, timeout time.Duration, call func(context.Context, string) ([]T, error)) []observation[T] {
	out := make([]observation[T], len(providers))
	var pending sync.WaitGroup
	for i, provider := range providers {
		pending.Go(func() {
			providerCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			var results []T
			var err error
			select {
			case s.slots <- struct{}{}:
				defer func() { <-s.slots }()
				if providerCtx.Err() != nil {
					err = transportFailure(providerCtx.Err())
				} else {
					results, err = call(providerCtx, provider)
				}
			case <-providerCtx.Done():
				err = transportFailure(providerCtx.Err())
			}
			coverage := &pb.ProviderCoverage{
				Provider: provider, RetrievedAt: timestamppb.New(s.now()), Count: int32(len(results)),
			}
			var failure providerFailure
			switch {
			case errors.As(err, &failure):
				coverage.Status, coverage.Detail = failure.status, failure.detail
			case err != nil:
				coverage.Status, coverage.Detail = statusUnavailable, "provider failed"
			case len(results) == 0:
				coverage.Status = statusEmpty
			default:
				coverage.Status = statusOK
			}
			out[i] = observation[T]{results: results, coverage: coverage}
		})
	}
	pending.Wait()
	return out
}

func responseCoverage[T any](observations []observation[T]) ([]*pb.ProviderCoverage, []*pb.ProviderDegradation) {
	coverage := make([]*pb.ProviderCoverage, 0, len(observations))
	var degradations []*pb.ProviderDegradation
	for _, item := range observations {
		entry := item.coverage
		coverage = append(coverage, entry)
		switch entry.Status {
		case statusUnavailable, statusTimeout, statusQuota:
			degradations = append(degradations, &pb.ProviderDegradation{
				Reason: entry.Status, Leg: entry.Provider, Detail: entry.Detail,
				Retryable: entry.ArxivCategory == "" || entry.Provider != openAlex,
			})
		}
	}
	return coverage, degradations
}

func paperResponse(observations []observation[*pb.PaperCandidate], limit int) ([]*pb.PaperCandidate, []*pb.ProviderCoverage, []*pb.ProviderDegradation) {
	for _, entry := range observations {
		for _, paper := range entry.results {
			paper.RetrievedAt = entry.coverage.RetrievedAt
		}
	}
	coverage, degradations := responseCoverage(observations)
	papers := make([]*pb.PaperCandidate, 0, limit)
	// Interleave provider-ranked lists. Provider scores are ordinal and
	// cannot be compared across providers as estimates of relevance.
	for rank := range limit {
		for _, entry := range observations {
			if rank >= len(entry.results) {
				continue
			}
			candidate := entry.results[rank]
			if found := slices.IndexFunc(papers, func(paper *pb.PaperCandidate) bool { return samePaper(paper, candidate) }); found >= 0 {
				mergeRecord(papers[found], candidate)
			} else if len(papers) < limit {
				papers = append(papers, candidate)
			}
		}
	}
	return papers, coverage, degradations
}

func samePaper(a, b *pb.PaperCandidate) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.ArxivId != "" && b.ArxivId != "" {
		return a.ArxivId == b.ArxivId && (a.Version == b.Version || a.Version == 0 || b.Version == 0)
	}
	return a.Id == b.Id || (a.Doi != "" && a.Doi == b.Doi) || a.CanonicalUrl == b.CanonicalUrl
}

func mergeRecord(primary, alternate *pb.PaperCandidate) {
	if primary.Provider != alternate.Provider || primary.ProviderId != alternate.ProviderId {
		primary.AlternateRecords = append(primary.AlternateRecords, &pb.ProviderRecord{
			Provider: alternate.Provider, ProviderId: alternate.ProviderId,
			CanonicalUrl: alternate.CanonicalUrl, RetrievedAt: alternate.RetrievedAt,
		})
	}
	if primary.ArxivId == alternate.ArxivId && primary.Version == 0 && alternate.Version > 0 {
		primary.Id = alternate.Id
		primary.Version = alternate.Version
		primary.CanonicalUrl = alternate.CanonicalUrl
	}
}
