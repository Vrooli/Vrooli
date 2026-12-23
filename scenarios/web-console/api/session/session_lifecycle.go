package session

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"web-console/internal/backend"
	"web-console/internal/policy"
	"web-console/internal/pty"
	"web-console/internal/sessionstore"
	"web-console/terminal"
)

// RecoveryReport summarizes the result of session recovery on startup.
type RecoveryReport struct {
	Recovered        int
	AwaitingRecovery int // persistent rows still awaiting explicit recovery
	OrphanedMetadata int // rows initially missing tmux, including successful replacements
	OrphanedTmux     int // live wc-<id> tmux sessions we could neither reattach nor persist (left alive, never killed)
	Adopted          int // live wc-<id> tmux sessions with no metadata row that we reattached + persisted
}

// TmuxAttachFunc creates a PTY by attaching to an existing tmux session.
// Returns the PTY interface so tests can substitute fakes.
// Defaults to tmuxAttachAsPTY; overridden in tests.
type TmuxAttachFunc func(sessionName string) (pty.PTY, error)

// Never publish an empty terminal as a successful attachment.
func (attach TmuxAttachFunc) open(name string) (pty.PTY, error) {
	if attach == nil {
		return nil, errors.New("tmux attachment is not configured")
	}
	client, err := attach(name)
	if err == nil && client == nil {
		return nil, errors.New("tmux attachment returned no terminal")
	}
	return client, err
}

// TmuxDiscoverFunc discovers surviving tmux sessions by name prefix.
// Defaults to DiscoverTmuxSessions; overridden in tests.
type TmuxDiscoverFunc func() ([]string, error)

// reattachWatchdogInterval controls how often the watchdog checks for
// persistent sessions that have metadata but are not in the active sessions map
// (i.e., the readLoop failed and auto-remove removed them, but the tmux session
// may still be alive). 30 seconds balances responsiveness with low overhead.
const reattachWatchdogInterval = 30 * time.Second

// shutdownCleanupDrainTimeout bounds how long Shutdown waits for session
// owner goroutines to finish their final store writes before the database is
// closed. It is a deadline, not a delay: sessions that finish immediately do
// not extend shutdown.
const shutdownCleanupDrainTimeout = 5 * time.Second

// shutdownPTYConcurrency bounds parallel tmux detaches during shutdown. Each
// detach is an independent socket operation; a small pool removes the serial
// cost for installations with dozens of recovered panes without stampeding the
// shared tmux server.
const shutdownPTYConcurrency = 8

func waitForSessionCleanup(sessions []*Session, timeout time.Duration) {
	if len(sessions) == 0 || timeout <= 0 {
		return
	}
	deadline := time.Now().Add(timeout)
	for _, sess := range sessions {
		if sess == nil || sess.cleanupDone == nil {
			continue
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			log.Printf("shutdown: session cleanup drain timed out with sessions still running")
			return
		}
		select {
		case <-sess.cleanupDone:
		case <-time.After(remaining):
			log.Printf("shutdown: timed out waiting for session %s cleanup", sess.ID)
		}
	}
}

// Shutdown gracefully detaches from all persistent (tmux) sessions without
// killing them, so they survive for recovery on the next startup. Standard
// sessions are killed. Must be called before closing the database.
func (sm *Manager) Shutdown() {
	sm.mu.Lock()
	sm.shuttingDown = true
	// Snapshot sessions under lock; iterate outside lock to avoid holding
	// it while closing PTYs (which triggers readLoop exit + auto-remove).
	snapshot := make([]*Session, 0, len(sm.sessions))
	for _, sess := range sm.sessions {
		snapshot = append(snapshot, sess)
	}
	sm.mu.Unlock()

	// Mark persistent sessions as closing BEFORE closing PTY fds. This
	// tells readLoop to skip re-attach retries, avoiding churn during
	// shutdown where retries would create new attach processes that get
	// immediately killed.
	for _, sess := range snapshot {
		sess.stopInputWriter()
		if sess.Backend == backend.Persistent {
			sess.emuMu.Lock()
			sess.closing = true
			sess.emuMu.Unlock()
		}
	}

	// Close PTYs concurrently. The previous sequential loop waited on one
	// tmux detach per recovered session; with dozens of durable panes that made
	// a graceful stop take minutes and left the API bound while lifecycle was
	// already moving on. The work is per-session and independent, so a bounded
	// worker pool removes the serial cost without creating a detach stampede.
	closeSessionPTYs(snapshot, shutdownPTYConcurrency)
	// Give each session's owner goroutine a bounded chance to finish its
	// post-exit persistence (MarkOrphaned and upload cleanup) before the
	// database is closed. Without this wait, Cleanup closes the pool while a
	// goroutine is still writing, and the write lands on a closed pool.
	waitForSessionCleanup(snapshot, shutdownCleanupDrainTimeout)
	if sm.lifecycleCancel != nil {
		sm.lifecycleCancel()
	}
}

