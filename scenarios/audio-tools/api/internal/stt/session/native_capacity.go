package session

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/retention"
)

const (
	// Padded beyond an hour at 16 kHz PCM16 while admitting no more than
	// two complete native turns in the normal registry.
	nativeReplayBytes       = 75 * 60 * 16000 * 2
	nativeReplaySessions    = 2
	nativeReplayMaxEntries  = 288_000
	nativeReplayDiskFloor   = 256 << 20
	nativeReplayClaimSuffix = ".native-replay"
	nativeParkedSessions    = 16
	nativeParkedDiskBytes   = 256 << 20
)

type nativeReplayKey struct {
	directory, sessionID string
}

type parkedReplay struct {
	Actor       string `json:"actor"`
	TokenDigest string `json:"token_sha256"`
}

type nativeReplayClaim struct {
	active bool
	parked *parkedReplay
	bytes  int64
}

// nativeReplayCapacity holds whole-turn commitments. Jobs outside this
// registry can still consume the underlying filesystem; the free-space
// probe accounts for them at admission.
type nativeReplayCapacity struct {
	mu          sync.Mutex
	claims      map[nativeReplayKey]nativeReplayClaim
	directories map[string]bool
	perTurn     int
	maxTurns    int
	diskFloor   int64
	freeSpace   retention.FreeSpaceFunc
	maxParked   int
	parkedBytes int64
}

func newNativeReplayCapacity() *nativeReplayCapacity {
	return &nativeReplayCapacity{
		claims: make(map[nativeReplayKey]nativeReplayClaim), directories: make(map[string]bool),
		perTurn: nativeReplayBytes, maxTurns: nativeReplaySessions, diskFloor: nativeReplayDiskFloor,
		freeSpace: retention.FreeSpace,
		maxParked: nativeParkedSessions, parkedBytes: nativeParkedDiskBytes,
	}
}

func (c *nativeReplayCapacity) inventory(directory string, ttl time.Duration) (map[nativeReplayKey]time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.directories[directory] {
		return nil, nil
	}
	entries, err := os.ReadDir(directory)
	if errors.Is(err, os.ErrNotExist) {
		c.directories[directory] = true
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	active := make(map[nativeReplayKey]time.Time)
	claims := make(map[nativeReplayKey]nativeReplayClaim)
	for _, entry := range entries {
		id, ok := strings.CutSuffix(entry.Name(), nativeReplayClaimSuffix)
		if !ok || !validSessionID(id) {
			continue
		}
		if entry.Type()&os.ModeType != 0 {
			return nil, fmt.Errorf("invalid native replay reservation")
		}
		key := nativeReplayKey{directory, id}
		latest, err := replayLastWrite(key)
		if err != nil {
			return nil, err
		}
		if latest.IsZero() || time.Since(latest) >= ttl {
			if err := unlinkSessionSpool(key); err != nil {
				return nil, err
			}
			continue
		}
		claim, err := readNativeClaim(key)
		if err != nil {
			return nil, err
		}
		claims[key] = claim
		active[key] = latest.Add(ttl)
	}
	for key, claim := range claims {
		c.claims[key] = claim
	}
	c.directories[directory] = true
	return active, nil
}

func replayLastWrite(key nativeReplayKey) (time.Time, error) {
	var latest time.Time
	for _, suffix := range []string{".json", ".jsonl"} {
		info, err := os.Stat(filepath.Join(key.directory, key.sessionID+suffix))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return time.Time{}, err
		}
		if info.ModTime().After(latest) {
			latest = info.ModTime()
		}
	}
	return latest, nil
}

func (c *nativeReplayCapacity) reserve(key nativeReplayKey) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if claim := c.claims[key]; claim.active {
		return c.perTurn, nil
	} else if claim.parked != nil {
		return 0, ErrInvalidResumeToken
	}
	if err := c.checkAdmissionLocked(key); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(key.directory, 0o700); err != nil {
		return 0, err
	}
	marker, err := os.OpenFile(filepath.Join(key.directory, key.sessionID+nativeReplayClaimSuffix), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return 0, err
	}
	if err := marker.Close(); err != nil {
		_ = os.Remove(marker.Name())
		return 0, err
	}
	c.claims[key] = nativeReplayClaim{active: true}
	return c.perTurn, nil
}

func (c *nativeReplayCapacity) checkAdmissionLocked(key nativeReplayKey) error {
	var active int64
	for _, claim := range c.claims {
		if claim.active {
			active++
		}
	}
	if active >= int64(c.maxTurns) {
		return ErrResourceExhausted
	}
	free, err := c.freeSpace(key.directory)
	if err != nil {
		return fmt.Errorf("probe native replay filesystem: %w", err)
	}
	// Parked bytes already consume observed disk space. Reserve full
	// growth room only for active owners and the incoming turn.
	if free < c.diskFloor+c.diskPeak()*(active+1) {
		return ErrResourceExhausted
	}
	return nil
}

