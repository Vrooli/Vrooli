package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"git-control-tower/internal/releasedesk"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	ampb "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/domain"
	plans "github.com/vrooli/vrooli/packages/proto/gen/go/plan-manager/v1/plans"
	"github.com/vrooli/vrooli/packages/proto/gen/go/plan-manager/v1/plans/plans_v1connect"
	plansshared "github.com/vrooli/vrooli/packages/proto/gen/go/plan-manager/v1/shared"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall"
	"github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall/recall_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// releaseContext finds retained records related to an area: Agent Manager
// sessions, Plan Manager plans and journal work-records. It is read-only and
// bounded to five seconds per area; any owner that is unavailable becomes an
// omission, never an error.
type releaseContext struct {
	resolveAM func(context.Context) (string, error)
	search    func(string) stagedMessageSearchAPI
	resolve   func(context.Context, string) (string, error)
	http      *http.Client
	budget    time.Duration
}

func newReleaseContext(s *Server) *releaseContext {
	staged, ok := newStagedMessageProvider(s).(*stagedMessageAgent)
	if !ok {
		return nil
	}
	client := &http.Client{Timeout: 5 * time.Second, Transport: provenance.ForwardingTransport{Base: http.DefaultTransport}}
	return &releaseContext{resolveAM: staged.resolve, search: staged.search, resolve: discovery.ResolveScenarioURLDefault, http: client, budget: 5 * time.Second}
}

func (c *releaseContext) AreaContext(ctx context.Context, repoID string, area *releasedesk.Area, snap *releasedesk.Snapshot) ([]releasedesk.Source, []string) {
	ctx, cancel := context.WithTimeout(ctx, c.budget)
	defer cancel()
	var (
		wg        sync.WaitGroup
		mu        sync.Mutex
		sources   []releasedesk.Source
		omissions []string
	)
	collect := func(found []releasedesk.Source, omitted []string) {
		mu.Lock()
		defer mu.Unlock()
		sources = append(sources, found...)
		omissions = append(omissions, omitted...)
	}
	for _, find := range []func(context.Context, *releasedesk.Area) ([]releasedesk.Source, []string){c.sessions, c.plansFor, c.journal} {
		wg.Add(1)
		go func(find func(context.Context, *releasedesk.Area) ([]releasedesk.Source, []string)) {
			defer wg.Done()
			collect(find(ctx, area))
		}(find)
	}
	wg.Wait()
	order := map[string]int{"session": 0, "plan": 1, "journal": 2}
	sort.SliceStable(sources, func(i, j int) bool { return order[sources[i].Kind] < order[sources[j].Kind] })
	sort.Strings(omissions)
	return sources, omissions
}

func areaQuery(area *releasedesk.Area) string {
	if area.Label != "" && area.Label != area.Key {
		return area.Label
	}
	return area.Key
}

func (c *releaseContext) sessions(ctx context.Context, area *releasedesk.Area) ([]releasedesk.Source, []string) {
	base, err := c.resolveAM(ctx)
	if err != nil {
		return nil, []string{"Agent Manager sessions unavailable"}
	}
	filters := &ampb.ConversationSearchFilters{}
	if start, err := time.Parse(time.RFC3339, area.Facts.FirstCommitAt); err == nil {
		filters.OccurredAfter = timestamppb.New(start.Add(-7 * 24 * time.Hour))
	}
	if end, err := time.Parse(time.RFC3339, area.Facts.LastCommitAt); err == nil {
		filters.OccurredBefore = timestamppb.New(end.Add(24 * time.Hour))
	}
	response, err := c.search(base).SearchConversations(ctx, stagedMessageRequest(ctx, &ampb.SearchConversationsRequest{
		Query: areaQuery(area), Mode: ampb.ConversationSearchMode_CONVERSATION_SEARCH_MODE_TEXT, Sort: ampb.ConversationSearchSort_CONVERSATION_SEARCH_SORT_RELEVANCE, Filters: filters, PageSize: 6,
	}))
	if err != nil {
		return nil, []string{"Agent Manager session search unavailable (" + connect.CodeOf(err).String() + ")"}
	}
	seenRuns := map[string]bool{}
	var sources []releasedesk.Source
	for _, hit := range response.Msg.GetHits() {
		if hit.GetRunId() == "" || hit.GetEventId() == "" || seenRuns[hit.GetRunId()] {
			continue
		}
		snippet := stagedMessageBoundedText(hit.GetSnippet(), 360)
		if snippet == "" {
			continue
		}
		seenRuns[hit.GetRunId()] = true
		label := stagedMessageBoundedText(hit.GetRun().GetLabel(), 120)
		if label == "" {
			label = "Related session event"
		}
		sources = append(sources, releasedesk.Source{Kind: "session", Reference: "agent-manager:" + hit.GetRunId() + "/" + hit.GetEventId(), Title: label, Detail: "Possibly related; authorship and coverage are unverified", Excerpt: snippet})
		if len(sources) == 4 {
			break
		}
	}
	var omissions []string
	if response.Msg.GetNextPageCursor() != "" || len(response.Msg.GetDegradations()) > 0 {
		omissions = append(omissions, "Agent Manager returned partial session evidence")
	}
	return sources, omissions
}

