package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	coreRetention "github.com/vrooli/api-core/retention"
	"web-console/backends/codex"
	"web-console/internal/sessionstore"
)

// archivedAgentHistoryPresent predicts whether the agent-specific resume
// command still has durable state to consume. It never mutates that state.
func archivedAgentHistoryPresent(meta sessionstore.Metadata) bool {
	// The shared Claude transcript can be present even when no rollout
	// path was persisted. Never give retention ownership of this derived path.
	if meta.AgentType == sessionstore.AgentClaude {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		path := claudeTranscriptPath(home, meta.CWD, meta.AgentSessionID)
		info, err := os.Lstat(path)
		return err == nil && info.Mode().IsRegular() && info.Size() > 0 &&
			claudeHeaderMatchesProject(path, meta.CWD, true)
	}
	if meta.AgentType == sessionstore.AgentGrok {
		return validGrokTranscript(meta)
	}
	if meta.AgentType == sessionstore.AgentCodex {
		return codexHistoryPresent(meta)
	}
	path, recursive := archivedAgentHistoryPath(meta)
	if path == "" || path == "." {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && (!recursive || info.IsDir())
}

// archivedAgentHistoryPath resolves retention paths without calling the
// session-home constructors: those constructors create missing directories,
// which would make a successfully pruned archive appear reopenable again.
func archivedAgentHistoryPath(meta sessionstore.Metadata) (string, bool) {
	if meta.ID == "" {
		return "", false
	}
	root := resolveSessionStateRoot()
	switch meta.AgentType {
	case sessionstore.AgentCodex:
		return filepath.Join(root, "codex", meta.ID), true
	case sessionstore.AgentGrok:
		return filepath.Join(root, "grok", meta.ID), true
	default:
		// Claude/OpenCode history is not stored in a per-session home. The
		// recorded rollout is the only path known to belong to this session;
		// never remove its shared project directory.
		return filepath.Clean(meta.LastRolloutPath), false
	}
}

func archivedAgentHistorySize(meta sessionstore.Metadata) (int64, error) {
	path, _ := archivedAgentHistoryPath(meta)
	if path == "" || path == "." {
		return 0, nil
	}
	var total int64
	err := filepath.WalkDir(path, func(_ string, entry fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			total += info.Size()
		}
		return nil
	})
	if os.IsNotExist(err) {
		return 0, nil
	}
	return total, err
}

