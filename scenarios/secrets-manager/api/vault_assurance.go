package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"
)

func (p *PasswordManager) issueAssurance(ctx context.Context, workspace, actor, operation, requestDigest string) (string, time.Time, error) {
	if strings.HasPrefix(operation, "approve-access-request:") && strings.TrimSpace(requestDigest) == "" {
		return "", time.Time{}, errAssuranceRequired
	}
	if operation == "" {
		return "", time.Time{}, errors.New("assurance operation is required")
	}
	raw := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	digest := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(digest[:])
	expires := time.Now().UTC().Add(2 * time.Minute)
	record := assuranceRecord{Workspace: workspace, Actor: actor, Operation: operation, Request: requestDigest, Expires: expires}
	if p.memory {
		p.mu.Lock()
		p.assurance[key] = record
		p.mu.Unlock()
		return token, expires, nil
	}
	_, err := p.db.ExecContext(ctx, `INSERT INTO pm_assurance_tokens(digest,workspace_id,actor_id,operation,request_digest,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, key, workspace, actor, operation, requestDigest, expires)
	return token, expires, err
}

func (p *PasswordManager) consumeAssurance(ctx context.Context, workspace, actor, operation, expectedRequest, token string) error {
	if authorizationPolicy.Current().Open() {
		return nil
	}
	if token == "" {
		return errAssuranceRequired
	}
	digest := sha256.Sum256([]byte(token))
	key := hex.EncodeToString(digest[:])
	if p.memory {
		p.mu.Lock()
		defer p.mu.Unlock()
		r, ok := p.assurance[key]
		if !ok || !r.validFor(workspace, actor, operation, expectedRequest) {
			return errAssuranceRequired
		}
		r.Consumed = true
		p.assurance[key] = r
		return nil
	}
	return p.consumeStoredAssurance(ctx, key, workspace, actor, operation, expectedRequest)
}

func (p *PasswordManager) consumeStoredAssurance(ctx context.Context, key, workspace, actor, operation, expectedRequest string) error {
	var r assuranceRecord
	var expires string
	err := p.db.QueryRowContext(ctx, `SELECT workspace_id,actor_id,operation,request_digest,expires_at FROM pm_assurance_tokens WHERE digest=$1 AND consumed_at IS NULL`, key).Scan(&r.Workspace, &r.Actor, &r.Operation, &r.Request, &expires)
	r.Expires = parseTime(expires)
	if err != nil || !r.validFor(workspace, actor, operation, expectedRequest) {
		return errAssuranceRequired
	}
	result, err := p.db.ExecContext(ctx, `UPDATE pm_assurance_tokens SET consumed_at=CURRENT_TIMESTAMP WHERE digest=$1 AND consumed_at IS NULL`, key)
	if err != nil {
		return errAssuranceRequired
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return errAssuranceRequired
	}
	return nil
}

func (r assuranceRecord) validFor(workspace, actor, operation, request string) bool {
	return !r.Consumed && !time.Now().After(r.Expires) && r.Workspace == workspace && r.Actor == actor && r.Operation == operation && r.Request == request
}
