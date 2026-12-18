package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSetupPages(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{"https://example.com", "--notify"}, {"firecrawl", "--other"}, {"gmail", "--open"}} {
		if setupProvider(context.Background(), args, &out) == nil {
			t.Fatal(args)
		}
	}
	if err := setupProvider(context.Background(), []string{"firecrawl"}, &out); err != nil || !strings.Contains(out.String(), "https://www.firecrawl.dev/app/api-keys") {
		t.Fatal(err, out.String())
	}
}
