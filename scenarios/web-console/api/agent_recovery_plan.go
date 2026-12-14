package main

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"web-console/backends/grok"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

func (s *Server) planAgentRecovery(old sessionstore.Metadata) sessionsH.AgentRecovery {
	switch old.AgentType {
	case sessionstore.AgentClaude:
		return sessionsH.AgentRecovery{Prepare: func(_ context.Context, id string) (string, error) {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			path := claudeTranscriptPath(home, old.CWD, old.AgentSessionID)
			if !validAgentHomeID(id) || !claudeHeaderMatchesProject(path, old.CWD, true) {
				return "", fmt.Errorf("cannot verify Claude history before resume")
			}
			marker := claudeResumeMarker(id, path)
			if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
				return "", err
			}
			// Never give retention ownership of Claude's shared transcript.
			return "", markResumeOffset(path, marker)
		}}
	case sessionstore.AgentCodex:
		return s.planCodexRecovery(old)
	case sessionstore.AgentGrok:
		if validGrokTranscript(old) {
			root := resolveSessionStateRoot()
			return sessionsH.AgentRecovery{ThreadID: old.AgentSessionID, Private: true,
				Environment: func(id string) map[string]string {
					return map[string]string{"GROK_HOME": grok.SessionHomePath(root, id)}
				},
				Prepare: func(ctx context.Context, id string) (string, error) { return s.prepareGrokHistory(ctx, old, id) },
			}
		}
	}
	return sessionsH.AgentRecovery{}
}

// Require the exact private transcript captured by the tailer. Never choose
// a sibling conversation by recency or follow a link into another home.
func validGrokTranscript(old sessionstore.Metadata) bool {
	if filepath.Clean(old.LastRolloutPath) != old.LastRolloutPath || !validAgentHomeID(old.ID) || !validAgentHomeID(old.AgentSessionID) {
		return false
	}
	base := sessionGrokSessionsDir(old.ID)
	rel, err := filepath.Rel(base, old.LastRolloutPath)
	if err != nil || !filepath.IsLocal(rel) {
		return false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 3 || parts[1] != old.AgentSessionID || parts[2] != "updates.jsonl" {
		return false
	}
	dir := filepath.Join(base, parts[0], parts[1])
	for _, path := range []string{filepath.Dir(base), base, filepath.Dir(dir), dir} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() {
			return false
		}
	}
	for _, name := range []string{"updates.jsonl", "summary.json"} {
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
	}
	id, cwd := grokSummary(old.LastRolloutPath)
	if id != old.AgentSessionID || (old.CWD != "" && cwd != "" && filepath.Clean(old.CWD) != filepath.Clean(cwd)) {
		return false
	}
	// A surviving summary alone cannot prove the update log belongs to this
	// conversation. Use the same identity check as post-resume delivery.
	recorded, err := firstGrokUpdate(old.LastRolloutPath, 0)
	return err == nil && recorded == id
}

func (s *Server) prepareGrokHistory(ctx context.Context, old sessionstore.Metadata, id string) (string, error) {
	if !validGrokTranscript(old) || !validAgentHomeID(id) {
		return "", fmt.Errorf("invalid Grok transcript binding")
	}
	home := grok.SessionHome(resolveSessionStateRoot(), id)
	src := filepath.Dir(old.LastRolloutPath)
	parent := filepath.Join(home, "sessions", filepath.Base(filepath.Dir(src)))
	if err := os.MkdirAll(parent, 0700); err != nil {
		return "", err
	}
	// Stage outside sessions so discovery cannot read a partial update log.
	stage, err := os.MkdirTemp(home, ".recover-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	err = filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(stage, rel)
		if entry.IsDir() {
			return os.MkdirAll(dst, 0700)
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("unsupported Grok session entry %q", rel)
		}
		if strings.HasSuffix(entry.Name(), ".lock") || entry.Name() == "updates.jsonl"+resumeOffsetSuffix {
			return nil
		}
		return copyRolloutFile(path, dst, entry)
	})
	if err != nil {
		return "", err
	}
	if thread, _ := grokSummary(filepath.Join(stage, "updates.jsonl")); thread != old.AgentSessionID {
		return "", fmt.Errorf("Grok session changed during recovery")
	}
	stagedUpdates := filepath.Join(stage, "updates.jsonl")
	if err := markCopiedRollout(stagedUpdates, stagedUpdates); err != nil {
		return "", err
	}
	target := filepath.Join(parent, old.AgentSessionID)
	updates := filepath.Join(target, "updates.jsonl")
	if err := s.copyTranscriptCheckpoint(ctx, grokSource, old.LastRolloutPath, updates, old.ID, id); err != nil {
		return "", err
	}
	if err := os.Rename(stage, target); err != nil {
		return "", err
	}
	return updates, nil
}
