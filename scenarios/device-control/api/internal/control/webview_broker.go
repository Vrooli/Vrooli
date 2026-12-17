package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	platform "github.com/vrooli/platform-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const webViewBrokerRecordVersion = 1
const maxWebViewBrokerRecordBytes = 16 << 10

// DefaultWebViewBrokerDirectory resolves below the shared runtime-home state
// entry rather than the variant-aware scenario storage root.
func DefaultWebViewBrokerDirectory() (string, error) {
	home, err := platform.HomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve WebView broker home: %w", err)
	}
	stateRoot, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return "", fmt.Errorf("resolve WebView broker runtime state: %w", err)
	}
	return filepath.Join(stateRoot, "locks", "device-control-webview"), nil
}

// webViewBrokerRecord is the variant-independent owner record shared by
// managed Device Control instances on this host. It intentionally omits
// renderer URL and ID; neither is needed to detach the host forward.
type webViewBrokerRecord struct {
	Version      int            `json:"version"`
	AttachmentID string         `json:"attachment_id"`
	DeviceID     string         `json:"device_id"`
	Actor        string         `json:"actor"`
	LeaseID      string         `json:"lease_id"`
	Transport    string         `json:"transport"`
	StrategyID   string         `json:"strategy_id"`
	Serial       string         `json:"serial,omitempty"`
	Phase        string         `json:"phase"`
	Endpoint     brokerEndpoint `json:"endpoint"`
	CreatedAt    time.Time      `json:"created_at"`
}

type brokerEndpoint struct {
	Package     string `json:"package"`
	Socket      string `json:"socket"`
	CDPEndpoint string `json:"cdp_endpoint"`
	Transport   string `json:"transport"`
}

// SetWebViewBrokerDirectory configures durable state shared by managed
// variants. Production uses the variant-independent runtime-home state entry;
// tests pass a private temporary directory. Call before accepting requests.
func (s *Service) SetWebViewBrokerDirectory(dir string) error {
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("WebView owner broker directory must be absolute")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create WebView owner broker directory: %w", err)
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("WebView owner broker path is not a real directory")
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("secure WebView owner broker directory: %w", err)
	}
	s.mu.Lock()
	s.webViewBrokerDir = dir
	s.mu.Unlock()
	return nil
}

// lockWebViewAttach serializes operations in this process and across managed
// variants that resolve the same host-state directory. The kernel releases the
// file lock if the owning process exits.
func (s *Service) lockWebViewAttach(ctx context.Context, deviceID string) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return nil, fmt.Errorf("WebView broker requires a device ID")
	}
	s.mu.Lock()
	if s.webViewAttachLocks == nil {
		s.webViewAttachLocks = make(map[string]*sync.Mutex)
	}
	lock := s.webViewAttachLocks[deviceID]
	if lock == nil {
		lock = &sync.Mutex{}
		s.webViewAttachLocks[deviceID] = lock
	}
	brokerDir := s.webViewBrokerDir
	s.mu.Unlock()
	for !lock.TryLock() {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
	unlockLocal := func() { lock.Unlock() }
	if brokerDir == "" {
		return unlockLocal, nil
	}
	lockPath, err := webViewBrokerPath(brokerDir, deviceID, ".lock")
	if err != nil {
		unlockLocal()
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		unlockLocal()
		return nil, fmt.Errorf("create WebView broker lock directory: %w", err)
	}
	unlockFile, err := platform.AcquireFileLockContext(ctx, lockPath)
	if err != nil {
		unlockLocal()
		return nil, fmt.Errorf("acquire cross-process WebView broker lock: %w", err)
	}
	return func() { unlockFile(); unlockLocal() }, nil
}

func webViewBrokerPath(dir, deviceID, suffix string) (string, error) {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(deviceID) == "" {
		return "", fmt.Errorf("WebView broker path is not configured")
	}
	digest := sha256.Sum256([]byte(deviceID))
	return filepath.Join(dir, hex.EncodeToString(digest[:])+suffix), nil
}