// Begin a cold resume before loading any PCM. Keep the parked disk budget
// charged and its marker intact until the authenticated load succeeds.
func (c *nativeReplayCapacity) beginResume(key nativeReplayKey, token, actor string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	claim := c.claims[key]
	if claim.parked == nil {
		return false, nil
	}
	if (claim.parked.Actor != "" && actor != claim.parked.Actor) ||
		subtle.ConstantTimeCompare([]byte(replayTokenDigest(token)), []byte(claim.parked.TokenDigest)) != 1 {
		return false, ErrInvalidResumeToken
	}
	if err := c.checkAdmissionLocked(key); err != nil {
		return false, err
	}
	claim.active = true
	c.claims[key] = claim
	return true, nil
}

func (c *nativeReplayCapacity) finishResume(key nativeReplayKey, restore bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	claim := c.claims[key]
	if restore {
		if err := writeNativeClaim(key, nil); err != nil {
			return err
		}
		claim.parked = nil
		claim.bytes = 0
	} else {
		claim.active = false
	}
	c.claims[key] = claim
	return nil
}

func (c *nativeReplayCapacity) park(key nativeReplayKey, token, actor string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	claim := c.claims[key]
	if !claim.active {
		return false, nil
	}
	used, err := replaySpoolBytes(key)
	if err != nil || used == 0 {
		return false, err
	}
	var bytes int64
	var turns int
	for _, existing := range c.claims {
		if existing.parked != nil {
			turns++
			bytes += existing.bytes
		}
	}
	if turns >= c.maxParked || used > c.parkedBytes-bytes {
		return false, nil
	}
	parked := &parkedReplay{Actor: actor, TokenDigest: replayTokenDigest(token)}
	encoded, err := json.Marshal(parked)
	if err != nil {
		return false, err
	}
	if err := writeNativeClaim(key, encoded); err != nil {
		return false, err
	}
	c.claims[key] = nativeReplayClaim{parked: parked, bytes: used}
	return true, nil
}

func replayTokenDigest(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}

func readNativeClaim(key nativeReplayKey) (nativeReplayClaim, error) {
	path := filepath.Join(key.directory, key.sessionID+nativeReplayClaimSuffix)
	info, err := os.Stat(path)
	if err != nil {
		return nativeReplayClaim{}, err
	}
	if info.Size() == 0 {
		return nativeReplayClaim{active: true}, nil // Original whole-turn marker.
	}
	if info.Size() > 4096 {
		return nativeReplayClaim{}, fmt.Errorf("invalid parked native replay marker size")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nativeReplayClaim{}, err
	}
	var parked parkedReplay
	if err := json.Unmarshal(data, &parked); err != nil || len(parked.TokenDigest) != sha256.Size*2 {
		return nativeReplayClaim{}, fmt.Errorf("invalid parked native replay marker")
	}
	used, err := replaySpoolBytes(key)
	return nativeReplayClaim{parked: &parked, bytes: used}, err
}

func writeNativeClaim(key nativeReplayKey, data []byte) error {
	file, err := os.CreateTemp(key.directory, ".native-claim-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(key.directory, key.sessionID+nativeReplayClaimSuffix))
}

func (c *nativeReplayCapacity) diskPeak() int64 {
	return int64(c.perTurn)*2 + (128 << 20)
}

// appendRoom guards the real spool footprint and the observed filesystem
// floor. The session lock serializes its writes. Other owners' concurrent
// filesystem writes can still cause a normal IO failure.
func (c *nativeReplayCapacity) appendRoom(key nativeReplayKey) (int64, error) {
	free, err := c.freeSpace(key.directory)
	if err != nil {
		return 0, err
	}
	used, err := replaySpoolBytes(key)
	if err != nil {
		return 0, err
	}
	room := min(free-c.diskFloor, c.diskPeak()-used)
	if room <= 0 {
		return 0, ErrResourceExhausted
	}
	return room, nil
}

func replaySpoolBytes(key nativeReplayKey) (int64, error) {
	used := int64(0)
	for _, suffix := range []string{".json", ".jsonl"} {
		info, err := os.Stat(filepath.Join(key.directory, key.sessionID+suffix))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, err
		}
		used += info.Size()
	}
	return used, nil
}

func (c *nativeReplayCapacity) release(key nativeReplayKey) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := os.Remove(filepath.Join(key.directory, key.sessionID+nativeReplayClaimSuffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	delete(c.claims, key)
	return nil
}

func unlinkSessionSpool(key nativeReplayKey) error {
	for _, suffix := range []string{".json", ".jsonl", nativeReplayClaimSuffix} {
		if err := os.Remove(filepath.Join(key.directory, key.sessionID+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove session spool %q: %w", key.sessionID, err)
		}
	}
	return nil
}
