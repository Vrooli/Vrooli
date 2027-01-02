package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"web-console/integrations/audiotools"
	"web-console/internal/audioports"
	"web-console/internal/sessionstore"

	conversationH "web-console/handlers/conversation"
)

// conversationAdapter implements conversationH.Service against the server's
// ConversationStore and TTS summarizer.
type conversationAdapter struct {
	srv *Server
	// semanticClientFactory keeps the optional integration replaceable by an
	// isolated local Connect server in acceptance tests. Production adapters
	// leave it nil and resolve Agent Manager through scenario discovery.
	semanticClientFactory func(context.Context) (semanticSearchClient, error)
}

func newConversationAdapter(s *Server) *conversationAdapter {
	return &conversationAdapter{srv: s}
}

// canReadSession keeps transcript reads available after an archive operation
// intentionally removes the PTY from the live session manager. Persisted
// archive metadata authorizes reads only; mutation paths retain their stricter
// live-session checks below.
func (a *conversationAdapter) canReadSession(ctx context.Context, sessionID string) bool {
	if a.isLiveSession(ctx, sessionID) {
		return true
	}
	if a.srv.sessionStore == nil {
		return false
	}
	meta, err := a.srv.sessionStore.Get(ctx, sessionID)
	if err != nil {
		return false
	}
	return meta.LaunchMode == sessionstore.LaunchModeCodexAppServer || !meta.ArchivedAt.IsZero() || meta.Status == sessionstore.StatusDismissed || meta.Status == sessionstore.StatusAwaitingRecovery
}

func (a *conversationAdapter) isLiveSession(ctx context.Context, sessionID string) bool {
	if a == nil || a.srv == nil {
		return false
	}
	if a.srv.sessions != nil {
		if _, ok := a.srv.sessions.Get(sessionID); ok {
			return true
		}
	}
	if a.srv.managedCodex != nil {
		_, err := a.srv.managedCodex.Get(ctx, sessionID)
		return err == nil
	}
	return false
}