func (s *Service) readWebViewBrokerRecord(deviceID string) (*webViewBrokerRecord, error) {
	s.mu.Lock()
	dir := s.webViewBrokerDir
	s.mu.Unlock()
	if dir == "" {
		return nil, nil
	}
	path, err := webViewBrokerPath(dir, deviceID, ".json")
	if err != nil {
		return nil, err
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect WebView broker state: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 || info.Size() > maxWebViewBrokerRecordBytes {
		return nil, fmt.Errorf("WebView broker state is not a bounded regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open WebView broker state: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxWebViewBrokerRecordBytes+1))
	if err != nil || len(data) > maxWebViewBrokerRecordBytes {
		if err != nil {
			return nil, fmt.Errorf("read bounded WebView broker state: %w", err)
		}
		return nil, fmt.Errorf("WebView broker state exceeds its size bound")
	}
	var record webViewBrokerRecord
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return nil, fmt.Errorf("decode WebView broker state: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("WebView broker state contains trailing data")
	}
	if err := validateWebViewBrokerRecord(&record, deviceID); err != nil {
		return nil, err
	}
	return &record, nil
}

func validateWebViewBrokerRecord(record *webViewBrokerRecord, deviceID string) error {
	if record == nil || record.Version != webViewBrokerRecordVersion || record.AttachmentID == "" || record.DeviceID != deviceID || strings.TrimSpace(record.Actor) == "" || strings.TrimSpace(record.LeaseID) == "" || strings.TrimSpace(record.StrategyID) == "" || record.CreatedAt.IsZero() {
		return fmt.Errorf("WebView broker state has invalid owner identity")
	}
	switch record.Phase {
	case "prepared", "activating", "active", "ownership_conflict":
	default:
		return fmt.Errorf("WebView broker state has invalid phase")
	}
	if strings.TrimSpace(record.Endpoint.Package) == "" || !regexp.MustCompile(`^webview_devtools_remote_[0-9]+$`).MatchString(record.Endpoint.Socket) || record.Endpoint.Transport != "adb-forward" {
		return fmt.Errorf("WebView broker state has incomplete forward identity")
	}
	parsed, err := url.Parse(record.Endpoint.CDPEndpoint)
	if err != nil {
		return fmt.Errorf("WebView broker state has an invalid local forward endpoint")
	}
	port, portErr := strconv.Atoi(parsed.Port())
	if portErr != nil || parsed.Scheme != "http" || parsed.Hostname() != "127.0.0.1" || parsed.User != nil || parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" || port < 1 || port > 65535 {
		return fmt.Errorf("WebView broker state has an invalid local forward endpoint")
	}
	return nil
}

func (s *Service) writeWebViewBrokerRecord(record ownedWebViewAttachment) error {
	s.mu.Lock()
	dir := s.webViewBrokerDir
	syncDir := s.webViewBrokerDirSync
	s.mu.Unlock()
	if dir == "" {
		return nil
	}
	minimal := webViewBrokerRecord{
		Version: webViewBrokerRecordVersion, AttachmentID: record.endpoint.AttachmentID,
		DeviceID: record.deviceID, Actor: record.actor, LeaseID: record.leaseID,
		Transport: record.transport, StrategyID: record.strategyID, Serial: record.serial,
		Phase: record.phase, Endpoint: brokerEndpoint{Package: record.endpoint.Package, Socket: record.endpoint.Socket, CDPEndpoint: record.endpoint.CDPEndpoint, Transport: record.endpoint.Transport},
		CreatedAt: time.Now().UTC(),
	}
	if err := validateWebViewBrokerRecord(&minimal, record.deviceID); err != nil {
		return err
	}
	path, err := webViewBrokerPath(dir, record.deviceID, ".json")
	if err != nil {
		return err
	}
	data, err := json.Marshal(minimal)
	if err != nil {
		return err
	}
	if len(data) > maxWebViewBrokerRecordBytes {
		return fmt.Errorf("WebView broker state exceeds its size bound")
	}
	if syncDir == nil {
		syncDir = syncWebViewBrokerDirectory
	}
	return atomicWriteWebViewBrokerRecordWithSync(path, data, syncDir)
}

func atomicWriteWebViewBrokerRecordWithSync(path string, data []byte, syncDir func(string) error) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".webview-owner-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary WebView broker state: %w", err)
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if err := temp.Chmod(0o600); err != nil {
		_ = temp.Close()
		return err
	}
	if _, err := temp.Write(data); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write WebView broker state: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync WebView broker state: %w", err)
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tempName, path); err != nil {
		return fmt.Errorf("commit WebView broker state: %w", err)
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("sync WebView broker directory after commit: %w", err)
	}
	return nil
}

func syncWebViewBrokerDirectory(dir string) error {
	dirFile, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open directory for durability sync: %w", err)
	}
	if err := dirFile.Sync(); err != nil {
		_ = dirFile.Close()
		return fmt.Errorf("sync directory metadata: %w", err)
	}
	if err := dirFile.Close(); err != nil {
		return fmt.Errorf("close directory after durability sync: %w", err)
	}
	return nil
}

