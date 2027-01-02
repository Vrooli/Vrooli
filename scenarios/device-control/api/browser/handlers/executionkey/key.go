// Package executionkey handles authenticated routing shared by the saved
// workflow writer and its read-only execution lookup.
package executionkey

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,191}$`)

// Parse requires the kernel-authenticated local owner transport. A caller
// cannot select a partition by presenting headers, a workflow or a profile.
// This is one local owner, not independent service or tenant identities.
func Parse(ctx context.Context, headers http.Header) (*database.ExecutionKey, error) {
	keys := headers.Values("Idempotency-Key")
	if len(keys) == 0 {
		return nil, nil
	}
	if len(keys) != 1 || !keyPattern.MatchString(keys[0]) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("one opaque idempotency key of 1–192 ASCII characters is required"))
	}
	owner, ok := operator.LocalOwner(ctx)
	if !ok || !localhttp.IsOwner(ctx) || agentaccess.HasBrowserAgentCredentials(ctx) || provenance.FromContext(ctx).IsAgent() ||
		len(headers.Values("X-Agent-Identity-Token")) > 0 || len(headers.Values("X-Vrooli-Browser-Grant-Receipt")) > 0 {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("workflow operation keys require the private local owner connection"))
	}
	digest := sha256.Sum256([]byte(keys[0]))
	return &database.ExecutionKey{Owner: owner, OperationDigest: hex.EncodeToString(digest[:])}, nil
}
