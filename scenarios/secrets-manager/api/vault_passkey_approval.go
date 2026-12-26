package main

import (
	"context"
	"net/http"
	"strings"
)

// Both assertion flows use WebAuthn's login ceremony. Bind the challenge to
// the exact action in server state so unlock and approval cannot substitute.
type passkeyIntent struct {
	purpose, operation, digest string
}

func (q passkeyRequest) intent() passkeyIntent {
	purpose, _, _ := strings.Cut(strings.TrimPrefix(q.endpoint, "/"), "/")
	return passkeyIntent{purpose, q.input.Operation, q.input.RequestDigest}
}

// Accept only canonical operation names consumed by verifyDecision. A
// bare operation is the job duration. The optional account choice comes last.
func (in passkeyInput) approvalTerms() (string, string, bool, error) {
	raw, ok := strings.CutPrefix(in.Operation, approvalAssuranceOperation(""))
	if !ok || in.RequestDigest == "" {
		return "", "", false, errAccessDenied
	}
	raw, newAccount := strings.CutSuffix(raw, ":new_account")
	id, duration, explicit := strings.Cut(raw, ":")
	if id == "" || explicit && duration != "once" && duration != "always" {
		return "", "", false, errAccessDenied
	}
	if !explicit {
		duration = "job"
	}
	return id, duration, newAccount, nil
}

// Check both sides of user verification. The final decision still runs the
// full normal approval transaction and consumes the ordinary one-use token.
func (p *PasswordManager) validatePasskeyApproval(ctx context.Context, in passkeyInput) error {
	id, duration, newAccount, err := in.approvalTerms()
	if err != nil {
		return err
	}
	req, err := p.getAccessRequest(ctx, "local", id)
	if err != nil {
		return err
	}
	if err = req.checkDecision("local-owner", in.RequestDigest, "approved"); err != nil {
		return err
	}
	if err = p.checkApprovalScope(ctx, req, "approved", duration); err != nil {
		return err
	}
	if err = req.applyDuration(duration, "approved"); err != nil {
		return err
	}
	if _, err = req.loginDecisionReason(jobLoginInput{LoginNewAccount: newAccount}, "", "approved"); err != nil {
		return err
	}
	_, err = req.decisionStatus("approved", duration)
	return err
}

func (v *privateVault) issuePasskeyApproval(w http.ResponseWriter, r *http.Request, in passkeyInput) error {
	p := v.manager
	p.policyMu.Lock()
	defer p.policyMu.Unlock()
	if err := p.validatePasskeyApproval(r.Context(), in); err != nil {
		return err
	}
	token, expires, err := p.issueAssurance(r.Context(), "local", "local-owner", in.Operation, in.RequestDigest)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, map[string]any{"assurance_token": token, "expires_at": expires, "operation": in.Operation})
	return nil
}
