package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"
	"web-console/backends/codex"
	"web-console/backends/grok"
	sessionsH "web-console/handlers/sessions"
	"web-console/internal/sessionstore"
)

// Session homes hold two kinds of content. The conversation record (rollout
// JSONL under sessions/, codex history.jsonl and its thread/state/goal/memory
// sqlite stores, grok updates.jsonl) is the only durable copy of a transcript:
// agent-manager evicts its imported corpus and relies on these files staying
// re-importable. Everything else is agent runtime state that the agent CLI
// re-creates on the next launch: per-home installs of the codex app-server
// daemon (~430 MB each), plugin and cache trees from homes provisioned before
// those directories were linked to the shared home, codex trace-log sqlite, and
// grok binary downloads. Retention removes only that runtime state, and only
// from sessions that are not open and have been idle past the threshold. It
// never deletes or rewrites a transcript.
var sessionHomeRegenerableDirs = map[string]map[string]bool{
	"codex": {
		"packages": true, ".tmp": true, "tmp": true, "log": true, "logs": true,
		"cache": true, "plugins": true, "shell_snapshots": true,
		"app-server-control": true, "app-server-daemon": true, "thread-writer-locks": true,
	},
	"grok": {"downloads": true},
}

var codexTraceLogSQLite = regexp.MustCompile(`^logs_\d+\.sqlite(-wal|-shm)?$`)

const (
	sessionHomeRetentionOwner      = "web-console"
	sessionHomeRetentionCycleFile  = "session-homes-cycle.json"
	defaultSessionHomeMinIdle      = 7 * 24 * time.Hour
	defaultSessionHomeMaxActions   = 25000
	defaultSessionHomeInterval     = time.Hour
	defaultSessionHomeInitialDelay = 5 * time.Minute
	defaultSessionHomeMaxBytes     = int64(60) << 30
)

// Protection reasons recorded in the cycle receipt.
const (
	homeProtectedLiveSession     = "live_session"
	homeProtectedOpenSessionRow  = "open_session_row"
	homeProtectedRecentActivity  = "recent_activity"
	homeProtectedScaffoldWithRow = "scaffold_with_session_row"
	homeProtectedTranscript      = "transcript_retained"
	homeProtectedActionBudget    = "cycle_action_budget"
)

type sessionHomeRetention struct {
	root       string
	minIdle    time.Duration
	maxActions int
	maxBytes   int64
	isLive     func(id string) bool
	rows       func(ctx context.Context) ([]sessionstore.Metadata, error)
	now        func() time.Time
	// daemons stops the agent daemons that archived or dismissed sessions (and
	// homes about to be stripped) leave running. Nil disables that phase.
	daemons sessionsH.AgentDaemonControl
}

type sessionHomeRetentionResult struct {
	StartedAt         time.Time      `json:"started_at"`
	FinishedAt        time.Time      `json:"finished_at"`
	MinIdleSeconds    int64          `json:"min_idle_seconds"`
	MaxBytes          int64          `json:"max_bytes"`
	ScannedHomes      int            `json:"scanned_homes"`
	RemovedScaffolds  int            `json:"removed_scaffolds"`
	StrippedHomes     int            `json:"stripped_homes"`
	StoppedDaemons    int            `json:"stopped_daemons"`
	DaemonBytesFreed  int64          `json:"daemon_memory_bytes_freed"`
	RemovedEntries    int            `json:"removed_entries"`
	FreedBytes        int64          `json:"freed_bytes"`
	UsedBytesBefore   int64          `json:"used_bytes_before"`
	UsedBytesAfter    int64          `json:"used_bytes_after"`
	TranscriptBytes   int64          `json:"transcript_bytes"`
	Protected         map[string]int `json:"protected"`
	Failures          int            `json:"failures"`
	FirstFailure      string         `json:"first_failure,omitempty"`
	ActionBudgetSpent bool           `json:"action_budget_spent"`
}

func (r sessionHomeRetentionResult) protectedSummary() string {
	keys := make([]string, 0, len(r.Protected))
	for key := range r.Protected {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+strconv.Itoa(r.Protected[key]))
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ",")
}

// Keep the files grouped by top-level entry. Successful removals drop that
// entry from the after snapshot, without a second walk of the install tree.
type homeUsage map[string][]fs.FileInfo

func measureSessionHome(home string) (homeUsage, error) {
	usage := homeUsage{}
	err := filepath.WalkDir(home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(home, path)
		if err != nil {
			return err
		}
		top, _, _ := strings.Cut(rel, string(filepath.Separator))
		usage[top] = append(usage[top], info)
		return nil
	})
	return usage, err
}

