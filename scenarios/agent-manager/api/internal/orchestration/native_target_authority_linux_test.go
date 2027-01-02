//go:build linux

package orchestration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"agent-manager/internal/adapters/webconsole"
	runidentity "agent-manager/internal/identity"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliutil"
)

type nativeTargetProofFixture struct {
	mu    sync.Mutex
	proof webconsole.NativeInvocation
	err   error
}

func (f *nativeTargetProofFixture) ReadNativeInvocation(_ context.Context, expected webconsole.NativeInvocationBinding) (webconsole.NativeInvocation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return webconsole.NativeInvocation{}, f.err
	}
	if f.proof.SessionID != expected.SessionID || f.proof.Owner != expected.Owner || f.proof.ThreadID != expected.ThreadID {
		return webconsole.NativeInvocation{}, errors.New("fixture proof owner mismatch")
	}
	return f.proof, nil
}

func (f *nativeTargetProofFixture) setProof(proof webconsole.NativeInvocation, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proof, f.err = proof, err
}

func newNativeTargetFixture(t *testing.T) (*Orchestrator, *nativeTargetProofFixture, NativeTargetSelection) {
	t.Helper()
	root, err := cliutil.ObserveProcessBinding(os.Getpid())
	require.NoError(t, err)
	binding := webconsole.NativeInvocationBinding{
		SessionID: uuid.NewString(), Owner: "fixture-owner", ThreadID: "fixture-thread", Generation: "fixture-generation",
	}
	fixture := &nativeTargetProofFixture{
		proof: webconsole.NativeInvocation{NativeInvocationBinding: binding, TurnID: "turn-one", Process: &root},
	}
	o := New(nil, nil, nil, WithIdentitySecret([]byte("test-secret-different-from-live-authority")), WithNativeInvocationReader(fixture))
	return o, fixture, NativeTargetSelection{
		Kind: "browser", TargetID: uuid.NewString(), OwnerSubject: binding.Owner, WebConsoleSessionID: binding.SessionID,
		ThreadID: binding.ThreadID, BrowserOrigin: "https://example.test",
	}
}

func TestNativeTargetGrantAuthenticatesExactTargetAndInvocation(t *testing.T) {
	o, fixture, selection := newNativeTargetFixture(t)
	ctx := t.Context()
	first, err := o.AuthorizeNativeTargetShare(ctx, selection)
	require.NoError(t, err)
	selection.RunID = first.RunID
	retry, err := o.AuthorizeNativeTargetShare(ctx, selection)
	require.NoError(t, err)
	require.Equal(t, first, retry)
	token := o.nativeTargetToken(first.GrantReceipt)
	require.True(t, IsNativeTargetCredential(token))
	require.True(t, IsNativeTargetGrantReceipt(first.GrantReceipt))
	_, err = runidentity.VerifyToken(token, o.identitySecret)
	require.Error(t, err)
	verified, err := o.VerifyNativeTargetGrant(ctx, "browser", selection.TargetID, token, first.GrantReceipt)
	require.NoError(t, err)
	require.Equal(t, first, verified)

	_, err = o.VerifyNativeTargetGrant(ctx, "device", selection.TargetID, token, first.GrantReceipt)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	_, err = o.VerifyNativeTargetGrant(ctx, "browser", uuid.NewString(), token, first.GrantReceipt)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	_, err = o.VerifyNativeTargetGrant(ctx, "browser", first.TargetID, token, first.GrantReceipt+"1")
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	tampered := first
	tampered.BrowserOrigin = "https://wrong.test"
	_, err = o.NativeTargetGrantActive(ctx, tampered)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	tampered = first
	tampered.ExpiresAt = tampered.ExpiresAt.Add(time.Second)
	_, err = o.NativeTargetGrantActive(ctx, tampered)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	changedOrigin := selection
	changedOrigin.BrowserOrigin = "https://another.test"
	_, err = o.AuthorizeNativeTargetShare(ctx, changedOrigin)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	foreign := selection
	foreign.OwnerSubject = "someone-else"
	_, err = o.AuthorizeNativeTargetShare(ctx, foreign)
	require.Error(t, err)
	unapprovedReturn := selection
	unapprovedReturn.TargetID = uuid.NewString()
	_, err = o.AuthorizeNativeTargetShare(ctx, unapprovedReturn)
	require.ErrorIs(t, err, ErrNativeTargetRefused)

	oldProof := fixture.proof
	fixture.setProof(oldProof, errors.New("provider temporarily unavailable"))
	_, err = o.NativeTargetGrantActive(ctx, first)
	require.ErrorIs(t, err, ErrNativeTargetUnavailable)
	fixture.setProof(oldProof, webconsole.ErrNativeInvocationEnded)
	active, err := o.NativeTargetGrantActive(ctx, first)
	require.NoError(t, err)
	require.False(t, active)

	replaced := oldProof
	replaced.TurnID = "turn-two"
	fixture.setProof(replaced, nil)
	_, err = o.AuthorizeNativeTargetShare(ctx, selection)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	_, err = o.VerifyNativeTargetGrant(ctx, "browser", selection.TargetID, token, first.GrantReceipt)
	require.ErrorIs(t, err, ErrNativeTargetRefused)
	selection.RunID = uuid.Nil
	second, err := o.AuthorizeNativeTargetShare(ctx, selection)
	require.NoError(t, err)
	require.NotEqual(t, first.RunID, second.RunID)
	require.NotEqual(t, first.GrantReceipt, second.GrantReceipt)

	pidReused := *replaced.Process
	pidReused.Start = "42"
	replaced.Process = &pidReused
	fixture.setProof(replaced, nil)
	active, err = o.NativeTargetGrantActive(ctx, second)
	require.NoError(t, err)
	require.False(t, active)

	idle := webconsole.NativeInvocation{NativeInvocationBinding: oldProof.NativeInvocationBinding}
	fixture.setProof(idle, nil)
	active, err = o.NativeTargetGrantActive(ctx, second)
	require.NoError(t, err)
	require.False(t, active)
}

