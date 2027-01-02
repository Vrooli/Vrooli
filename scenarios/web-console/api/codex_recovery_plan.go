package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"web-console/backends/codex"
	sessionsH "web-console/handlers/sessions"
	intsessions "web-console/internal/sessions"
	"web-console/internal/sessionstore"
)

func sharedCodexHomePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".codex")
}

// A shared transcript is never a retention target. Only the per-pane
// binding and resume offset live under Web Console's state root.
func sharedCodexMarker(id, path string) string {
	return filepath.Join(resolveSessionStateRoot(), "codex-bindings", id, fmt.Sprintf("%x%s", sha256.Sum256([]byte(path)), resumeOffsetSuffix))
}

func sharedCodexBinding(id, path string) bool {
	if !validAgentHomeID(id) || path == "" {
		return false
	}
	info, err := os.Lstat(sharedCodexMarker(id, path))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	home := sharedCodexHomePath()
	return home != "" && ownedCodexRollout(filepath.Join(home, "sessions"), path)
}

// A private home takes precedence even if incomplete. Never substitute a
// different profile when a private rollout is missing or unreadable.
func privateCodexThread(root string, old sessionstore.Metadata) (string, bool) {
	if !validAgentHomeID(old.ID) {
		return "", true
	}
	home := codex.SessionHomePath(root, old.ID)
	info, err := os.Lstat(home)
	if os.IsNotExist(err) {
		// A deleted private home is still private. A shared profile can contain
		// another copy of the same thread with different checkpoints or settings.
		rel, relErr := filepath.Rel(filepath.Join(home, "sessions"), old.LastRolloutPath)
		return "", old.LastRolloutPath != "" && relErr == nil && filepath.IsLocal(rel)
	}
	id := intsessions.CodexResumeID(old)
	if err != nil || !info.IsDir() || id == "" {
		return "", true
	}
	thread, _ := resolveCodexRollout(home, id, old.LastRolloutPath)
	return thread, true
}

// Most rows point at their exact root. Only search the session tree for a
// missing/stale pointer or to resolve a child back to its original parent.
func resolveCodexRollout(home, id, pinned string) (string, string) {
	return lookupCodexRollout(home, id, pinned, func(id string) (string, string) { return codex.ResumeRoot(home, id) })
}

func lookupCodexRollout(home, id, pinned string, lookup func(string) (string, string)) (string, string) {
	if id == "" {
		return "", ""
	}
	if pinned != "" && ownedCodexRollout(filepath.Join(home, "sessions"), pinned) {
		if record, ok := codex.ReadRolloutRoot(pinned); ok && !record.SubAgent && record.ThreadID == id {
			return id, pinned
		}
	}
	return lookup(id)
}

func interruptedCodexHistory(ctx context.Context) func(sessionstore.Metadata) (string, bool) {
	home := sharedCodexHomePath()
	root := resolveSessionStateRoot()
	lookup := codex.NewResumeLookup(ctx, home)
	// lookupCodexRollout already verifies pinned paths. Validate discovered
	// replacements here so each result needs only one filesystem ownership check.
	discover := func(id string) (string, string) {
		thread, path := lookup(id)
		if thread == "" || !ownedCodexRollout(filepath.Join(home, "sessions"), path) {
			return "", ""
		}
		return thread, path
	}
	return func(meta sessionstore.Metadata) (string, bool) {
		if thread, private := privateCodexThread(root, meta); private {
			return "", thread != ""
		}
		// Older external launchers never recorded a path. Only an explicit
		// launch can resolve their profile, and inventory must not guess one.
		if meta.LastRolloutPath == "" {
			return "", true
		}
		if home == "" {
			return "", false
		}
		thread, path := lookupCodexRollout(home, intsessions.CodexResumeID(meta), meta.LastRolloutPath, discover)
		return path, thread != ""
	}
}

func codexHistoryPresent(meta sessionstore.Metadata) bool {
	if meta.Status == sessionstore.StatusAwaitingRecovery && meta.ArchivedAt.IsZero() {
		_, present := interruptedCodexHistory(context.Background())(meta)
		return present
	}
	if thread, private := privateCodexThread(resolveSessionStateRoot(), meta); private {
		return thread != ""
	}
	if !sharedCodexBinding(meta.ID, meta.LastRolloutPath) {
		return false
	}
	record, ok := codex.ReadRolloutRoot(meta.LastRolloutPath)
	return ok && !record.SubAgent && record.ThreadID == intsessions.CodexResumeID(meta)
}

func (s *Server) planCodexRecovery(old sessionstore.Metadata) sessionsH.AgentRecovery {
	root := resolveSessionStateRoot()
	if thread, private := privateCodexThread(root, old); private {
		if thread == "" {
			return sessionsH.AgentRecovery{}
		}
		old.AgentSessionID = thread
		return sessionsH.AgentRecovery{
			ThreadID: thread, Private: true,
			Environment: func(id string) map[string]string {
				return map[string]string{"CODEX_HOME": codex.SessionHomePath(root, id)}
			},
			Prepare: func(ctx context.Context, id string) (string, error) { return s.copyCodexHome(ctx, old, id) },
		}
	}
	home := sharedCodexHomePath()
	// Legacy installations can use an external launcher with no local
	// transcript. Never infer ownership from an arbitrary stored path.
	legacy := sessionsH.AgentRecovery{ThreadID: old.AgentSessionID}
	if home == "" {
		if old.LastRolloutPath != "" {
			return sessionsH.AgentRecovery{}
		}
		return legacy
	}
	thread, path := resolveCodexRollout(home, old.AgentSessionID, old.LastRolloutPath)
	if thread == "" {
		if old.LastRolloutPath != "" {
			return sessionsH.AgentRecovery{}
		}
		return legacy
	}
	if !ownedCodexRollout(filepath.Join(home, "sessions"), path) {
		return sessionsH.AgentRecovery{}
	}
	return sessionsH.AgentRecovery{
		ThreadID: thread,
		Claim: func(ctx context.Context) (func(), bool, error) {
			if _, busy := s.sharedCodexClaims.LoadOrStore(path, struct{}{}); busy {
				return nil, true, nil
			}
			release := func() { s.sharedCodexClaims.Delete(path) }
			live, err := s.sessionStore.LiveCodexRollouts(ctx)
			if err != nil {
				release()
				return nil, false, err
			}
			for owner, pinned := range live {
				if owner != old.ID && pinned == path {
					release()
					return nil, true, nil
				}
			}
			return release, false, nil
		},
		Environment: func(string) map[string]string { return map[string]string{"CODEX_HOME": home} },
		Prepare: func(ctx context.Context, id string) (string, error) {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			record, ok := codex.ReadRolloutRoot(path)
			if !ok || record.SubAgent || record.ThreadID != thread {
				return "", fmt.Errorf("shared Codex thread changed during recovery")
			}
			if !validAgentHomeID(id) {
				return "", os.ErrInvalid
			}
			marker := sharedCodexMarker(id, path)
			if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
				return "", err
			}
			if err := markResumeOffset(path, marker); err != nil {
				return "", err
			}
			return path, nil
		},
	}
}
