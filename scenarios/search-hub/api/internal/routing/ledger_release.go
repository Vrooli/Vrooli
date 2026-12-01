package routing

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"

	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

const ledgerRevisionHeader = "X-Source-Ledger-Policy-Revision"

type ledgerReadSetKey struct{}

type ledgerRead struct {
	client   *http.Client
	base     string
	scope    string
	revision string
}

// A federated query can retain one corpus's results while waiting for other
// providers. All of its recall calls must agree on one scope revision, and the
// Ledger compares that revision with current access and trust before release.
type ledgerReadSet struct {
	mu        sync.Mutex
	first     ledgerRead
	conflicts bool
}

func (s *ledgerReadSet) record(read ledgerRead) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.first.client == nil {
		s.first = read
	} else if s.first != read {
		s.conflicts = true
	}
}

func (s *ledgerReadSet) released(ctx context.Context) bool {
	s.mu.Lock()
	read, conflicts := s.first, s.conflicts
	s.mu.Unlock()
	if conflicts || read.client == nil {
		return false
	}
	body, _ := json.Marshal(map[string]string{"scope": read.scope})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, read.base+scopesconnect.ScopesServiceGetPolicyProcedure, bytes.NewReader(body))
	if err != nil {
		return false
	}
	if proof := ledgerProof(ctx); len(proof) > 0 {
		request.Header = proof.Clone()
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Source-Ledger-Expected-Revision", read.revision)
	request.Header.Set("X-Source-Ledger-Expected-Operation", recallconnect.RecallServiceRecallProcedure)
	response, err := read.client.Do(request)
	if err != nil {
		return false
	}
	defer response.Body.Close()
	_, err = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	return err == nil && response.StatusCode == http.StatusOK && response.Header.Get(ledgerRevisionHeader) == read.revision
}

func (r *Router) fenceLedgerRelease(ctx context.Context, reads *ledgerReadSet, groups []*routingv1.ProviderResultGroup, parts []*queryPartState) {
	hasRecallResult := false
	for _, group := range groups {
		if group.GetProviderId() == ledgerRecallID && (!group.GetDegraded() || group.GetCount() > 0 || group.GetCoverage() != nil || group.GetNextCursor() != "") {
			hasRecallResult = true
			break
		}
	}
	if !hasRecallResult {
		return
	}
	check, cancel := context.WithTimeout(ctx, r.deps.PerProviderTimeout)
	defer cancel()
	if reads.released(check) {
		return
	}
	const reason = "corpus_revision_changed"
	for _, group := range groups {
		if group.GetProviderId() == ledgerRecallID {
			group.Hits = nil
			group.Count = 0
			group.Coverage = nil
			group.NextCursor = ""
			ledgerDegraded(group, reason, "Source Ledger could not confirm the corpus revision at release.", true)
		}
	}
	for _, part := range parts {
		if _, ok := part.providers[ledgerRecallID]; ok {
			part.degraded = true
			part.reason = reason
		}
	}
}