func pruneArchivedAgentHistory(meta sessionstore.Metadata) (int64, error) {
	path, recursive := archivedAgentHistoryPath(meta)
	if path == "" || path == "." {
		return 0, nil
	}
	size, err := archivedAgentHistorySize(meta)
	if err != nil {
		return 0, err
	}
	if recursive {
		kind := string(meta.AgentType)
		expectedParent := filepath.Join(resolveSessionStateRoot(), kind)
		if filepath.Dir(path) != expectedParent || filepath.Base(path) != meta.ID || strings.ContainsAny(meta.ID, `/\\`) {
			return 0, fmt.Errorf("refusing unsafe agent-home path %q", path)
		}
		if err := deleteArchivedPath(path, expectedParent, size); err != nil {
			return 0, err
		}
		return size, nil
	}
	if !filepath.IsAbs(path) {
		return 0, fmt.Errorf("refusing non-absolute agent-history path %q", path)
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if info.IsDir() {
		return 0, fmt.Errorf("refusing to remove shared agent-history directory %q", path)
	}
	if err := deleteArchivedPath(path, filepath.Dir(path), size); err != nil {
		return 0, err
	}
	return size, nil
}

func deleteArchivedPath(path, root string, size int64) error {
	pruner, err := coreRetention.NewDirectoryPruner(coreRetention.DirectoryConfig{Path: root})
	if err != nil {
		return err
	}
	_, err = pruner.Delete(context.Background(), coreRetention.Candidates{{Path: path, Bytes: size}}, coreRetention.Batch{MaxItems: 1})
	return err
}

// copyCodexHome copies one session's durable Codex record into the reopened
// session's home: the rollout tree plus the goal, thread, state, memory and
// queue stores, history and attachments. Without the goal store a reopened
// lead came back as a bare transcript and its goal was gone. What is left
// behind is runtime the launcher re-links or Codex re-creates: symlinks to the
// shared home, sessionHomeRegenerableDirs (daemon installs, sockets, caches),
// trace-log SQLite, SQLite shared-memory indexes and lock files. The source
// session has no running Codex (it is archived or orphaned), so copying each
// SQLite database with its write-ahead log is a consistent copy.
func (s *Server) copyCodexHome(ctx context.Context, old sessionstore.Metadata, newID string) (string, error) {
	root := resolveSessionStateRoot()
	src := codex.SessionHomePath(root, old.ID)
	dst := codex.SessionHomePath(root, newID)
	if _, err := os.Stat(src); err != nil {
		return "", err
	}
	regenerable := sessionHomeRegenerableDirs["codex"]
	var rollout string
	err := filepath.WalkDir(src, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if rel == "." {
			return os.MkdirAll(target, 0o755)
		}
		top, _, nested := strings.Cut(rel, string(filepath.Separator))
		if entry.Type()&os.ModeSymlink != 0 {
			if top == "sessions" {
				return fmt.Errorf("refusing symlink in rollout tree %q", path)
			}
			return nil
		}
		if regenerable[top] {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		name := entry.Name()
		if strings.HasSuffix(name, resumeOffsetSuffix) {
			return nil
		}
		if !nested && (codexTraceLogSQLite.MatchString(name) || strings.HasSuffix(name, "-shm") || strings.HasSuffix(name, ".lock")) {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if top != "sessions" || !isCodexRollout(name) {
			return copyRolloutFile(path, target, entry)
		}
		// Discovery runs concurrently with recovery. A temporary sibling
		// keeps partial JSONL and files without their cursor out of scans.
		temp, err := os.CreateTemp(filepath.Dir(target), ".recover-*")
		if err != nil {
			return err
		}
		defer os.Remove(temp.Name())
		if err := temp.Close(); err != nil {
			return err
		}
		if err := copyRolloutFile(path, temp.Name(), entry); err != nil {
			return err
		}
		if err := s.copyTranscriptCheckpoint(ctx, codexTailerSource, path, target, old.ID, newID); err != nil {
			return err
		}
		if root, ok := codex.ReadRolloutRoot(temp.Name()); ok && !root.SubAgent && root.ThreadID == old.AgentSessionID {
			if err := markCopiedRollout(temp.Name(), target); err != nil {
				return err
			}
			rollout = target
		}
		return os.Rename(temp.Name(), target)
	})
	if err == nil && old.AgentSessionID != "" && rollout == "" {
		return "", fmt.Errorf("original Codex rollout disappeared during recovery")
	}
	if err == nil {
		// Link shared configuration only after the copy. Otherwise copying a
		// private config file could follow a new symlink into the shared home.
		codex.PrepareSessionHome(dst, codex.SharedHome())
	}
	return rollout, err
}

func copyRolloutFile(src, dst string, entry fs.DirEntry) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	mode := entry.Type().Perm()
	if mode == 0 {
		mode = 0o600
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (s *Server) copyTranscriptCheckpoint(ctx context.Context, source, path, target, oldID, newID string) error {
	if s.agentCheckpointStore != nil && s.conversations != nil {
		cp, found, err := s.agentCheckpointStore.Get(ctx, source, path)
		if err != nil {
			return err
		}
		if found && cp.SessionID == oldID {
			cp.SourceKey, cp.SessionID = target, newID
			if err := s.agentCheckpointStore.Save(ctx, cp); err != nil {
				return err
			}
		}
	}
	return nil
}
