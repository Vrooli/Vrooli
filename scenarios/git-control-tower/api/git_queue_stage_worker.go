package main

import (
	"context"
	"log"
	"time"

	"git-control-tower/internal/reviewjobs"
)

type capturedWorktreeIndexWriter interface {
	applyCapturedWorktreeToIndex(context.Context, string, reviewjobs.WorktreeQueueEntry) error
}

func (s *Server) startQueuedStageProgression() {
	writer, ok := s.git.(capturedWorktreeIndexWriter)
	if !ok {
		return
	}
	go func() {
		ticker := time.NewTicker(queuedSuggestionProgressionInterval)
		defer ticker.Stop()
		cursor := ""
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			cursor = s.advanceQueuedStages(ctx, writer, cursor)
			cancel()
			<-ticker.C
		}
	}()
}

func (s *Server) advanceQueuedStages(ctx context.Context, writer capturedWorktreeIndexWriter, cursor string) string {
	const limit = 20
	pending, err := s.stagedMessages.PendingWorktreeStages(ctx, cursor, limit)
	if err != nil {
		log.Printf("read authorized staging queue: %v", err)
		return cursor
	}
	for _, grant := range pending {
		if ctx.Err() != nil {
			return cursor
		}
		if err := s.advanceQueuedStage(ctx, writer, grant); err != nil {
			log.Printf("advance authorized staging queue: %v", err)
		}
		cursor = grant.EntryID
	}
	if len(pending) < limit {
		return ""
	}
	return cursor
}

func (s *Server) advanceQueuedStage(ctx context.Context, writer capturedWorktreeIndexWriter, grant reviewjobs.PendingWorktreeStageGrant) error {
	dir, err := s.stagedMessageDirectory(ctx, grant.RepositoryID)
	if err != nil {
		return err
	}
	unlock, acquired := s.repoLock.TryAcquire(dir)
	if !acquired {
		return nil
	}
	defer unlock()
	_, err = s.stagedMessages.AdvanceWorktreeStage(ctx, grant, func(ctx context.Context, entry reviewjobs.WorktreeQueueEntry) error {
		// Invalidate after any apply attempt. Publication may succeed before
		// settlement fails, leaving the same grant available for recovery.
		defer s.repos.InvalidateStatus(dir)
		return writer.applyCapturedWorktreeToIndex(ctx, dir, entry)
	})
	return err
}
