// This file verifies native workspace target grants and their run bindings.
package orchestration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"agent-manager/internal/adapters/webconsole"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/cliutil"
)

var (
	ErrNativeTargetRefused     = errors.New("native workspace target grant refused")
	ErrNativeTargetUnavailable = errors.New("native workspace target authority unavailable")
	errNativeTargetNotEnrolled = errors.New("native workspace target not enrolled")
)

const (
	nativeTargetReceiptPrefix = "aquila-native-target-grant:v1:"
	nativeTargetTokenPrefix   = "aquila-native-target:v1:"
	nativeTargetGrantTTL      = time.Hour
	maxNativeTargetGrants     = 4096
)

// NativeTargetSelection carries the exact subject, session and thread selected
// by the authenticated Web Console gateway. The optional run ID pins a return
// to a prior native invocation. The gateway supplies a browser's current origin.
type NativeTargetSelection struct {
	Kind, TargetID, OwnerSubject, WebConsoleSessionID, ThreadID string
	BrowserOrigin                                               string
	RunID                                                       uuid.UUID
}

// NativeTargetAuthorization is eligibility for a provider-owned exclusive
// turn. RunID names an exact native invocation for auditing and does not name
// a managed run or confer any of its capabilities.
type NativeTargetAuthorization struct {
	Kind                string    `json:"kind"`
	TargetID            string    `json:"target_id"`
	RunID               uuid.UUID `json:"run_id"`
	OwnerKey            string    `json:"owner_key"`
	GrantReceipt        string    `json:"grant_receipt,omitempty"`
	BrowserOrigin       string    `json:"browser_origin,omitempty"`
	InvocationStartedAt time.Time `json:"invocation_started_at"`
	ExpiresAt           time.Time `json:"expires_at"`
}

type nativeInvocation struct {
	Binding webconsole.NativeInvocationBinding
	TurnID  string
	Process cliutil.ProcessBinding
}

type nativeTargetGrant struct {
	decision   NativeTargetAuthorization
	invocation nativeInvocation
}

type nativeTargetKey struct {
	kind, target string
	run          uuid.UUID
}

// Enrollment lives with the local credential broker. After the owner
// restarts, an outstanding signed receipt reports uncertainty until the
// operator shares the current invocation again or the receipt expires.
type nativeTargetAuthority struct {
	reader webconsole.NativeInvocationReader
	mu     sync.Mutex
	grants map[nativeTargetKey]nativeTargetGrant
}

func WithNativeInvocationReader(reader webconsole.NativeInvocationReader) Option {
	return func(o *Orchestrator) { o.nativeTargets.reader = reader }
}

func IsNativeTargetCredential(token string) bool {
	return strings.HasPrefix(token, nativeTargetTokenPrefix)
}

func IsNativeTargetGrantReceipt(receipt string) bool {
	return strings.HasPrefix(receipt, nativeTargetReceiptPrefix)
}

func validNativeTargetSelector(kind, target string) bool {
	if target == "" || len(target) > 512 || strings.TrimSpace(target) != target {
		return false
	}
	switch kind {
	case "browser":
		id, err := uuid.Parse(target)
		return err == nil && id != uuid.Nil && id.String() == target
	case "device":
		return !strings.ContainsAny(target, "\x00\r\n/?#")
	default:
		return false
	}
}