func closeSessionPTYs(sessions []*Session, concurrency int) {
	if len(sessions) == 0 {
		return
	}
	if concurrency <= 0 {
		concurrency = 1
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, concurrency)
	for _, sess := range sessions {
		if sess == nil {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func(sess *Session) {
			defer wg.Done()
			defer func() { <-slots }()
			if sess.Backend == backend.Persistent {
				// Close the attach PTY fd — this detaches from the tmux session
				// without killing it. The readLoop will see EOF and exit, but
				// the auto-remove goroutine checks shuttingDown and preserves
				// the metadata.
				_ = sess.currentPTY().Close()
				log.Printf("shutdown: detached from persistent session %s", sess.ID)
				return
			}
			p := sess.currentPTY()
			_ = p.Kill()
			_ = p.Close()
			log.Printf("shutdown: killed standard session %s", sess.ID)
		}(sess)
	}
	wg.Wait()
}

// RecoveryProgress returns a snapshot of startup session-recovery progress.
// Safe to call concurrently with an in-flight recovery.
func (sm *Manager) RecoveryProgress() RecoveryProgress {
	sm.recoveryMu.RLock()
	defer sm.recoveryMu.RUnlock()
	return sm.recovery
}

// MarkRecoveryStarted flips the recovery snapshot to in-progress. Call this
// synchronously before launching Recover in a goroutine so a client that lists
// sessions in the gap before the goroutine is scheduled still sees the honest
// "recovering" state.
func (sm *Manager) MarkRecoveryStarted() {
	sm.recoveryMu.Lock()
	defer sm.recoveryMu.Unlock()
	if sm.recovery.StartedAt.IsZero() {
		sm.recovery.StartedAt = time.Now()
	}
	sm.recovery.InProgress = true
	sm.recovery.CompletedAt = time.Time{}
}

func (sm *Manager) setRecoveryTotal(total int) {
	sm.recoveryMu.Lock()
	defer sm.recoveryMu.Unlock()
	sm.recovery.Total = total
}

func (sm *Manager) bumpRecovery(recovered, awaiting, adopted int) {
	sm.recoveryMu.Lock()
	defer sm.recoveryMu.Unlock()
	sm.recovery.Recovered += recovered
	sm.recovery.AwaitingRecovery += awaiting
	sm.recovery.Adopted += adopted
}

func (sm *Manager) finishRecovery() {
	sm.recoveryMu.Lock()
	defer sm.recoveryMu.Unlock()
	sm.recovery.InProgress = false
	sm.recovery.CompletedAt = time.Now()
}

// Recover discovers surviving tmux sessions, matches them against persisted
// metadata, and re-registers them. Called once at server startup — typically in
// a goroutine so the HTTP listener does not block on reattaching N tmux
// sessions. Live progress is published via RecoveryProgress().
func (sm *Manager) Recover(ctx context.Context, store sessionstore.Store, _ *backend.Registry) RecoveryReport {
	return sm.RecoverWithResume(ctx, store, nil)
}

// RecoverWithResume gives only this boot's newly interrupted persistent agents
// a chance to resume after all surviving terminals have been accounted for.
func (sm *Manager) RecoverWithResume(ctx context.Context, store sessionstore.Store, resume func(context.Context, string, time.Time) error) RecoveryReport {
	sm.MarkRecoveryStarted()
	defer sm.finishRecovery()

	report := RecoveryReport{}

	// 1. Load persisted metadata for detached sessions
	metaList, err := store.ListDetached(ctx)
	if err != nil {
		log.Printf("recovery: failed to list detached sessions: %v", err)
		return report
	}
	metaMap := make(map[string]sessionstore.Metadata, len(metaList))
	for _, m := range metaList {
		// Managed app-server sessions have no tmux process. Their native
		// owner resumes them separately and owns their recovery status.
		if m.LaunchMode == sessionstore.LaunchModeCodexAppServer {
			continue
		}
		metaMap[m.ID] = m
	}
	sm.setRecoveryTotal(len(metaMap))

	// 2. Discover live tmux sessions
	tmuxSessions, err := sm.tmuxDiscoverFunc()
	if err != nil {
		log.Printf("recovery: failed to discover tmux sessions: %v", err)
		return report
	}
	tmuxSet := make(map[string]bool, len(tmuxSessions))
	for _, id := range tmuxSessions {
		tmuxSet[id] = true
	}

	// 3. For each metadata row, try to recover or mark for explicit recovery.
	// Per the persistent-session-recovery-hardening plan we never delete
	// detached metadata here: the row is the only DB pointer to the per-session
	// CODEX_HOME and conversation history, so destroying it strands the user.
	pending := make([]recoveryTarget, 0, len(tmuxSet))
	var interrupted []sessionstore.Metadata
	for id, meta := range metaMap {
		if !tmuxSet[id] {
			// tmux session is gone (host reboot, scope kill, OOM, manual
			// kill-server). Preserve the row and mark it awaiting_recovery so
			// the recovery endpoints can reattach the agent on demand.
			meta.OrphanedAt = time.Now().UTC().Truncate(time.Second) // Matches SQL storage precision.
			if err := store.MarkOrphaned(ctx, id, meta.OrphanedAt); err != nil {
				log.Printf("recovery: failed to mark orphan %s: %v", id, err)
				continue
			}
			sm.observeProcessExit(id)
			report.AwaitingRecovery++
			report.OrphanedMetadata++
			if resume != nil && meta.StartupResumeCandidate() {
				interrupted = append(interrupted, meta)
			} else {
				sm.bumpRecovery(0, 1, 0)
			}
			log.Printf("recovery: marked session %s as awaiting_recovery (tmux gone, agent=%s session_id=%s)",
				id, meta.AgentType, meta.AgentSessionID)
			continue
		}

		pending = append(pending, recoveryTarget{meta: meta})
		delete(tmuxSet, id)
	}

	// 4. Adopt orphaned tmux sessions (a live wc-<id> with no metadata row).
	// The metadata row is the ONLY DB pointer to a session, so its absence means
	// the row was lost — the DB was moved to a new path, cleared, or corrupted —
	// NOT that the tmux session is rogue. Killing here would destroy a live
	// session and its running agent. This is exactly the 2026-05-27 data-loss
	// incident: a storage-path migration left recovery reading an empty DB and it
	// killed 13 live Claude panes as "orphans". Instead, synthesize a default
	// metadata row and reattach so the live session (and its agent) survive and
	// become first-class again. We never kill a session on the configured socket.
	for id := range tmuxSet {
		// A row that exists but was not listed (marked awaiting recovery, for
		// instance) still knows the session: reattach with it rather than
		// overwriting its agent identity, label and launch command.
		existing, lookupErr := store.Get(ctx, id)
		if lookupErr == nil {
			// Inventory is also independent of explicit archive/dismissal and
			// native ownership. Never replace such a row with synthetic metadata.
			if !existing.ArchivedAt.IsZero() || existing.Status == sessionstore.StatusDismissed || existing.LaunchMode == sessionstore.LaunchModeCodexAppServer {
				continue
			}
			existing.Detached = true
			pending = append(pending, recoveryTarget{meta: existing, unlisted: true})
			continue
		}
		if !errors.Is(lookupErr, sql.ErrNoRows) {
			log.Printf("recovery: cannot verify metadata for %s, leaving pane untouched: %v", id, lookupErr)
			report.OrphanedTmux++
			continue
		}
		shell, cols, rows := sm.applySessionDefaults("", 0, 0)
		meta := sessionstore.Metadata{
			ID:       id,
			Backend:  backend.Persistent,
			Shell:    shell,
			Cols:     cols,
			Rows:     rows,
			Policy:   policy.Policy{Mode: policy.Never},
			Created:  time.Now(),
			Detached: true,
			Status:   sessionstore.StatusLive,
		}
		if err := store.Save(ctx, meta); err != nil {
			// Could not persist — leave the tmux session ALIVE for a later
			// attempt rather than killing it.
			log.Printf("recovery: failed to persist adopted session %s (left alive): %v", id, err)
			report.OrphanedTmux++
			continue
		}
		pending = append(pending, recoveryTarget{meta: meta, unlisted: true, adopted: true})
	}
	sm.recoverTargets(ctx, store, pending, &report)

	// Keep startup progress open until every replacement either commits or
	// remains available for explicit recovery. Share the manual recovery path.
	sm.resumeInterrupted(ctx, interrupted, resume, &report)

	// 5. Record recovery metrics and emit events for observability.
	if sm.metrics != nil {
		sm.metrics.RecoveryRecovered.Add(int64(report.Recovered))
		sm.metrics.RecoveryOrphanedMeta.Add(int64(report.OrphanedMetadata))
		sm.metrics.RecoveryOrphanedTmux.Add(int64(report.OrphanedTmux))
	}
	if sm.events != nil {
		sm.events.Emit("session.recovery_complete", "", map[string]string{
			"recovered":         fmt.Sprintf("%d", report.Recovered),
			"awaiting_recovery": fmt.Sprintf("%d", report.AwaitingRecovery),
			"orphaned_meta":     fmt.Sprintf("%d", report.OrphanedMetadata),
			"orphaned_tmux":     fmt.Sprintf("%d", report.OrphanedTmux),
			"adopted":           fmt.Sprintf("%d", report.Adopted),
			"metadata_entries":  fmt.Sprintf("%d", len(metaList)),
			"tmux_sessions":     fmt.Sprintf("%d", len(tmuxSessions)),
		})
	}

	return report
}

func (sm *Manager) resumeInterrupted(ctx context.Context, interrupted []sessionstore.Metadata, resume func(context.Context, string, time.Time) error, report *RecoveryReport) {
	const maxConcurrentResumes = 3
	// Limit active launches without serializing the remaining panes behind a
	// slower provider. Only this goroutine updates the report and progress.
	results := make(chan bool, maxConcurrentResumes)
	active := 0
	for len(interrupted) > 0 || active > 0 {
		for active < maxConcurrentResumes && len(interrupted) > 0 {
			m := interrupted[0]
			interrupted = interrupted[1:]
			active++
			go func() {
				err := ctx.Err()
				if err == nil {
					err = resume(ctx, m.ID, m.OrphanedAt)
				}
				if err != nil {
					log.Printf("recovery: session %s needs manual recovery: %v", m.ID, err)
				}
				results <- err == nil
			}()
		}
		if <-results {
			report.Recovered++
			report.AwaitingRecovery--
			sm.bumpRecovery(1, 0, 0)
		} else {
			sm.bumpRecovery(0, 1, 0)
		}
		active--
	}
}

type recoveryTarget struct {
	meta     sessionstore.Metadata
	unlisted bool // absent from ListDetached, counted separately on failure
	adopted  bool // synthesized a missing metadata row
}

// Bound simultaneous tmux clients and share a single backoff per round.
// Only the coordinator publishes sessions and updates recovery accounting.
func (sm *Manager) recoverTargets(ctx context.Context, store sessionstore.Store, pending []recoveryTarget, report *RecoveryReport) {
	const maxConcurrentAttaches = 4
	type result struct {
		target recoveryTarget
		client pty.PTY
		err    error
	}
	results := make(chan result, maxConcurrentAttaches)
	for attempt := 0; len(pending) > 0 && attempt <= tmuxReattachMaxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return
			case <-sm.lifecycleCtx.Done():
				return
			case <-time.After(tmuxReattachBaseDelay << (attempt - 1)):
			}
		}
		var retry []recoveryTarget
		active := 0
		for len(pending) > 0 || active > 0 {
			for active < maxConcurrentAttaches && len(pending) > 0 {
				if ctx.Err() != nil || sm.lifecycleCtx.Err() != nil {
					pending = nil
					break
				}
				target := pending[0]
				pending = pending[1:]
				active++
				go func() {
					name := sm.tmuxSessionPrefix + target.meta.ID
					if attempt == 0 {
						sm.applyTmuxOptionsFunc(name)
					}
					client, err := sm.tmuxAttachFunc.open(name)
					results <- result{target, client, err}
				}()
			}
			if active == 0 {
				return
			}
			r := <-results
			active--
			if ctx.Err() != nil || sm.lifecycleCtx.Err() != nil {
				if r.client != nil {
					_ = r.client.Close()
				}
				continue
			}
			if r.err != nil {
				log.Printf("recovery: reattach session %s attempt %d/%d failed: %v", r.target.meta.ID, attempt+1, tmuxReattachMaxRetries+1, r.err)
				retry = append(retry, r.target)
				continue
			}
			if !sm.registerAttachment(ctx, store, r.target.meta, r.client) {
				continue
			}
			if r.target.adopted {
				report.Adopted++
				sm.bumpRecovery(0, 0, 1)
			} else {
				report.Recovered++
				sm.bumpRecovery(1, 0, 0)
			}
		}
		pending = retry
	}
	for _, target := range pending {
		if target.unlisted {
			report.OrphanedTmux++
		}
	}
}