func TestNativeTargetGrantConcurrentShareAndExpiry(t *testing.T) {
	o, fixture, selection := newNativeTargetFixture(t)
	now := time.Now()
	o.clock = func() time.Time { return now }
	const shares = 32
	type result struct {
		grant NativeTargetAuthorization
		err   error
	}
	results := make(chan result, shares)
	for range shares {
		go func() {
			grant, err := o.AuthorizeNativeTargetShare(t.Context(), selection)
			results <- result{grant, err}
		}()
	}
	first := <-results
	require.NoError(t, first.err)
	for range shares - 1 {
		next := <-results
		require.NoError(t, next.err)
		require.Equal(t, first.grant, next.grant)
	}
	// Another target in the same turn carries the same audit identity and
	// deadline while retaining its own eligibility receipt.
	secondSelection := selection
	secondSelection.Kind, secondSelection.TargetID, secondSelection.BrowserOrigin = "device", "fixture-device", ""
	second, err := o.AuthorizeNativeTargetShare(t.Context(), secondSelection)
	require.NoError(t, err)
	require.Equal(t, first.grant.RunID, second.RunID)
	require.Equal(t, first.grant.ExpiresAt, second.ExpiresAt)
	require.NotEqual(t, first.grant.GrantReceipt, second.GrantReceipt)

	restarted := New(nil, nil, nil, WithIdentitySecret(o.identitySecret), WithNativeInvocationReader(fixture), WithClock(o.clock))
	_, err = restarted.NativeTargetGrantActive(t.Context(), first.grant)
	require.ErrorIs(t, err, ErrNativeTargetUnavailable)
	now = first.grant.ExpiresAt
	active, err := o.NativeTargetGrantActive(t.Context(), first.grant)
	require.NoError(t, err)
	require.False(t, active)
	active, err = restarted.NativeTargetGrantActive(t.Context(), first.grant)
	require.NoError(t, err)
	require.False(t, active)
}

func TestNativeTargetGrantDetectsExitedProcessWhenConsoleUnavailable(t *testing.T) {
	o, fixture, selection := newNativeTargetFixture(t)
	owner := exec.Command("sleep", "30")
	require.NoError(t, owner.Start())
	t.Cleanup(func() {
		if owner.ProcessState == nil {
			_ = owner.Process.Kill()
			_ = owner.Wait()
		}
	})
	binding, err := cliutil.ObserveProcessBinding(owner.Process.Pid)
	require.NoError(t, err)
	proof := fixture.proof
	proof.Process = &binding
	fixture.setProof(proof, nil)
	grant, err := o.AuthorizeNativeTargetShare(t.Context(), selection)
	require.NoError(t, err)
	require.NoError(t, owner.Process.Kill())
	_ = owner.Wait()
	fixture.setProof(proof, errors.New("cannot reach owner"))
	active, err := o.NativeTargetGrantActive(t.Context(), grant)
	require.NoError(t, err)
	require.False(t, active)
}

