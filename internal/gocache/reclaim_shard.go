package gocache

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type sweeper struct {
	state    *protocolState
	store    Store
	root     *os.Root
	cutoff   time.Time
	now      func() time.Time
	audit    storeAuditor
	pins     *pinSnapshot
	receipt  *Receipt
	deadline time.Time
}

type candidate struct {
	id    ID
	path  string
	bytes int64
	temp  bool
}

// shard sweeps one shard. It reports whether the shard was finished and,
// when the sweep must stop, why.
func (s *sweeper) shard(shard byte, maxBytes int64) (bool, string, error) {
	candidates, err := s.candidates(shard)
	if err != nil {
		return false, "", err
	}
	if len(candidates) == 0 {
		return true, "", nil
	}
	if acquired, err := s.lockExclusive(); err != nil {
		return false, "", err
	} else if !acquired {
		s.receipt.BlockedReason = "timed out waiting for live sessions to release the coordination lock"
		return false, StopLockTimeout, nil
	}
	defer func() { _ = unlock(s.state.coord) }() // cleanup only; the audit result is the outcome
	if s.root != nil && !sameRoot(s.root, s.store.Root) {
		s.receipt.BlockedReason = "alternate cache changed identity during reclaim"
		return false, StopBlocked, nil
	}
	report, err := s.audit.run()
	s.receipt.Audit = &report
	if err != nil {
		s.receipt.BlockedReason = "go-command audit failed: " + err.Error()
		return false, StopBlocked, nil
	}
	if !report.Clear() {
		s.receipt.BlockedReason = unmediatedReason(report)
		return false, StopBlocked, nil
	}
	if err := s.pins.refresh(s.state.sessionsDir()); err != nil {
		return false, "", err
	}
	if s.pins.unreadable != "" {
		s.receipt.BlockedReason = "live session journal " + s.pins.unreadable + " has an unknown format"
		return false, StopBlocked, nil
	}
	if s.root != nil && s.pins.liveSessions() != 0 {
		s.receipt.BlockedReason = "alternate cache must have no live sessions"
		return false, StopBlocked, nil
	}
	for _, c := range candidates {
		if maxBytes > 0 && s.receipt.FreedBytes >= maxBytes {
			return false, "", nil
		}
		if !c.temp && s.pins.pinned(c.id) {
			s.receipt.SkippedPinned++
			continue
		}
		path := c.path
		lstat := os.Lstat
		if s.root != nil {
			path = filepath.Join(shardName(shard), filepath.Base(path))
			lstat = s.root.Lstat
		}
		info, err := lstat(path)
		if err != nil {
			continue
		}
		if !c.temp && info.ModTime().After(s.cutoff) {
			s.receipt.SkippedRecentlyUsed++
			continue
		}
		if s.root != nil {
			if info.IsDir() {
				err = s.root.RemoveAll(path)
			} else {
				err = s.root.Remove(path)
			}
		} else if info.IsDir() {
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			s.receipt.FailedRemovals++
			if s.receipt.FirstFailure == "" {
				s.receipt.FirstFailure = err.Error()
			}
			continue
		}
		s.receipt.FreedBytes += c.bytes
		s.receipt.RemovedEntries++
	}
	return true, "", nil
}

// candidates lists the shard's entries last used at or before the cutoff,
// oldest first in directory order, plus abandoned staged writes. Listing
// happens without the coordination lock; every candidate is re-checked
// under it.
func (s *sweeper) candidates(shard byte) ([]candidate, error) {
	dir := filepath.Join(s.store.Root, shardName(shard))
	entries, err := readCacheShard(dir, s.root != nil)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list cache shard %s: %w", shardName(shard), err)
	}
	staleTemp := s.now().Add(-staleTempAge)
	var out []candidate
	for _, entry := range entries {
		name := entry.Name()
		id, _, isEntry := parseEntryName(name)
		isTemp := !isEntry && strings.Contains(name, tempMarker)
		if !isEntry && !isTemp {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(dir, name)
		switch {
		case isTemp && info.ModTime().Before(staleTemp):
			out = append(out, candidate{path: path, bytes: allocatedBytes(info), temp: true})
		case isEntry && !info.ModTime().After(s.cutoff):
			out = append(out, candidate{id: id, path: path, bytes: treeBytes(path, info)})
		}
	}
	return out, nil
}

// A freshly pinned GOENV can share its timestamp window with a short compiler
// probe. Wait outside the coordination lock. Every attempt must rediscover
// candidates, reacquire the lock, audit live commands and refresh session pins.
func (s *sweeper) auditedShard(shard byte, maxBytes int64) (bool, string, error) {
	for attempt := 0; ; attempt++ {
		done, stop, err := s.shard(shard, maxBytes)
		if err != nil || stop != StopBlocked || attempt >= 3 || s.receipt.Audit == nil || len(s.receipt.Audit.Unmediated) == 0 {
			return done, stop, err
		}
		for _, finding := range s.receipt.Audit.Unmediated {
			if finding.Reason != uncertainEnvOrder {
				return done, stop, err
			}
		}
		if s.receipt.BlockedReason != unmediatedReason(*s.receipt.Audit) {
			return done, stop, err
		}
		pause := 100 * time.Millisecond << attempt
		if !s.deadline.IsZero() && !s.now().Add(pause).Before(s.deadline) {
			return done, stop, err
		}
		time.Sleep(pause)
		if !s.deadline.IsZero() && !s.now().Before(s.deadline) {
			return done, stop, err
		}
		s.receipt.BlockedReason = ""
		s.receipt.Audit = nil
	}
}