// ReattachInterrupted returns false without an error only when a fresh
// inventory confirms that the original terminal is gone. A failed attach
// never grants permission to start another agent.
func (sm *Manager) ReattachInterrupted(ctx context.Context, store sessionstore.Store, meta sessionstore.Metadata) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if sm.tmuxDiscoverFunc == nil {
		return false, errors.New("tmux inventory unavailable")
	}
	ids, err := sm.tmuxDiscoverFunc()
	if err != nil {
		return false, fmt.Errorf("inspect tmux: %w", err)
	}
	if _, active := sm.Get(meta.ID); active {
		return false, errors.New("session already registered")
	}
	if !slices.Contains(ids, meta.ID) {
		return false, nil
	}
	name := sm.tmuxSessionPrefix + meta.ID
	if sm.applyTmuxOptionsFunc != nil {
		sm.applyTmuxOptionsFunc(name)
	}
	client, err := sm.tmuxAttachFunc.open(name)
	if err != nil {
		return false, fmt.Errorf("attach tmux: %w", err)
	}
	current, err := store.Get(ctx, meta.ID)
	if err != nil || ctx.Err() != nil || current.Status != sessionstore.StatusAwaitingRecovery || current.Retired() || current.RecoveredInto != "" || !current.OrphanedAt.Equal(meta.OrphanedAt) {
		_ = client.Close()
		return false, errors.New("session changed during reattachment")
	}
	if !sm.registerAttachment(ctx, store, current, client) {
		return false, errors.New("could not register tmux attachment")
	}
	live, err := store.Get(ctx, meta.ID)
	if err != nil || live.Status != sessionstore.StatusLive {
		return false, errors.New("could not confirm live attachment")
	}
	return true, nil
}