type nativeTargetBrokerReply struct {
	Status     int
	Credential nativeTargetCredential
	Code       string
}

func TestNativeTargetBrokerRequiresKernelDescendantAndRechecksTurn(t *testing.T) {
	o, fixture, selection := newNativeTargetFixture(t)
	dir, err := os.MkdirTemp("", "aquila-broker-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("TMPDIR", dir)
	t.Setenv(cliutil.EnvInstanceVariant, "native-target-fixture")
	socket := cliutil.WorkspaceTargetCredentialSocket()
	require.NotEqual(t, cliutil.AgentCredentialSocket(), socket)
	stop, err := o.StartAuthorizationBroker()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, stop()) })
	transport := newNativeTargetTestTransport(socket)
	defer transport.CloseIdleConnections()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://unix/credential", nil)
	require.NoError(t, err)
	ordinary, err := (&http.Client{Transport: transport}).Do(req)
	require.NoError(t, err)
	require.NoError(t, ordinary.Body.Close())
	require.Equal(t, http.StatusNotFound, ordinary.StatusCode)

	caller := func() nativeTargetBrokerReply {
		ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNativeTargetBrokerChildHelper$")
		cmd.Env = append(os.Environ(), "AQUILA_BROKER_TEST_SOCKET="+socket, "AQUILA_BROKER_TEST_TARGET="+selection.TargetID)
		output, err := cmd.Output()
		require.NoError(t, err)
		var response nativeTargetBrokerReply
		require.NoError(t, json.Unmarshal(output, &response))
		return response
	}
	unenrolled := caller()
	require.Equal(t, http.StatusNotFound, unenrolled.Status)
	require.Equal(t, "native_target_not_enrolled", unenrolled.Code)

	first, err := o.AuthorizeNativeTargetShare(t.Context(), selection)
	require.NoError(t, err)
	parent, err := readNativeTargetBrokerTestReply(t.Context(), socket, selection.TargetID)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, parent.Status, "the proof process itself is not a tool descendant")
	credential := caller()
	require.Equal(t, http.StatusOK, credential.Status)
	require.Equal(t, first.GrantReceipt, credential.Credential.GrantReceipt)
	_, err = o.VerifyNativeTargetGrant(t.Context(), "browser", selection.TargetID, credential.Credential.Token, credential.Credential.GrantReceipt)
	require.NoError(t, err)

	proof := fixture.proof
	fixture.setProof(proof, errors.New("cannot observe owner"))
	require.Equal(t, http.StatusServiceUnavailable, caller().Status)
	proof.TurnID = "turn-two"
	fixture.setProof(proof, nil)
	require.Equal(t, http.StatusForbidden, caller().Status)
	next, err := o.AuthorizeNativeTargetShare(t.Context(), selection)
	require.NoError(t, err)
	credential = caller()
	require.Equal(t, http.StatusOK, credential.Status)
	require.Equal(t, next.GrantReceipt, credential.Credential.GrantReceipt)
}

func TestNativeTargetBrokerChildHelper(t *testing.T) {
	socket := os.Getenv("AQUILA_BROKER_TEST_SOCKET")
	if socket == "" {
		return
	}
	response, err := readNativeTargetBrokerTestReply(t.Context(), socket, os.Getenv("AQUILA_BROKER_TEST_TARGET"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(response); err != nil {
		t.Fatal(err)
	}
	os.Exit(0)
}

func readNativeTargetBrokerTestReply(ctx context.Context, socket, target string) (nativeTargetBrokerReply, error) {
	transport := newNativeTargetTestTransport(socket)
	defer transport.CloseIdleConnections()
	query := url.Values{"kind": {"browser"}, "target": {target}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://unix"+nativeTargetCredentialPath+"?"+query.Encode(), nil)
	if err != nil {
		return nativeTargetBrokerReply{}, err
	}
	resp, err := (&http.Client{Transport: transport}).Do(req)
	if err != nil {
		return nativeTargetBrokerReply{}, err
	}
	defer resp.Body.Close()
	response := nativeTargetBrokerReply{Status: resp.StatusCode}
	decoder := json.NewDecoder(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode == http.StatusOK {
		err = decoder.Decode(&response.Credential)
	} else {
		var message struct{ Code string }
		err = decoder.Decode(&message)
		response.Code = message.Code
	}
	return response, err
}

func newNativeTargetTestTransport(socket string) *http.Transport {
	return &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
}