func (a *conversationAdapter) Get(ctx context.Context, sessionID string, sinceSequence int64, limit int, beforeSequence int64) (conversationH.SessionState, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.SessionState{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	// One bounded read: since/before/limit are SQL predicates, so a poll for
	// newer events costs an index probe rather than a load of the session.
	// With both since and limit, the page is the newest limit events after
	// since, and HasMore reports that more of that window lies below it.
	state, hasMore := a.srv.conversations.ListSessionPage(ctx, sessionID, ConversationPageQuery{
		Limit: max(limit, 0), BeforeSequence: beforeSequence, SinceSequence: sinceSequence,
	})
	events := state.Events
	result := conversationH.SessionState{
		SessionID: state.SessionID,
		Events:    transportEvents(events),
		Cursor: conversationH.Cursor{
			LastSeenSequence:     state.Cursor.LastSeenSequence,
			LastListenedSequence: state.Cursor.LastListenedSequence,
		},
		HasMore:    hasMore,
		TotalCount: a.srv.conversations.CountSessionEvents(ctx, sessionID),
	}
	if len(events) > 0 {
		result.OldestSequence = events[0].Sequence
		result.NewestSequence = events[len(events)-1].Sequence
	}
	return result, nil
}

func repoSearchQuery(q conversationH.SearchQuery) ConversationSearchQuery {
	return ConversationSearchQuery{
		Query: q.Query, Mode: ConversationSearchMode(q.Mode), CaseSensitive: q.CaseSensitive,
		WholeWord: q.WholeWord, Role: q.Role, Limit: q.Limit, AfterSequence: q.AfterSequence, Kinds: q.Kinds,
	}
}

func handlerRanges(ranges []TextRange) []conversationH.TextRange {
	out := make([]conversationH.TextRange, 0, len(ranges))
	for _, r := range ranges {
		out = append(out, conversationH.TextRange{Start: r.Start, End: r.End})
	}
	return out
}

func formatOptionalOccurredAt(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func (a *conversationAdapter) Search(ctx context.Context, sessionID string, query conversationH.SearchQuery) (conversationH.SearchResult, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.SearchResult{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	result, err := a.srv.conversations.SearchSession(ctx, sessionID, repoSearchQuery(query))
	if err != nil {
		return conversationH.SearchResult{}, err
	}
	out := conversationH.SearchResult{Truncated: result.Truncated, TotalMatches: result.Total, Error: result.Error, HasMore: result.HasMore, NextAfterSequence: result.NextAfterSequence, Matches: make([]conversationH.SearchMatch, 0, len(result.Matches))}
	for _, match := range result.Matches {
		out.Matches = append(out.Matches, conversationH.SearchMatch{
			EventID: match.EventID, Sequence: match.Sequence, Role: match.Role, Kind: match.Kind, ThreadID: match.ThreadID,
			CreatedAt: match.CreatedAt.UTC().Format(time.RFC3339Nano), OccurredAt: formatOptionalOccurredAt(match.OccurredAt), Excerpt: match.Excerpt, Ranges: handlerRanges(match.Ranges),
		})
	}
	return out, nil
}

func (a *conversationAdapter) SearchArchived(ctx context.Context, filter conversationH.ArchivedSearchFilter) (conversationH.ArchivedSearchResult, error) {
	var createdAfter time.Time
	if filter.CreatedAfter != "" {
		parsed, err := time.Parse(time.RFC3339, filter.CreatedAfter)
		if err != nil {
			return conversationH.ArchivedSearchResult{}, fmt.Errorf("created_after must be RFC3339: %w", conversationH.ErrInvalidArgument)
		}
		createdAfter = parsed
	}
	found, err := a.srv.conversations.SearchArchived(ctx, ArchivedConversationSearchFilter{
		ConversationSearchQuery: repoSearchQuery(filter.SearchQuery), AgentType: filter.AgentType, Harnesses: filter.Harnesses, CreatedAfter: createdAfter,
	})
	if err != nil {
		return conversationH.ArchivedSearchResult{}, err
	}
	result := conversationH.ArchivedSearchResult{Truncated: found.Truncated, TotalMatches: found.Total, DistinctSessions: found.DistinctSessions, Error: found.Error}
	result.Matches = make([]conversationH.ArchivedSearchMatch, 0, len(found.Matches))
	for _, match := range found.Matches {
		result.Matches = append(result.Matches, conversationH.ArchivedSearchMatch{
			EventID: match.EventID, SessionID: match.SessionID, Sequence: match.Sequence, Role: match.Role,
			CreatedAt: match.CreatedAt.UTC().Format(time.RFC3339), OccurredAt: formatOptionalOccurredAt(match.OccurredAt), Excerpt: match.Excerpt, Ranges: handlerRanges(match.Ranges),
		})
	}
	return result, nil
}

func (a *conversationAdapter) GetRange(ctx context.Context, sessionID string, from, to int64) (conversationH.SessionState, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.SessionState{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	events, err := a.srv.conversations.ListSessionRange(ctx, sessionID, from, to)
	if err != nil {
		return conversationH.SessionState{}, err
	}
	cursor := a.srv.conversations.SessionCursor(ctx, sessionID)
	return conversationH.SessionState{SessionID: sessionID, Events: transportEvents(events), Cursor: conversationH.Cursor{LastSeenSequence: cursor.LastSeenSequence, LastListenedSequence: cursor.LastListenedSequence}}, nil
}

func (a *conversationAdapter) ResolveEvents(ctx context.Context, sessionID string, eventIDs []string) (conversationH.ResolveEventsResult, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.ResolveEventsResult{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	events, missing, err := a.srv.conversations.ResolveEvents(ctx, sessionID, eventIDs)
	if err != nil {
		return conversationH.ResolveEventsResult{}, err
	}
	result := conversationH.ResolveEventsResult{Events: transportEvents(events), MissingEventIDs: missing}
	return result, nil
}

func (a *conversationAdapter) UpdateCursor(ctx context.Context, sessionID string, patch conversationH.CursorPatch) (conversationH.Cursor, error) {
	if !a.isLiveSession(ctx, sessionID) {
		return conversationH.Cursor{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	storePatch := conversationCursorPatch{}
	if patch.HasLastSeenSequence {
		v := patch.LastSeenSequence
		storePatch.seenSequence = &v
	}
	if patch.HasLastListenedSequence {
		v := patch.LastListenedSequence
		storePatch.listenedSequence = &v
	}
	cur := a.srv.conversations.UpdateCursor(ctx, sessionID, storePatch)
	return conversationH.Cursor{
		LastSeenSequence:     cur.LastSeenSequence,
		LastListenedSequence: cur.LastListenedSequence,
	}, nil
}

func (a *conversationAdapter) SummarizeEvent(ctx context.Context, sessionID, eventID string) (conversationH.SummarizeResult, error) {
	if !a.isLiveSession(ctx, sessionID) {
		return conversationH.SummarizeResult{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	if a.srv.summarizer == nil {
		return conversationH.SummarizeResult{
			Error: "Summarizer not available — audio-tools is not reachable", FailureCode: "dependency_unavailable", FailureCause: audiotools.ErrUnavailable,
		}, nil
	}

	stored, found := a.srv.conversations.GetEvent(ctx, sessionID, eventID)
	if !found {
		return conversationH.SummarizeResult{}, fmt.Errorf("event %q: %w", sanitizeID(eventID), conversationH.ErrNotFound)
	}
	event := &stored
	if event.Role != ConversationRoleAssistant {
		return conversationH.SummarizeResult{}, fmt.Errorf("only assistant events can be summarized: %w", conversationH.ErrInvalidArgument)
	}

	policy := a.srv.summaryPolicyForDemand(ctx)
	if strings.TrimSpace(event.Text) == "" {
		return conversationH.SummarizeResult{
			Error: "Event text is empty", FailureCode: "invalid_argument", FailureCause: conversationH.ErrInvalidArgument,
		}, nil
	}

	timeout := time.Duration(policy.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	out, prepared := audioports.SummarizeOutput{}, false
	if a.srv.hasPreparedSpeechSummary(*event, policy) {
		allowPrepared := true
		if gate, ok := a.srv.summarizer.(interface{ AllowsPreparedLocal(context.Context) bool }); ok {
			allowPrepared = gate.AllowsPreparedLocal(cctx)
		}
		if allowPrepared {
			out, prepared = a.srv.takePreparedSpeechSummary(cctx, *event, policy)
		}
	}
	var err error
	if !prepared {
		out, err = a.srv.summarizer.Summarize(cctx, audioports.SummarizeInput{
			Text:           event.Text,
			Level:          policy.Level,
			TimeoutSeconds: policy.TimeoutSeconds,
		})
	}
	if err != nil {
		logSummarizeResult("on-demand", policy, eventID, len(event.Text), out, err)
		return conversationH.SummarizeResult{
			Error: summarizeErrorMessage(err), FailureCode: summarizeFailureCode(err), FailureCause: err,
		}, nil
	}
	logSummarizeResult("on-demand", policy, eventID, len(event.Text), out, nil)

	newParagraphs := splitIntoSpeechParagraphs(out.Text)
	if len(newParagraphs) == 0 {
		return conversationH.SummarizeResult{
			Error: "Summarization returned empty content", FailureCode: "upstream_failed", FailureCause: errors.New("summarizer returned no speech content"),
		}, nil
	}
	if err := a.srv.conversations.UpdateSpeechParagraphs(ctx, sessionID, eventID, newParagraphs); err != nil {
		return conversationH.SummarizeResult{Error: "Summarization completed, but the result could not be persisted", FailureCode: "internal_error", FailureCause: err}, nil
	}
	if out.ProviderTier == "local" {
		a.srv.confirmPreparedSpeechAudio(eventID, newParagraphs)
		a.srv.armSpeechSummaryPreparation(sessionID, eventID, newParagraphs, policy)
	}

	return conversationH.SummarizeResult{
		Summarized:       true,
		SpeechParagraphs: newParagraphs,
	}, nil
}

func summarizeFailureCode(err error) string {
	switch {
	case errors.Is(err, audiotools.ErrTimeout):
		return "dependency_timeout"
	case errors.Is(err, audiotools.ErrUnavailable):
		return "dependency_unavailable"
	case errors.Is(err, audiotools.ErrFailedPrecondition):
		return "precondition_failed"
	default:
		return "upstream_failed"
	}
}

// transportEvents converts the internal ConversationEvent slice into the
// transport-neutral shape used by the handler package.
func transportEvents(in []ConversationEvent) []conversationH.Event {
	out := make([]conversationH.Event, 0, len(in))
	for _, e := range in {
		out = append(out, conversationH.Event{
			ID:                       e.ID,
			SessionID:                e.SessionID,
			Source:                   e.Source,
			Role:                     string(e.Role),
			Text:                     e.Text,
			SpeechParagraphs:         append([]string(nil), e.SpeechParagraphs...),
			OriginalSpeechParagraphs: append([]string(nil), e.OriginalSpeechParagraphs...),
			Summarized:               e.Summarized,
			CreatedAt:                e.CreatedAt.Format(time.RFC3339Nano),
			OccurredAt:               formatOptionalOccurredAt(e.OccurredAt),
			Sequence:                 e.Sequence,
			DeliveryState:            string(e.DeliveryState),
			TTSState:                 string(e.TTSState),
			ConsumptionState:         string(e.ConsumptionState),
			NativeProvenance:         nativeProvenance(e.NativeProvenance),
			Kind:                     storedConversationKind(e.Kind),
			Author:                   e.Author,
			AuthorName:               e.AuthorName,
			Label:                    e.Label,
			ThreadID:                 e.ThreadID,
			Work:                     transportWork(e.Work),
			TextTruncated:            e.TextTruncated,
		})
	}
	return out
}

func transportWork(work *ConversationWorkSpan) *conversationH.WorkSpan {
	if work == nil {
		return nil
	}
	return &conversationH.WorkSpan{
		FromSequence: work.FromSequence, ToSequence: work.ToSequence, ToolCalls: work.ToolCalls, ToolResults: work.ToolResults,
		Reasoning: work.Reasoning, Context: work.Context, StartedAt: formatOptionalOccurredAt(work.StartedAt), EndedAt: formatOptionalOccurredAt(work.EndedAt),
	}
}

// Project reads the Messages projection of one thread of a session.
func (a *conversationAdapter) Project(ctx context.Context, sessionID string, query conversationH.ProjectionQuery) (conversationH.SessionState, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.SessionState{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	projector, ok := a.srv.conversations.repository.(conversationProjector)
	if !ok {
		return conversationH.SessionState{}, fmt.Errorf("conversation repository has no projection")
	}
	page, err := projector.ListProjectionPage(ctx, sessionID, ConversationProjectionQuery{
		ThreadID: query.ThreadID, Limit: query.Limit, BeforeSequence: query.BeforeSequence, SinceSequence: query.SinceSequence,
	})
	if err != nil {
		return conversationH.SessionState{}, err
	}
	result := conversationH.SessionState{
		SessionID: sessionID,
		Events:    transportEvents(page.State.Events),
		Cursor: conversationH.Cursor{
			LastSeenSequence: page.State.Cursor.LastSeenSequence, LastListenedSequence: page.State.Cursor.LastListenedSequence,
		},
		HasMore:        page.HasMore,
		OldestSequence: page.OldestSequence,
		TotalCount:     a.srv.conversations.CountSessionEvents(ctx, sessionID),
		Threads:        transportThreads(page.Threads),
	}
	if page.Unread != nil {
		result.Unread = &conversationH.UnreadReplies{
			Count: page.Unread.Count, FirstSequence: page.Unread.FirstSequence, FirstEventID: page.Unread.FirstEventID, ThroughSequence: page.Unread.ThroughSequence,
		}
	}

	if len(page.State.Events) > 0 {
		result.NewestSequence = page.State.Events[len(page.State.Events)-1].Sequence
	}
	return result, nil
}

// WorkRange returns one thread's work rows in from..to with preview text.
func (a *conversationAdapter) WorkRange(ctx context.Context, sessionID, threadID string, from, to int64) (conversationH.SessionState, error) {
	if !a.canReadSession(ctx, sessionID) {
		return conversationH.SessionState{}, fmt.Errorf("session %q: %w", sanitizeID(sessionID), conversationH.ErrSessionNotFound)
	}
	projector, ok := a.srv.conversations.repository.(conversationProjector)
	if !ok {
		return conversationH.SessionState{}, fmt.Errorf("conversation repository has no projection")
	}
	events, err := projector.ListWorkRange(ctx, sessionID, threadID, from, to, 0)
	if err != nil {
		return conversationH.SessionState{}, err
	}
	return conversationH.SessionState{SessionID: sessionID, Events: transportEvents(events)}, nil
}

func transportThreads(in []ConversationThreadSummary) []conversationH.Thread {
	out := make([]conversationH.Thread, 0, len(in))
	for _, thread := range in {
		out = append(out, conversationH.Thread{
			ThreadID: thread.ThreadID, Kind: thread.Kind, Label: thread.Label, Description: thread.Description,
			ParentThreadID: thread.ParentThreadID, FirstSequence: thread.FirstSequence, LastSequence: thread.LastSequence,
			MessageCount: thread.MessageCount, WorkCount: thread.WorkCount,
			StartedAt: formatOptionalOccurredAt(thread.StartedAt), EndedAt: formatOptionalOccurredAt(thread.EndedAt),
		})
	}
	return out
}

func nativeProvenance(p *NativeProvenance) *conversationH.NativeProvenance {
	if p == nil {
		return nil
	}
	return &conversationH.NativeProvenance{Provider: p.Provider, SessionID: p.SessionID, TurnID: p.TurnID, MessageID: p.MessageID, BoundaryID: p.BoundaryID, CompactionLineage: p.CompactionLineage}
}