func (c *releaseContext) allPlans(ctx context.Context) ([]*plansshared.Plan, bool) {
	url, err := c.resolve(ctx, "plan-manager")
	if err != nil {
		return nil, false
	}
	response, err := plans_v1connect.NewPlansServiceClient(c.http, url).ListPlans(ctx, ownerReadRequest(ctx, &plans.ListPlansRequest{IncludeArchived: true, Limit: 500}))
	if err != nil {
		return nil, false
	}
	return response.Msg.GetPlans(), true
}

func (c *releaseContext) plansFor(ctx context.Context, area *releasedesk.Area) ([]releasedesk.Source, []string) {
	list, ok := c.allPlans(ctx)
	if !ok {
		return nil, []string{"Plan Manager plans unavailable"}
	}
	label := strings.ToLower(areaQuery(area))
	var out []releasedesk.Source
	for _, plan := range list {
		matched := false
		for _, boundary := range plan.GetChangeBoundary().GetAcceptanceAllow() {
			if strings.HasPrefix(boundary, area.Path+"/") || boundary == area.Path || strings.HasPrefix(boundary, area.Path+"/**") {
				matched = true
				break
			}
		}
		if !matched && len(label) >= 4 && strings.Contains(strings.ToLower(plan.GetTitle()), label) {
			matched = true
		}
		if !matched {
			continue
		}
		out = append(out, releasedesk.Source{Kind: "plan", Reference: "plan-manager:" + plan.GetId(), Title: "Plan · " + stagedMessageBoundedText(plan.GetTitle(), 140),
			Detail: "Status: " + strings.ToLower(strings.TrimPrefix(plan.GetStatus().String(), "PLAN_STATUS_")), Excerpt: stagedMessageBoundedText(plan.GetPurpose(), 900)})
		if len(out) == 2 {
			break
		}
	}
	return out, nil
}

func (c *releaseContext) journal(ctx context.Context, area *releasedesk.Area) ([]releasedesk.Source, []string) {
	url, err := c.resolve(ctx, "vrooli-memory")
	if err != nil {
		return nil, []string{"Journal records unavailable"}
	}
	response, err := recall_v1connect.NewRecallServiceClient(c.http, url).Recall(ctx, ownerReadRequest(ctx, &recall.RecallRequest{Query: areaQuery(area) + " work record", Limit: 6}))
	if err != nil {
		return nil, []string{"Journal recall unavailable (" + connect.CodeOf(err).String() + ")"}
	}
	client := journal_v1connect.NewJournalServiceClient(c.http, url)
	var out []releasedesk.Source
	var omissions []string
	if len(response.Msg.GetDegradations()) > 0 {
		omissions = append(omissions, "Journal recall returned partial evidence")
	}
	for _, hit := range response.Msg.GetHits() {
		if hit.GetSummary() || hit.GetEntryId() == "" {
			continue
		}
		record, err := client.GetEntry(ctx, ownerReadRequest(ctx, &journal.GetEntryRequest{Id: hit.GetEntryId(), Scope: hit.GetScope()}))
		if err != nil {
			omissions = append(omissions, "Journal entry unavailable ("+connect.CodeOf(err).String()+")")
			break
		}
		entry := record.Msg.GetEntry()
		if entry.GetId() != hit.GetEntryId() || entry.GetKind() != "work-record" {
			continue
		}
		body := entry.GetBody()
		if !strings.Contains(strings.ToLower(body+" "+entry.GetEvidence()), strings.ToLower(areaQuery(area))) {
			continue
		}
		out = append(out, releasedesk.Source{Kind: "journal", Reference: "vrooli-memory:" + entry.GetId(), Title: "Journal work-record", Detail: "Retained work record", Excerpt: stagedMessageBoundedText(body, 700)})
		if len(out) == 2 {
			break
		}
	}
	return out, omissions
}