// Versioned daemon binaries can be hard-linked across homes. Count each
// file once per snapshot, independent of whether the first home is stripped
// or protected. Size and mtime only narrow the candidates for SameFile.
type homeFileSet map[[2]int64][]fs.FileInfo

func (seen homeFileSet) add(usage homeUsage) int64 {
	var total int64
	for _, entries := range usage {
	files:
		for _, info := range entries {
			if info.Size() == 0 {
				continue
			}
			key := [2]int64{info.Size(), info.ModTime().UnixNano()}
			for _, prior := range seen[key] {
				if os.SameFile(prior, info) {
					continue files
				}
			}
			seen[key] = append(seen[key], info)
			total += info.Size()
		}
	}
	return total
}

// regenerableEntries lists the top-level runtime entries of one home. A
// symlinked entry points at the shared agent home and is never a candidate.
func regenerableEntries(agent, home string) []string {
	entries, err := os.ReadDir(home)
	if err != nil {
		return nil
	}
	dirs := sessionHomeRegenerableDirs[agent]
	out := make([]string, 0)
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		if (entry.IsDir() && dirs[name]) || (agent == "codex" && entry.Type().IsRegular() && codexTraceLogSQLite.MatchString(name)) {
			out = append(out, filepath.Join(home, name))
		}
	}
	return out
}