func (s *Service) clearWebViewBrokerRecord(deviceID, attachmentID string) error {
	s.mu.Lock()
	dir := s.webViewBrokerDir
	syncDir := s.webViewBrokerDirSync
	s.mu.Unlock()
	if dir == "" {
		return nil
	}
	record, err := s.readWebViewBrokerRecord(deviceID)
	if err != nil || record == nil {
		return err
	}
	if record.AttachmentID != attachmentID {
		return fmt.Errorf("WebView broker record belongs to a different attachment")
	}
	path, err := webViewBrokerPath(dir, deviceID, ".json")
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove WebView broker state: %w", err)
	}
	if syncDir == nil {
		syncDir = syncWebViewBrokerDirectory
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("sync WebView broker directory after removal: %w", err)
	}
	return nil
}

func (s *Service) installWebViewBrokerRecord(record *webViewBrokerRecord) error {
	if record == nil {
		return nil
	}
	if err := validateWebViewBrokerRecord(record, record.DeviceID); err != nil {
		return err
	}
	item := ownedWebViewAttachment{
		endpoint: strategy.WebViewEndpoint{
			AttachmentID: record.AttachmentID, Package: record.Endpoint.Package,
			Socket: record.Endpoint.Socket, CDPEndpoint: record.Endpoint.CDPEndpoint,
			Transport: record.Endpoint.Transport,
		},
		deviceID: record.DeviceID, actor: record.Actor, leaseID: record.LeaseID,
		transport: record.Transport, strategyID: record.StrategyID, serial: record.Serial,
		phase: record.Phase, detachMu: &sync.Mutex{},
	}
	s.mu.Lock()
	existing, hasExisting := s.webViewAttachments[item.endpoint.AttachmentID]
	s.mu.Unlock()
	if hasExisting && item.detacher == nil {
		item.detacher = existing.detacher
		item.inFlight = existing.inFlight
	}
	if item.detacher == nil {
		item.detacher = s.webViewDetacherForAttachment(item)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, existing := range s.webViewAttachments {
		if existing.deviceID == item.deviceID && id != item.endpoint.AttachmentID {
			return fmt.Errorf("another WebView attachment is already loaded for this device")
		}
	}
	if existing, ok := s.webViewAttachments[item.endpoint.AttachmentID]; ok {
		if existing.deviceID != item.deviceID || existing.actor != item.actor || existing.leaseID != item.leaseID {
			return fmt.Errorf("WebView broker owner conflicts with local recovery state")
		}
		if existing.detacher != nil {
			item.detacher = existing.detacher
		}
		// The recovery journal deliberately omits renderer details. Preserve
		// them only for this process's matching live attachment.
		if existing.endpoint.Package != item.endpoint.Package || existing.endpoint.Socket != item.endpoint.Socket || existing.endpoint.CDPEndpoint != item.endpoint.CDPEndpoint || existing.endpoint.Transport != item.endpoint.Transport {
			return fmt.Errorf("WebView broker route conflicts with local recovery state")
		}
		item.endpoint, item.detachMu = existing.endpoint, existing.detachMu
		item.inFlight, item.consumed, item.expiry = existing.inFlight, existing.consumed, existing.expiry
	}
	if s.webViewAttachments == nil {
		s.webViewAttachments = make(map[string]ownedWebViewAttachment)
	}
	s.webViewAttachments[item.endpoint.AttachmentID] = item
	return nil
}

// adoptLocalWebViewRecord publishes a variant-local journal into the shared
// broker when an older version (or interrupted upgrade) has a journal but no
// broker record. Callers hold the per-device broker lock. A local journal is
// already durable evidence of the original owner; publishing it fences other
// managed variants without guessing whether its forward exists.
func (s *Service) adoptLocalWebViewRecord(deviceID string) (*webViewBrokerRecord, error) {
	s.mu.Lock()
	var found *ownedWebViewAttachment
	for _, item := range s.webViewAttachments {
		if item.deviceID != deviceID {
			continue
		}
		if found != nil {
			s.mu.Unlock()
			return nil, fmt.Errorf("multiple local WebView journals exist for device %q; refusing broker adoption", deviceID)
		}
		copy := item
		found = &copy
	}
	s.mu.Unlock()
	if found == nil {
		return nil, nil
	}
	if found.inFlight {
		return nil, fmt.Errorf("WebView attachment %s is still in flight; refusing broker adoption", found.endpoint.AttachmentID)
	}
	if err := s.writeWebViewBrokerRecord(*found); err != nil {
		return nil, fmt.Errorf("adopt local WebView owner journal into broker: %w", err)
	}
	return s.readWebViewBrokerRecord(deviceID)
}