func validNativeBrowserOrigin(origin string) bool {
	u, err := url.Parse(origin)
	return err == nil && len(origin) <= 512 && u.Opaque == "" && u.User == nil &&
		(u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.Host == strings.ToLower(u.Host) && !strings.Contains(u.Host, "*") &&
		origin == u.Scheme+"://"+u.Host
}

func (o *Orchestrator) AuthorizeNativeTargetShare(ctx context.Context, selection NativeTargetSelection) (NativeTargetAuthorization, error) {
	var zero NativeTargetAuthorization
	if !validNativeTargetSelector(selection.Kind, selection.TargetID) ||
		selection.OwnerSubject == "" || selection.WebConsoleSessionID == "" || selection.ThreadID == "" ||
		(selection.Kind == "browser" && !validNativeBrowserOrigin(selection.BrowserOrigin)) ||
		(selection.Kind == "device" && selection.BrowserOrigin != "") {
		return zero, ErrNativeTargetRefused
	}
	expected := webconsole.NativeInvocationBinding{
		SessionID: selection.WebConsoleSessionID, Owner: selection.OwnerSubject, ThreadID: selection.ThreadID,
	}
	invocation, err := o.readNativeTargetInvocation(ctx, expected)
	if err != nil {
		return zero, err
	}
	raw, err := json.Marshal(invocation)
	if err != nil {
		return zero, fmt.Errorf("%w: encode invocation: %v", ErrNativeTargetUnavailable, err)
	}
	runID := uuid.NewSHA1(uuid.NameSpaceOID, o.nativeTargetMAC("invocation", raw))
	if selection.RunID != uuid.Nil && selection.RunID != runID {
		return zero, ErrNativeTargetRefused
	}

	authority := &o.nativeTargets
	authority.mu.Lock()
	defer authority.mu.Unlock()
	now := o.now().UTC()
	key := nativeTargetKey{selection.Kind, selection.TargetID, runID}
	if existing, ok := authority.grants[key]; ok {
		if !now.Before(existing.decision.ExpiresAt) || existing.decision.BrowserOrigin != selection.BrowserOrigin {
			return zero, ErrNativeTargetRefused
		}
		return existing.decision, nil
	}
	if selection.RunID != uuid.Nil {
		return zero, ErrNativeTargetRefused
	}
	firstObserved := now
	for storedKey, grant := range authority.grants {
		if storedKey.run == runID {
			if grant.decision.InvocationStartedAt.Before(firstObserved) {
				firstObserved = grant.decision.InvocationStartedAt
			}
			continue
		}
		if !now.Before(grant.decision.ExpiresAt) {
			delete(authority.grants, storedKey)
		}
	}
	deadline := firstObserved.Add(nativeTargetGrantTTL)
	if !now.Before(deadline) {
		return zero, ErrNativeTargetRefused
	}
	if len(authority.grants) >= maxNativeTargetGrants {
		return zero, ErrNativeTargetUnavailable
	}
	owner := sha256.Sum256([]byte(selection.OwnerSubject))
	decision := NativeTargetAuthorization{
		Kind: selection.Kind, TargetID: selection.TargetID, RunID: runID,
		OwnerKey: hex.EncodeToString(owner[:]), BrowserOrigin: selection.BrowserOrigin,
		InvocationStartedAt: firstObserved, ExpiresAt: deadline,
	}
	payload, err := json.Marshal(decision)
	if err != nil {
		return zero, fmt.Errorf("%w: encode target grant: %v", ErrNativeTargetUnavailable, err)
	}
	decision.GrantReceipt = nativeTargetReceiptPrefix + base64.RawURLEncoding.EncodeToString(payload) +
		"." + base64.RawURLEncoding.EncodeToString(o.nativeTargetMAC("receipt", payload))
	if authority.grants == nil {
		authority.grants = make(map[nativeTargetKey]nativeTargetGrant)
	}
	authority.grants[key] = nativeTargetGrant{decision, invocation}
	return decision, nil
}

func (o *Orchestrator) VerifyNativeTargetGrant(ctx context.Context, kind, target, token, receipt string) (NativeTargetAuthorization, error) {
	var zero NativeTargetAuthorization
	if !IsNativeTargetCredential(token) || !validNativeTargetSelector(kind, target) {
		return zero, ErrNativeTargetRefused
	}
	decision, err := o.readNativeTargetReceipt(receipt)
	if err != nil {
		return zero, err
	}
	if decision.Kind != kind || decision.TargetID != target ||
		!hmac.Equal([]byte(token), []byte(o.nativeTargetToken(receipt))) {
		return zero, ErrNativeTargetRefused
	}
	active, err := o.nativeTargetDecisionActive(ctx, decision)
	if err != nil {
		return zero, err
	}
	if !active {
		return zero, ErrNativeTargetRefused
	}
	return decision, nil
}

// NativeTargetGrantActive distinguishes a definitive loss of eligibility
// from an unavailable proof authority. The provider owns lease reconciliation.
func (o *Orchestrator) NativeTargetGrantActive(ctx context.Context, prior NativeTargetAuthorization) (bool, error) {
	decision, err := o.readNativeTargetReceipt(prior.GrantReceipt)
	if err != nil {
		return false, err
	}
	if decision.Kind != prior.Kind || decision.TargetID != prior.TargetID || decision.RunID != prior.RunID ||
		decision.OwnerKey != prior.OwnerKey || !decision.ExpiresAt.Equal(prior.ExpiresAt) ||
		(prior.BrowserOrigin != "" && decision.BrowserOrigin != prior.BrowserOrigin) ||
		(!prior.InvocationStartedAt.IsZero() && !decision.InvocationStartedAt.Equal(prior.InvocationStartedAt)) {
		return false, ErrNativeTargetRefused
	}
	return o.nativeTargetDecisionActive(ctx, decision)
}

func (o *Orchestrator) nativeTargetDecisionActive(ctx context.Context, decision NativeTargetAuthorization) (bool, error) {
	if !o.now().Before(decision.ExpiresAt) {
		return false, nil
	}
	authority := &o.nativeTargets
	authority.mu.Lock()
	grant, exists := authority.grants[nativeTargetKey{decision.Kind, decision.TargetID, decision.RunID}]
	authority.mu.Unlock()
	if !exists {
		return false, ErrNativeTargetUnavailable
	}
	if !hmac.Equal([]byte(grant.decision.GrantReceipt), []byte(decision.GrantReceipt)) {
		return false, nil
	}
	return o.nativeTargetGrantActive(ctx, grant)
}

func (o *Orchestrator) nativeTargetGrantActive(ctx context.Context, grant nativeTargetGrant) (bool, error) {
	if err := verifyNativeTargetProcess(grant.invocation.Process); errors.Is(err, ErrNativeTargetRefused) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	proof, err := o.readNativeTargetInvocation(ctx, grant.invocation.Binding)
	if errors.Is(err, ErrNativeTargetRefused) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return proof == grant.invocation && o.now().Before(grant.decision.ExpiresAt), nil
}

func (o *Orchestrator) readNativeTargetInvocation(ctx context.Context, expected webconsole.NativeInvocationBinding) (nativeInvocation, error) {
	var zero nativeInvocation
	if o == nil || o.nativeTargets.reader == nil || len(o.identitySecret) < sha256.Size {
		return zero, ErrNativeTargetUnavailable
	}
	proof, err := o.nativeTargets.reader.ReadNativeInvocation(ctx, expected)
	if errors.Is(err, webconsole.ErrNativeInvocationEnded) {
		return zero, ErrNativeTargetRefused
	}
	if err != nil {
		return zero, fmt.Errorf("%w: Web Console invocation proof: %v", ErrNativeTargetUnavailable, err)
	}
	binding := proof.NativeInvocationBinding
	if binding.SessionID != expected.SessionID || binding.Owner != expected.Owner ||
		binding.ThreadID != expected.ThreadID || binding.Generation == "" {
		return zero, ErrNativeTargetUnavailable
	}
	if expected.Generation != "" && binding.Generation != expected.Generation {
		return zero, ErrNativeTargetRefused
	}
	if proof.TurnID == "" && proof.Process == nil {
		return zero, ErrNativeTargetRefused
	}
	if proof.TurnID == "" || proof.Process == nil || proof.Process.PID <= 1 ||
		proof.Process.Boot == "" || proof.Process.Start == "" || proof.Process.Cgroup == "" ||
		proof.Process.UID != os.Getuid() {
		return zero, ErrNativeTargetUnavailable
	}
	if err := verifyNativeTargetProcess(*proof.Process); err != nil {
		return zero, err
	}
	if err := ctx.Err(); err != nil {
		return zero, ErrNativeTargetUnavailable
	}
	return nativeInvocation{binding, proof.TurnID, *proof.Process}, nil
}

func verifyNativeTargetProcess(expected cliutil.ProcessBinding) error {
	process, err := cliutil.ObserveProcessBinding(expected.PID)
	if errors.Is(err, os.ErrNotExist) || (err == nil && process != expected) {
		return ErrNativeTargetRefused
	}
	if err != nil {
		return fmt.Errorf("%w: verify invocation process: %v", ErrNativeTargetUnavailable, err)
	}
	return nil
}

func (o *Orchestrator) readNativeTargetReceipt(receipt string) (NativeTargetAuthorization, error) {
	var zero NativeTargetAuthorization
	if o == nil || len(o.identitySecret) < sha256.Size {
		return zero, ErrNativeTargetUnavailable
	}
	signed, prefixed := strings.CutPrefix(receipt, nativeTargetReceiptPrefix)
	if !prefixed || len(receipt) > 4096 {
		return zero, ErrNativeTargetRefused
	}
	encoded, signature, split := strings.Cut(signed, ".")
	payload, payloadErr := base64.RawURLEncoding.DecodeString(encoded)
	mac, macErr := base64.RawURLEncoding.DecodeString(signature)
	if !split || payloadErr != nil || macErr != nil || !hmac.Equal(mac, o.nativeTargetMAC("receipt", payload)) {
		return zero, ErrNativeTargetRefused
	}
	var decision NativeTargetAuthorization
	if json.Unmarshal(payload, &decision) != nil || decision.GrantReceipt != "" {
		return zero, ErrNativeTargetRefused
	}
	decision.GrantReceipt = receipt
	return decision, nil
}

func (o *Orchestrator) nativeTargetToken(receipt string) string {
	return nativeTargetTokenPrefix + base64.RawURLEncoding.EncodeToString(o.nativeTargetMAC("credential", []byte(receipt)))
}

func (o *Orchestrator) nativeTargetMAC(purpose string, payload []byte) []byte {
	mac := hmac.New(sha256.New, o.identitySecret)
	mac.Write([]byte("aquila-native-target:v1:" + purpose + "\x00"))
	mac.Write(payload)
	return mac.Sum(nil)
}
