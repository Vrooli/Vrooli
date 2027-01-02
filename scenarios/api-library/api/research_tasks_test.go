package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestResearchTaskGroupCancelsAndDrainsOnShutdown(t *testing.T) {
	group := newResearchTaskGroup(context.Background())
	started := make(chan struct{})
	finished := make(chan struct{})
	if err := group.Submit(func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(finished)
	}); err != nil {
		t.Fatal(err)
	}
	<-started
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := group.Shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-finished:
	default:
		t.Fatal("shutdown returned before the research task stopped")
	}
	if err := group.Submit(func(context.Context) {}); !errors.Is(err, errResearchTasksClosed) {
		t.Fatalf("submit after shutdown error = %v", err)
	}
}

func TestResearchTaskGroupRejectsAlreadyCancelledParent(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	group := newResearchTaskGroup(parent)
	if err := group.Submit(func(context.Context) {}); !errors.Is(err, errResearchTasksClosed) {
		t.Fatalf("submit with cancelled parent error = %v", err)
	}
}

func TestResearchTaskGroupCapsConcurrentWork(t *testing.T) {
	group := newResearchTaskGroup(context.Background())
	started := make(chan struct{}, maxConcurrentResearchTasks)
	for range maxConcurrentResearchTasks {
		if err := group.Submit(func(ctx context.Context) {
			started <- struct{}{}
			<-ctx.Done()
		}); err != nil {
			t.Fatal(err)
		}
	}
	for range maxConcurrentResearchTasks {
		<-started
	}
	if err := group.Submit(func(context.Context) {}); !errors.Is(err, errResearchTasksFull) {
		t.Fatalf("submit over capacity error = %v", err)
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := group.Shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
}

func TestResearchResponseDecoderBoundsAndValidatesBody(t *testing.T) {
	got, err := decodeResearchResponse(strings.NewReader(`{"results":[{"title":"API docs"}]}`))
	rows, ok := got["results"].([]interface{})
	if err != nil || !ok || len(rows) != 1 {
		t.Fatalf("valid response = %#v, %v", got, err)
	}
	if _, err := decodeResearchResponse(strings.NewReader(strings.Repeat("x", maxResearchResponseBytes+1))); err == nil {
		t.Fatal("oversized response was accepted")
	}
	if _, err := decodeResearchResponse(strings.NewReader(`not-json`)); err == nil {
		t.Fatal("malformed response was accepted")
	}
}

func TestResearchAssistantHTTPClientBoundsRequestsAndRefusesRedirects(t *testing.T) {
	client := researchAssistantHTTPClient()
	if client.Timeout != researchAssistantHTTPTimeout {
		t.Fatalf("timeout = %s, want %s", client.Timeout, researchAssistantHTTPTimeout)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://example.test", nil)
	if err := client.CheckRedirect(request, nil); !errors.Is(err, http.ErrUseLastResponse) {
		t.Fatalf("redirect policy = %v", err)
	}
}

func TestResearchRequestDecoderRejectsOversizedAndTrailingInput(t *testing.T) {
	for _, body := range []string{
		`{"capability":"search","extra":true}`,
		`{"capability":"search"}{"capability":"second"}`,
		`{"capability":"` + strings.Repeat("x", maxResearchRequestBytes) + `"}`,
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodPost, "/request-research", strings.NewReader(body))
		if _, ok := decodeResearchRequest(recorder, request); ok {
			t.Fatal("invalid research request was accepted")
		}
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/request-research", strings.NewReader(`{"capability":"search","requirements":{"category":"web"}}`))
	if got, ok := decodeResearchRequest(recorder, request); !ok || got.Capability != "search" {
		t.Fatalf("valid research request rejected: %+v", got)
	}
}
