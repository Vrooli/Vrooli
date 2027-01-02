package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"content-desk/internal/claims"
)

func TestRejectInvalidAnchor(t *testing.T) {
	var result bytes.Buffer
	err := run(context.Background(), strings.NewReader(`{"body":"test","reference":"brief","evidence_claims":[{"claim":"test","covered":true,"span":[0,5]}]}`), &result)
	if !errors.Is(err, claims.ErrInvalidAnchor) || result.Len() != 0 {
		t.Fatalf("invalid citation returned %q, %v", result.String(), err)
	}
}
