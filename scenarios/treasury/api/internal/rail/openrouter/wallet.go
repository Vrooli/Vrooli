package openrouter

import (
	"context"
	"treasury/internal/rail/tempopay"
)

func wallet(ctx context.Context, binary, challenge string) string {
	return tempopay.Sign(ctx, binary, challenge, "vrooli-openrouter", "10.50", payload)
}
