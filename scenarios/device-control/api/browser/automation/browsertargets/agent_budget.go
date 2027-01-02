package browsertargets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	platform "github.com/vrooli/platform-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

type agentBudget struct {
	Workspace bool      `json:"workspace"`
	ExpiresAt time.Time `json:"expires_at"`
	Actions   int64     `json:"actions,omitempty"`
	Bytes     int64     `json:"bytes,omitempty"`
}

// ReserveLegacyGrant prevents an ordinary managed session and a workspace
// target from spending independent budgets for the same run grant. The
// ordinary-session admission owner calls it after verifying the run.
func (s *Service) ReserveLegacyGrant(ctx context.Context, runID uuid.UUID, grant string, duration time.Duration) error {
	if duration <= 0 {
		return sessionpermission.ErrDenied
	}
	return s.updateAgentBudget(ctx, runID, grant, agentBudget{ExpiresAt: s.now().Add(duration)}, 0, 0)
}

func (s *Service) chargeAgent(ctx context.Context, policy AgentPolicy, actions, size int64) error {
	return s.updateAgentBudget(ctx, policy.RunID, policy.GrantReceipt, agentBudget{
		Workspace: true, ExpiresAt: policy.ExpiresAt, Actions: actions, Bytes: size,
	}, policy.MaxActions, policy.MaxBytes)
}

func (s *Service) updateAgentBudget(ctx context.Context, runID uuid.UUID, grant string, charge agentBudget, maxActions, maxBytes int64) error {
	if runID == uuid.Nil || grant == "" || !s.now().Before(charge.ExpiresAt) ||
		(charge.Workspace && (maxActions <= 0 || maxBytes <= 0)) {
		return sessionpermission.ErrDenied
	}
	if s.agentBudgetPath == "" {
		return ErrUnavailable
	}
	files := profiles.OSFileSystem{}
	if err := files.MkdirAll(filepath.Dir(s.agentBudgetPath), 0o700); err != nil {
		return ErrUnavailable
	}
	lockCtx, cancel := context.WithTimeout(ctx, maintenanceTimeout)
	defer cancel()
	unlock, err := platform.AcquireFileLockContext(lockCtx, s.agentBudgetPath+".lock")
	if err != nil {
		return ErrUnavailable
	}
	defer unlock()
	now := s.now()
	if !now.Before(charge.ExpiresAt) || ctx.Err() != nil {
		return sessionpermission.ErrDenied
	}
	budgets := make(map[string]agentBudget)
	raw, err := files.ReadFile(s.agentBudgetPath)
	if err == nil {
		if json.Unmarshal(raw, &budgets) != nil || budgets == nil {
			return ErrUnavailable
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ErrUnavailable
	}
	for key, budget := range budgets {
		if !now.Before(budget.ExpiresAt) {
			delete(budgets, key)
		}
	}
	digest := sha256.Sum256([]byte(runID.String() + "\x00" + grant))
	key := hex.EncodeToString(digest[:])
	used, exists := budgets[key]
	if exists && used.Workspace != charge.Workspace {
		return fmt.Errorf("%w: this run grant already uses another browser session mode", sessionpermission.ErrDenied)
	}
	if charge.Workspace && (charge.Actions > maxActions-used.Actions || charge.Bytes > maxBytes-used.Bytes) {
		return fmt.Errorf("%w: workspace browser budget exhausted", sessionpermission.ErrDenied)
	}
	used.Workspace = charge.Workspace
	if charge.ExpiresAt.After(used.ExpiresAt) {
		used.ExpiresAt = charge.ExpiresAt
	}
	used.Actions += charge.Actions
	used.Bytes += charge.Bytes
	budgets[key] = used
	raw, err = json.Marshal(budgets)
	if err != nil || files.WriteFileAtomic(s.agentBudgetPath, raw, 0o600) != nil {
		return ErrUnavailable
	}
	return nil
}
