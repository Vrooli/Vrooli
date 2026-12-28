package pairing_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"vrooli-bridge/internal/pairing"
)

func joiningKey(t *testing.T) string {
	t.Helper()
	public, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(public)
}

func TestAskingTwiceLeavesOneRequest(t *testing.T) {
	f := newPairingFixture(t)
	key := joiningKey(t)
	first, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "mini"})
	require.NoError(t, err)
	second, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "mini"})
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)
	pending, err := f.svc.ListRequests(f.ctx, false)
	require.NoError(t, err)
	require.Len(t, pending, 1)
}

func TestTheSameMachineJoiningAgainIsNotListedTwice(t *testing.T) {
	f := newPairingFixture(t)
	key := joiningKey(t)
	join := func() string {
		request, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "mini"})
		require.NoError(t, err)
		_, nodeID, err := f.svc.Approve(f.ctx, request.ID, true, []string{"demo:read"})
		require.NoError(t, err)
		return nodeID
	}
	require.Equal(t, join(), join())
}

func TestAShortCodeIsTypedHoweverAPersonTypesIt(t *testing.T) {
	f := newPairingFixture(t)
	issued, err := f.svc.IssueShortCode(f.ctx, "far", nil, time.Minute)
	require.NoError(t, err)
	require.Len(t, issued.Code, 6)
	typed := strings.ToLower(issued.Code[:3] + " " + issued.Code[3:])
	typed = strings.NewReplacer("0", "o", "1", "l").Replace(typed)
	nodeID, err := f.svc.Redeem(f.ctx, typed, joiningKey(t), pairing.NodeFacts{Name: "far"})
	require.NoError(t, err)
	require.NotEmpty(t, nodeID)
}

func TestGuessingShortCodesIsCutOff(t *testing.T) {
	f := newPairingFixture(t)
	issued, err := f.svc.IssueShortCode(f.ctx, "far", nil, time.Hour)
	require.NoError(t, err)
	wrong := "ZZZZZZ"
	if issued.Code == wrong {
		wrong = "YYYYYY"
	}
	for range 10 {
		_, err = f.svc.Redeem(f.ctx, wrong, joiningKey(t), pairing.NodeFacts{})
		require.ErrorIs(t, err, pairing.ErrCodeNotFound)
	}
	_, err = f.svc.Redeem(f.ctx, issued.Code, joiningKey(t), pairing.NodeFacts{})
	require.ErrorIs(t, err, pairing.ErrTooManyAttempts)

	f.clk.Advance(15 * time.Minute)
	_, err = f.svc.Redeem(f.ctx, issued.Code, joiningKey(t), pairing.NodeFacts{Name: "far"})
	require.NoError(t, err)
}

func TestAMachineIDAloneNeverTakesOverANode(t *testing.T) {
	online := map[string]bool{}
	f := newPairingFixture(t, pairing.WithConnected(func(id string) bool { return online[id] }))
	ask := func(key string) pairing.PairingRequest {
		request, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "box", OS: "linux", Arch: "amd64", MachineID: "machine-a"})
		require.NoError(t, err)
		return request
	}
	originalKey := joiningKey(t)
	_, original, err := f.svc.Approve(f.ctx, ask(originalKey).ID, true, nil)
	require.NoError(t, err)

	// A clone joins while the original is off the line, by request and by code.
	request := ask(joiningKey(t))
	hint, err := f.svc.LooksLike(f.ctx, request)
	require.NoError(t, err)
	require.Equal(t, original, hint.NodeID)
	_, clone, err := f.svc.Approve(f.ctx, request.ID, true, nil)
	require.NoError(t, err)
	require.NotEqual(t, original, clone)

	byCode, err := f.svc.Redeem(f.ctx, f.issueCode("", nil, 0), joiningKey(t), pairing.NodeFacts{Name: "box", OS: "linux", Arch: "amd64", MachineID: "machine-a"})
	require.NoError(t, err)
	require.NotContains(t, []string{original, clone}, byCode)
	older, err := f.svc.OlderSelf(f.ctx, byCode)
	require.NoError(t, err)
	require.NotEmpty(t, older, "the hint is kept")

	// The original still holds its node: its key is the proof.
	key, active, err := f.repo.ActivePublicKey(f.ctx, original)
	require.NoError(t, err)
	require.True(t, active)
	require.Equal(t, originalKey, base64.StdEncoding.EncodeToString(key))
	_, back, err := f.svc.Approve(f.ctx, ask(originalKey).ID, true, nil)
	require.NoError(t, err)
	require.Equal(t, original, back)
}

func TestAPersonCanConfirmThatAComputerIsTheSameOne(t *testing.T) {
	online := map[string]bool{}
	f := newPairingFixture(t, pairing.WithConnected(func(id string) bool { return online[id] }),
		pairing.WithConfirmationValidator(func(pairing.PairingRequest, []string) error { return nil }))
	ask := func(key, machine string) pairing.PairingRequest {
		request, err := f.svc.RequestPairing(f.ctx, key, pairing.NodeFacts{Name: "box", OS: "linux", Arch: "amd64", MachineID: machine})
		require.NoError(t, err)
		return request
	}
	_, original, err := f.svc.Approve(f.ctx, ask(joiningKey(t), "machine-a").ID, true, nil)
	require.NoError(t, err)
	as := func(request pairing.PairingRequest, node string) (string, error) {
		_, id, err := f.svc.ApproveAsSameComputer(f.ctx, request.ID, nil, nil, node)
		return id, err
	}

	_, err = as(ask(joiningKey(t), "machine-b"), original)
	require.Error(t, err, "another computer's request does not match")

	newKey := joiningKey(t)
	request := ask(newKey, "machine-a")
	online[original] = true
	_, err = as(request, original)
	require.Error(t, err, "a connected node is not taken over")

	online[original] = false
	id, err := as(request, original)
	require.NoError(t, err)
	require.Equal(t, original, id)
	key, _, err := f.repo.ActivePublicKey(f.ctx, original)
	require.NoError(t, err)
	require.Equal(t, newKey, base64.StdEncoding.EncodeToString(key))
}

func TestRejoiningNeverTakesAPermissionAway(t *testing.T) {
	f := newPairingFixture(t)
	key := joiningKey(t)
	facts := pairing.NodeFacts{Name: "box", OS: "linux", Arch: "amd64"}
	join := func(correlation string, scopes ...string) string {
		issued, err := f.svc.IssueCodeForEnrollment(f.ctx, "", scopes, 0, correlation)
		require.NoError(t, err)
		id, err := f.svc.Redeem(f.ctx, issued.Code, key, facts)
		require.NoError(t, err)
		return id
	}
	id := join("first", "demo:read", "demo:write")

	// Onboarding again with fewer, or with none, leaves what it had.
	require.Equal(t, id, join("fewer", "other:read"))
	require.Equal(t, id, join("none"))
	// So does asking again and being approved with less.
	request, err := f.svc.RequestPairing(f.ctx, key, facts)
	require.NoError(t, err)
	_, again, err := f.svc.Approve(f.ctx, request.ID, true, []string{"demo:read"})
	require.NoError(t, err)
	require.Equal(t, id, again)

	require.ElementsMatch(t, []string{"demo:read", "demo:write", "other:read"}, f.reg.updates[id])
}