// Startup and the watchdog share ownership, cleanup and shutdown tracking.
func (sm *Manager) registerAttachment(ctx context.Context, store sessionstore.Store, meta sessionstore.Metadata, p pty.PTY) bool {
	id := meta.ID
	if sized, ok := p.(interface{ AttachmentSize() (uint16, uint16) }); ok {
		if cols, rows := sized.AttachmentSize(); cols != 0 && rows != 0 {
			meta.Cols, meta.Rows = cols, rows
		}
	}
	sess := &Session{
		ID:                      id,
		Shell:                   meta.Shell,
		CreatedAt:               meta.Created,
		Cols:                    meta.Cols,
		Rows:                    meta.Rows,
		Backend:                 meta.Backend,
		pty:                     p,
		policy:                  meta.Policy,
		uploadRoot:              sm.uploadDirFunc(),
		clients:                 make(map[chan []byte]*ClientInfo),
		inputQueue:              make(chan queuedInput, sm.cfg.InputQueueSize),
		inputStopCh:             make(chan struct{}),
		exitCh:                  make(chan struct{}),
		cleanupDone:             make(chan struct{}),
		emu:                     terminal.New(terminal.Options{Cols: int(meta.Cols), Rows: int(meta.Rows), ScrollbackLines: sm.cfg.TerminalScrollbackLines}),
		ptyReadBuffer:           sm.cfg.PTYReadBuffer,
		clientChannelBuffer:     sm.cfg.ClientChannelBuffer,
		coalesceNotifyThreshold: sm.cfg.CoalesceNotifyThreshold,
		recovered:               true,
		reattachFunc:            sm.tmuxAttachFunc,
		sessionPrefix:           sm.tmuxSessionPrefix,
		metrics:                 sm.metrics,
	}
	sess.RefreshEchoState(true)
	sm.mu.Lock()
	if sm.shuttingDown || sm.sessions[id] != nil {
		sm.mu.Unlock()
		_ = p.Close()
		return false
	}
	sm.sessions[id] = sess
	sm.mu.Unlock()
	sm.attachActivity(sess)
	sess.startInputWriter()
	// Reattach succeeded: ensure the row is marked live (covers the case where
	// it was previously awaiting_recovery and tmux came back, e.g. the user
	// restarted the wc-tmux-server scope by hand).
	if err := store.MarkLive(ctx, id); err != nil {
		log.Printf("recovery: failed to mark session %s live: %v", id, err)
	} else {
		sm.observeProcessRecovery(id)
	}
	// Publish liveness before reading EOF so a fast exit cannot be
	// overwritten by the initial "live" transition.
	sess.startAnsiResponder()
	go sess.readLoop()
	go sm.awaitProcessExit(sess)
	return true
}

