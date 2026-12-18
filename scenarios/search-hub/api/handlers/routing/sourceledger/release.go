package sourceledger

import (
	"context"
	"maps"
	"net/http"
	"sync"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	routingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/routing"
	filesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/files"
	recallconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/recall/recall_v1connect"
	scopesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes"
	scopesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/scopes/scopesv1connect"
)

const ledgerRevisionHeader = "X-Source-Ledger-Policy-Revision"

const ledgerRecallRevisionHeader = "X-Source-Ledger-Recall-Revision"

// Multiple values cannot attest to one snapshot.
func singleRevision(header http.Header, key string) string {
	values := header.Values(key)
	if len(values) != 1 {
		return ""
	}
	return values[0]
}

type ledgerReadSetKey struct{}

type ledgerRead struct {
	client               *http.Client
	base                 string
	scope                string
	revision, projection string
}

// A federated query can retain one corpus's results while waiting for other
// providers. All of its recall calls must agree on one scope revision, and the
// Ledger compares that revision with current access, trust and recall projection before release.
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
	client := scopesconnect.NewScopesServiceClient(read.client, read.base, connect.WithProtoJSON(), connect.WithReadMaxBytes(4096))
	request := connect.NewRequest(&scopesv1.GetPolicyRequest{Scope: read.scope})
	maps.Copy(request.Header(), ledgerProof(ctx))
	request.Header().Set("X-Source-Ledger-Expected-Revision", read.revision)
	request.Header().Set("X-Source-Ledger-Expected-Operation", recallconnect.RecallServiceRecallProcedure)
	response, err := client.GetPolicy(ctx, request)
	return err == nil &&
		singleRevision(response.Header(), ledgerRevisionHeader) == read.revision &&
		singleRevision(response.Header(), ledgerRecallRevisionHeader) == read.projection
}

// Each returned file contributes one opaque owner revision. Never silently
// merge two versions observed by different query parts.
func (a *Adapter) filesCurrent(ctx context.Context, group *routingv1.ProviderResultGroup) bool {
	if !localhttp.IsOwner(ctx) {
		return false
	}
	versions := map[string]string{}
	req := &filesv1.CheckCitationsRequest{}
	for _, hit := range group.GetHits() {
		name := hit.GetId()
		version := hit.GetMetadata().GetFields()["file_revision"].GetStringValue()
		if name == "" || version == "" {
			return false
		}
		if prior, ok := versions[name]; ok {
			if prior != version {
				return false
			}
			continue
		}
		versions[name] = version
		req.Citations = append(req.Citations, &filesv1.FileCitation{Path: name, Revision: version})
	}
	response, err := a.files.CheckCitations(ctx, connect.NewRequest(req))
	return err == nil && response.Msg.GetCurrent()
}