func (r *sessionHomeRetention) Run(ctx context.Context) (sessionHomeRetentionResult, error) {
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	result := sessionHomeRetentionResult{
		StartedAt:      now().UTC(),
		MinIdleSeconds: int64(r.minIdle / time.Second),
		MaxBytes:       r.maxBytes,
		Protected:      map[string]int{},
	}
	rows, err := r.rows(ctx)
	if err != nil {
		return result, fmt.Errorf("list session rows: %w", err)
	}
	byID := make(map[string]sessionstore.Metadata, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	cutoff := now().Add(-r.minIdle)
	actions := 0
	fail := func(path string, err error) {
		result.Failures++
		if result.FirstFailure == "" {
			result.FirstFailure = fmt.Sprintf("%s: %v", path, err)
		}
	}
	r.stopRetiredDaemons(ctx, rows, &result, fail)
	before, after := homeFileSet{}, homeFileSet{}
	for _, agent := range []string{"codex", "grok"} {
		agentRoot := filepath.Join(r.root, agent)
		entries, readErr := os.ReadDir(agentRoot)
		if readErr != nil {
			continue
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			id := entry.Name()
			if !entry.IsDir() || filepath.Base(id) != id {
				continue
			}
			home := filepath.Join(agentRoot, id)
			usage, err := measureSessionHome(home)
			if err != nil {
				fail(home, err)
				continue
			}
			result.ScannedHomes++
			result.UsedBytesBefore += before.add(usage)
			retained := r.enforceHome(ctx, agent, agentRoot, home, id, usage, byID, cutoff, &actions, &result, fail)
			bytes := after.add(usage)
			result.UsedBytesAfter += bytes
			result.FreedBytes = result.UsedBytesBefore - result.UsedBytesAfter
			if retained && bytes > 0 {
				result.TranscriptBytes += bytes
				result.Protected[homeProtectedTranscript]++
			}
		}
	}
	result.FinishedAt = now().UTC()
	return result, nil
}

// stopRetiredDaemons stops the agent daemon of every archived or dismissed
// session that still has one. Archive and dismiss stop it as they happen; this
// reconciles daemons left by earlier versions, a failed stop, or a restart in
// the middle of an archive. Live and non-retired sessions are never touched.
func (r *sessionHomeRetention) stopRetiredDaemons(ctx context.Context, rows []sessionstore.Metadata, result *sessionHomeRetentionResult, fail func(string, error)) {
	if r.daemons == nil {
		return
	}
	running, err := r.daemons.Running(ctx)
	if err != nil {
		fail("agent daemons", err)
		return
	}
	for _, row := range rows {
		if _, ok := running[row.ID]; !ok || !row.Retired() || (r.isLive != nil && r.isLive(row.ID)) {
			continue
		}
		r.stopDaemon(ctx, row.ID, result, fail)
	}
}

// homeWorkedAfter reports whether a home's conversation record was written
// after cutoff. The agent CLIs rewrite trace logs, sqlite WALs and daemon logs
// continuously, so "newest file in the tree" reads as fresh for every home
// whose daemon is still running — the very set this retention exists to
// reclaim. Only the transcript proves the work is alive.
func homeWorkedAfter(agent, home string, cutoff time.Time) (bool, error) {
	newest, ok, err := newestTranscriptWrite(agent, home)
	if err != nil {
		return false, err
	}
	// No transcript at all: nothing was ever worked on here, so the home is
	// not recently active. Empty scaffolds are handled by their own branch.
	return ok && newest.After(cutoff), nil
}

// newestTranscriptWrite returns the newest write to the durable conversation
// record of one home, and whether the home has one at all. Each backend owns
// the layout of its own transcript, so this only dispatches.
func newestTranscriptWrite(agent, home string) (time.Time, bool, error) {
	switch agent {
	case "codex":
		return codex.NewestRolloutWrite(home)
	case "grok":
		return grok.NewestTranscriptWrite(home)
	default:
		// Nothing in this retention knows how to read this agent's record, so
		// it has no regenerable entries either.
		return time.Time{}, false, nil
	}
}

func (r *sessionHomeRetention) stopDaemon(ctx context.Context, id string, result *sessionHomeRetentionResult, fail func(string, error)) bool {
	if r.daemons == nil {
		return true
	}
	usage, err := r.daemons.Stop(ctx, id)
	if err != nil {
		fail("agent daemon "+id, err)
		return false
	}
	if usage.Processes > 0 {
		result.StoppedDaemons++
		result.DaemonBytesFreed += usage.MemoryBytes
	}
	return true
}

// enforceHome reports whether this home reached runtime cleanup.
func (r *sessionHomeRetention) enforceHome(
	ctx context.Context,
	agent, agentRoot, home, id string,
	usage homeUsage,
	rows map[string]sessionstore.Metadata,
	cutoff time.Time,
	actions *int,
	result *sessionHomeRetentionResult,
	fail func(string, error),
) bool {
	row, hasRow := rows[id]
	if r.isLive != nil && r.isLive(id) {
		result.Protected[homeProtectedLiveSession]++
		return false
	}
	if hasRow && row.ArchivedAt.IsZero() && row.Status == sessionstore.StatusLive {
		result.Protected[homeProtectedOpenSessionRow]++
		return false
	}
	worked, workErr := homeWorkedAfter(agent, home, cutoff)
	if workErr != nil {
		// An unreadable work record keeps the home. Deleting runtime state
		// from a session whose transcript cannot be read would trade disk for
		// evidence.
		fail("transcript age "+id, workErr)
		result.Protected[homeProtectedTranscript]++
		return false
	}
	if worked {
		result.Protected[homeProtectedRecentActivity]++
		return false
	}
	if len(usage) == 0 {
		// An empty scaffold holds no transcript. A row-backed scaffold still
		// signals "this session had an agent home" to the reopen path, so only
		// scaffolds no session row claims are removed.
		if hasRow {
			result.Protected[homeProtectedScaffoldWithRow]++
			return false
		}
		if *actions >= r.maxActions {
			result.Protected[homeProtectedActionBudget]++
			result.ActionBudgetSpent = true
			return false
		}
		*actions++
		if err := coreRetention.DeleteContained(ctx, agentRoot, home, nil); err != nil {
			fail(home, err)
			return false
		}
		result.RemovedScaffolds++
		return false
	}
	targets := regenerableEntries(agent, home)
	// Leave the entire runtime intact if its daemon could still be using it.
	if agent == "codex" && len(targets) > 0 && !r.stopDaemon(ctx, id, result, fail) {
		return false
	}
	removed := 0
	for _, target := range targets {
		if *actions >= r.maxActions {
			result.Protected[homeProtectedActionBudget]++
			result.ActionBudgetSpent = true
			break
		}
		*actions++
		if err := coreRetention.DeleteContained(ctx, home, target, nil); err != nil {
			fail(target, err)
			continue
		}
		delete(usage, filepath.Base(target))
		removed++
	}
	if removed > 0 {
		result.StrippedHomes++
		result.RemovedEntries += removed
	}
	return true
}

// sessionHomeReceiptError makes the shared enforcement receipt honest: deletion
// failures, an exhausted per-cycle action budget, or a tree still over its byte
// budget mean the declared budget was not enforced this cycle. The message
// names what protected the remaining bytes.
func sessionHomeReceiptError(result sessionHomeRetentionResult, cycleErr error) error {
	if cycleErr != nil {
		return cycleErr
	}
	var problems []string
	if result.Failures > 0 {
		problems = append(problems, fmt.Sprintf("%d removals failed (first: %s)", result.Failures, result.FirstFailure))
	}
	if result.ActionBudgetSpent {
		problems = append(problems, "per-cycle action budget spent; backlog continues next cycle")
	}
	if result.MaxBytes > 0 && result.UsedBytesAfter > result.MaxBytes {
		problems = append(problems, fmt.Sprintf("session homes over budget after cycle: used %d of %d bytes", result.UsedBytesAfter, result.MaxBytes))
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("%s; freed %d bytes, protected (%s)", strings.Join(problems, "; "), result.FreedBytes, result.protectedSummary())
}

func writeSessionHomeCycleReceipt(result sessionHomeRetentionResult) error {
	path, err := coreRetention.EnforcementReceiptPath(sessionHomeRetentionOwner)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(filepath.Join(filepath.Dir(path), sessionHomeRetentionCycleFile), append(data, '\n'), 0o600)
}

func sessionHomeRetentionPolicy() (enabled bool, minIdle, interval time.Duration, maxActions int, maxBytes int64) {
	enabled, minIdle, interval = true, defaultSessionHomeMinIdle, defaultSessionHomeInterval
	maxActions, maxBytes = defaultSessionHomeMaxActions, defaultSessionHomeMaxBytes
	if raw := strings.TrimSpace(os.Getenv("WC_SESSION_HOME_RETENTION_ENABLED")); raw != "" {
		enabled = raw == "1" || strings.EqualFold(raw, "true") || strings.EqualFold(raw, "yes")
	}
	if parsed, err := time.ParseDuration(strings.TrimSpace(os.Getenv("WC_SESSION_HOME_RETENTION_MIN_IDLE"))); err == nil && parsed >= time.Hour {
		minIdle = parsed
	}
	if parsed, err := time.ParseDuration(strings.TrimSpace(os.Getenv("WC_SESSION_HOME_RETENTION_INTERVAL"))); err == nil && parsed > 0 {
		interval = parsed
	}
	if parsed, err := strconv.Atoi(strings.TrimSpace(os.Getenv("WC_SESSION_HOME_RETENTION_MAX_ACTIONS"))); err == nil && parsed > 0 {
		maxActions = parsed
	}
	if parsed, err := coreRetention.ParseBytes(strings.TrimSpace(os.Getenv("WC_SESSION_HOME_RETENTION_MAX_BYTES"))); err == nil && parsed > 0 {
		maxBytes = parsed
	}
	return enabled, minIdle, interval, maxActions, maxBytes
}

// startSessionHomeRetention runs the session-home owner policy. Only the live
// instance enforces: a variant derives a private session root and must not
// spend its cycles or write the live owner's receipt.
func (h *webConsoleCleanup) startSessionHomeRetention(ctx context.Context) {
	enabled, minIdle, interval, maxActions, maxBytes := sessionHomeRetentionPolicy()
	if variant := strings.TrimSpace(os.Getenv(storage.EnvVariant)); !enabled || (variant != "" && variant != "live") {
		return
	}
	// Without session rows an unclaimed scaffold cannot be told apart from a
	// row-backed one, so the owner does not run at all.
	if h.server == nil || h.server.sessionStore == nil {
		return
	}
	owner := &sessionHomeRetention{
		root:       resolveSessionStateRoot(),
		minIdle:    minIdle,
		maxActions: maxActions,
		maxBytes:   maxBytes,
		isLive:     h.isProtected,
		rows:       h.server.sessionStore.List,
		daemons:    newSessionDaemons(resolveSessionStateRoot),
	}
	go func() {
		timer := time.NewTimer(defaultSessionHomeInitialDelay)
		defer timer.Stop()
		for {
			select {
			case <-timer.C:
				h.sessionHomeCycle(ctx, owner)
				timer.Reset(interval)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (h *webConsoleCleanup) sessionHomeCycle(ctx context.Context, owner *sessionHomeRetention) {
	release, err := h.acquireRecoveryLock()
	if err != nil {
		log.Printf("web-console session-home retention deferred: %v", err)
		return
	}
	defer release()
	workCtx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	result, cycleErr := owner.Run(workCtx)
	log.Printf("web-console session-home retention cycle: scanned=%d removed_scaffolds=%d stripped_homes=%d stopped_daemons=%d daemon_memory_freed=%d freed_bytes=%d used_bytes=%d max_bytes=%d transcript_bytes=%d protected=%s failures=%d err=%v",
		result.ScannedHomes, result.RemovedScaffolds, result.StrippedHomes, result.StoppedDaemons, result.DaemonBytesFreed, result.FreedBytes, result.UsedBytesAfter,
		result.MaxBytes, result.TranscriptBytes, result.protectedSummary(), result.Failures, cycleErr)
	if err := writeSessionHomeCycleReceipt(result); err != nil {
		log.Printf("web-console session-home retention: write cycle receipt: %v", err)
	}
	if err := coreRetention.RecordEnforcementReceipt(sessionHomeRetentionOwner, time.Now().UTC(), sessionHomeReceiptError(result, cycleErr)); err != nil {
		log.Printf("web-console session-home retention: record receipt: %v", err)
	}
}