// StartReattachWatchdog launches a background goroutine that periodically
// checks for persistent sessions with metadata but no active in-memory session.
// When found, it attempts to re-attach to the tmux session and re-register it.
// This handles the case where a transient failure kills the attach process
// during normal operation — the session recovers without requiring a full
// server restart.
func (sm *Manager) StartReattachWatchdog() {
	sm.mu.Lock()
	if sm.reattachStopCh != nil {
		sm.mu.Unlock()
		return
	}
	if sm.shuttingDown {
		sm.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	sm.reattachStopCh = stopCh
	sm.mu.Unlock()

	go sm.reattachWatchdogLoop(stopCh)
}

// StopReattachWatchdog terminates the background re-attach watchdog.
func (sm *Manager) StopReattachWatchdog() {
	sm.mu.Lock()
	if sm.reattachStopCh != nil {
		close(sm.reattachStopCh)
		sm.reattachStopCh = nil
	}
	sm.mu.Unlock()
}

func (sm *Manager) reattachWatchdogLoop(stopCh <-chan struct{}) {
	ticker := time.NewTicker(reattachWatchdogInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			sm.reattachOrphanedSessions()
		case <-sm.lifecycleCtx.Done():
			return
		case <-stopCh:
			return
		}
	}
}

// reattachOrphanedSessions finds persistent sessions with metadata in the
// store but no corresponding entry in the active sessions map, and attempts
// to re-attach them. This is a lightweight version of Recover that runs
// during normal operation.
func (sm *Manager) reattachOrphanedSessions() {
	if sm.store == nil {
		return
	}
	metaList, err := sm.store.ListDetached(sm.lifecycleCtx)
	if err != nil {
		return
	}

	var inventory map[string]bool
	var inventoryErr error
	for _, meta := range metaList {
		// Managed native owners have no tmux session to reattach. Their
		// app-server registry owns liveness and recovery; treating them as
		// missing PTYs would incorrectly mark healthy native sessions orphaned.
		if meta.LaunchMode == sessionstore.LaunchModeCodexAppServer {
			continue
		}
		// Skip sessions that are already active
		sm.mu.RLock()
		_, active := sm.sessions[meta.ID]
		shutting := sm.shuttingDown
		sm.mu.RUnlock()
		if active || shutting {
			continue
		}

		sessionName := sm.tmuxSessionPrefix + meta.ID
		p, attachErr := sm.tmuxAttachFunc.open(sessionName)
		if attachErr != nil {
			// A failed attach is inconclusive. Share one fresh inventory
			// among failures in this pass and leave uncertain rows retryable.
			if inventory == nil && inventoryErr == nil {
				ids, err := sm.tmuxDiscoverFunc()
				if err != nil {
					log.Printf("reattach-watchdog: inventory unavailable, preserving detached sessions: %v", err)
					inventoryErr = err
					continue
				}
				inventory = make(map[string]bool, len(ids))
				for _, id := range ids {
					inventory[id] = true
				}
			}
			if inventoryErr != nil || inventory[meta.ID] {
				continue
			}
			if err := sm.store.MarkOrphaned(sm.lifecycleCtx, meta.ID, time.Now().UTC()); err != nil {
				log.Printf("reattach-watchdog: session %s: preserve metadata: %v", meta.ID, err)
				continue
			}
			sm.observeProcessExit(meta.ID)
			continue
		}
		if !sm.registerAttachment(sm.lifecycleCtx, sm.store, meta, p) {
			continue
		}
		log.Printf("reattach-watchdog: re-attached session %s", meta.ID)
		if sm.events != nil {
			sm.events.Emit("session.reattach_watchdog", meta.ID, map[string]string{
				"backend": string(meta.Backend),
			})
		}
		if sm.metrics != nil {
			sm.metrics.ReattachSuccesses.Add(1)
		}
	}
}
