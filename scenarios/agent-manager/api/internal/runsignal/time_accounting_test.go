package runsignal

import (
	"testing"
	"time"

	"agent-manager/internal/domain"

	"github.com/google/uuid"
)

func TestDeriveTimeAccountingConservesDurationAndAttributesTokens(t *testing.T) {
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	end := start.Add(10 * time.Minute)
	event := func(offset time.Duration, data domain.EventPayload) *domain.RunEvent {
		return &domain.RunEvent{ID: uuid.New(), Timestamp: start.Add(offset), Data: data}
	}
	accounting := DeriveTimeAccounting([]*domain.RunEvent{
		event(time.Minute, &domain.MessageEventData{Role: "user"}),
		event(3*time.Minute, &domain.ToolCallEventData{}),
		event(5*time.Minute, &domain.UsageEventData{InputTokens: 4, OutputTokens: 6}),
		event(6*time.Minute, &domain.ToolResultEventData{}),
		event(8*time.Minute, &domain.MessageEventData{Role: "assistant"}),
	}, &start, &end)
	if got, want := accounting.DurationMS(), end.Sub(start).Milliseconds(); got != want {
		t.Fatalf("duration=%d want %d", got, want)
	}
	if accounting.UnattributableMS != time.Minute.Milliseconds() || accounting.ModelGeneratingMS != 4*time.Minute.Milliseconds() || accounting.ToolExecutingMS != 3*time.Minute.Milliseconds() || accounting.AwaitingHumanMS != 2*time.Minute.Milliseconds() {
		t.Fatalf("unexpected accounting: %+v", accounting)
	}
	if accounting.ToolTokens != 10 || accounting.Tokens() != 10 {
		t.Fatalf("unexpected token accounting: %+v", accounting)
	}
}

func TestDeriveTimeAccountingLeavesMissingRunBoundsUnknown(t *testing.T) {
	if got := DeriveTimeAccounting(nil, nil, nil); got != (TimeAccounting{}) {
		t.Fatalf("got %+v", got)
	}
}

func TestDeriveTimeAccountingDoesNotTreatUntypedEventsAsIdle(t *testing.T) {
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	end := start.Add(time.Minute)
	event := &domain.RunEvent{ID: uuid.New(), Timestamp: start.Add(30 * time.Second), Data: &domain.LogEventData{Message: "heartbeat"}}
	accounting := DeriveTimeAccounting([]*domain.RunEvent{event}, &start, &end)
	if accounting.IdleWaitingMS != 0 || accounting.UnattributableMS != end.Sub(start).Milliseconds() {
		t.Fatalf("untyped interval was classified as idle: %+v", accounting)
	}
}

func TestDeriveTimeAccountingConservesSubMillisecondIntervals(t *testing.T) {
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	end := start.Add(10 * time.Millisecond)
	events := make([]*domain.RunEvent, 0, 10)
	for offset := time.Microsecond; offset < end.Sub(start); offset += time.Microsecond {
		events = append(events, &domain.RunEvent{
			ID:        uuid.New(),
			Timestamp: start.Add(offset),
			Data:      &domain.LogEventData{Message: "heartbeat"},
		})
	}
	accounting := DeriveTimeAccounting(events, &start, &end)
	if got, want := accounting.DurationMS(), end.Sub(start).Milliseconds(); got != want {
		t.Fatalf("duration=%d want %d: %+v", got, want, accounting)
	}
}

func TestDeriveTimeAccountingUsesReportedToolDurationAndNamesResidual(t *testing.T) {
	start := time.Date(2026, 7, 31, 12, 0, 0, 0, time.UTC)
	end := start.Add(10 * time.Second)
	callID := uuid.New()
	duration := int64(2500)
	events := []*domain.RunEvent{
		{ID: callID, Timestamp: start.Add(time.Second), Data: &domain.ToolCallEventData{ToolCallID: "call-1"}},
		{ID: uuid.New(), Timestamp: start.Add(6 * time.Second), Data: &domain.ToolResultEventData{ToolCallID: "call-1", DurationMS: &duration}},
	}
	accounting := DeriveTimeAccounting(events, &start, &end)
	if accounting.ToolExecutingMS != 2500 || accounting.ModelGeneratingMS != 4000 || accounting.UnattributableMS != 3500 {
		t.Fatalf("reported duration was not conserved: %+v", accounting)
	}
	if accounting.UnattributableReason == "" {
		t.Fatal("expected residual attribution reason")
	}
	if accounting.DurationMS() != end.Sub(start).Milliseconds() {
		t.Fatalf("duration was not conserved: %+v", accounting)
	}
}

func TestArchiveStreamsUnionAndGaps(t *testing.T) {
	start := time.UnixMilli(10000)
	end := start.Add(10 * time.Second)
	event := func(a, b int64) *domain.RunEvent {
		return &domain.RunEvent{Timestamp: start, Data: &domain.UsageEventData{FirstTokenMS: a, StreamedMS: b, InputTokens: 2}}
	}
	events := []*domain.RunEvent{event(14000, 17000), event(12000, 15000), event(12000, 15000), event(16000, 14000), event(19000, 21000), event(0, 0)}
	got := DeriveTimeAccounting(events, &start, &end)
	if got.ModelGeneratingMS != 5000 || got.UnattributableMS != 5000 || got.DurationMS() != 10000 || got.Tokens() != int64(AccountUsage(events).Total.Total()) {
		t.Fatalf("%+v", got)
	}
}
