package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
)

type codeFactsDescribeFunc func(context.Context, *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error)

func (f codeFactsDescribeFunc) DescribeCodeFacts(ctx context.Context, request *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
	return f(ctx, request)
}

func TestDescribeCodeFactsWithRetryStopsOnParentCancellation(t *testing.T) {
	parent, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	calls := 0
	client := codeFactsDescribeFunc(func(ctx context.Context, _ *connect.Request[facts.DescribeCodeFactsRequest]) (*connect.Response[facts.CodeFactsReport], error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	})

	_, err := describeCodeFactsWithRetry(parent, client, &facts.DescribeCodeFactsRequest{})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("describe error = %v, want caller deadline", err)
	}
	if calls != 1 {
		t.Fatalf("DescribeCodeFacts calls = %d, want 1 after caller cancellation", calls)
	}
}
