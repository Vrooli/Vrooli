package channel

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strconv"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	presencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/presence"

	"vrooli-bridge/internal/nodeauth"
)

type oneProgram struct{ node, operation string }

func (oneProgram) Deliver(*companionv1.CompanionResponse) bool { return true }
func (p oneProgram) ReadBinary(node, operation string, _ int64) ([]byte, error) {
	if node != p.node || operation != p.operation {
		return nil, errors.New("nothing waits")
	}
	return []byte("program"), nil
}

func TestAProgramIsGivenOnlyToTheNodeThatProvesItself(t *testing.T) {
	keys, private := map[string]ed25519.PublicKey{}, map[string]ed25519.PrivateKey{}
	for _, node := range []string{"attic", "shed"} {
		keys[node], private[node], _ = ed25519.GenerateKey(rand.Reader)
	}
	now := time.Unix(1_700_000_000, 0)
	h := NewHeartbeatHandler(HeartbeatDeps{Hub: newHub(), LastSeen: &fakeLastSeen{}, CompanionResponses: oneProgram{"attic", "op"},
		Verifier: nodeauth.NewVerifier(fakeCredStore{keys: keys}, nodeauth.WithClock(func() time.Time { return now }))})
	ask := func(claims, header, signer string) error {
		req := connect.NewRequest(&presencev1.ReadServiceBinaryRequest{OperationId: "op", NodeId: claims})
		if header != "" {
			req.Header().Set(nodeauth.HeaderNode, header)
			req.Header().Set(nodeauth.HeaderTS, strconv.FormatInt(now.Unix(), 10))
			req.Header().Set(nodeauth.HeaderSig, base64.StdEncoding.EncodeToString(ed25519.Sign(private[signer], nodeauth.SigningPayload(header, now))))
		}
		_, err := h.ReadServiceBinary(context.Background(), req)
		return err
	}
	require.NoError(t, ask("attic", "attic", "attic"))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(ask("attic", "", "")))
	require.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(ask("attic", "attic", "shed")))
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(ask("attic", "shed", "shed")))
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(ask("shed", "shed", "shed")))
}
