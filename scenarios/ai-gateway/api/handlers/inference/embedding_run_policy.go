package inference

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

// admitEmbeddingRun uses the same Agent Manager local inference authority as
// Run. Embeddings have no remote spending contract and remain local-only.
func (h *connectHandler) admitEmbeddingRun(ctx context.Context, headers http.Header, role string, profile sharedv1.Profile) error {
	runTokens := headers.Values(cliutil.HeaderAgentIdentityToken)
	if len(runTokens) == 0 {
		return nil
	}
	operationToken, operationOK := optionalSingleHeader(headers, cliutil.HeaderAgentOperationToken)
	source, sourceOK := optionalSingleHeader(headers, "X-Vrooli-AI-Source")
	if len(runTokens) != 1 || runTokens[0] == "" || runTokens[0] != strings.TrimSpace(runTokens[0]) || !operationOK || !sourceOK || (source != "" && !strings.EqualFold(source, "local")) || profile != sharedv1.Profile_PROFILE_LOCAL_ONLY {
		return connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager embedding requires an active local-only run"))
	}
	if h.runPolicyResolver == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("Agent Manager run policy resolver is unavailable"))
	}
	resolved, err := h.runPolicyResolver.Resolve(ctx, runTokens[0], operationToken, role, "local", false)
	if err != nil || resolved.Authority != "local-only" || resolved.Role != role || strings.TrimSpace(resolved.RunID) == "" || strings.TrimSpace(resolved.Owner) == "" {
		return connect.NewError(connect.CodePermissionDenied, errors.New("Agent Manager did not confirm an active local-only inference run"))
	}
	return nil
}
