package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

type durableState struct {
	SchemaVersion    int                            `json:"schema_version,omitempty"`
	Connections      map[string]ConnectionRecord    `json:"connections"`
	Requests         map[string]string              `json:"requests"`
	GoogleCandidates map[string]googleCandidate     `json:"google_candidates,omitempty"`
	GoogleProfiles   map[string]googleProfileRecord `json:"google_profiles,omitempty"`
}

const currentStoreSchemaVersion = 1

type Store struct {
	mu        sync.Mutex
	path      string
	filename  string
	fileRoots *filerouting.RoutedRoots
	data      durableState
}

func NewStore(path string, fileRoots ...*filerouting.RoutedRoots) (*Store, error) {
	absPath, err := resolveStorePath(path)
	if err != nil {
		return nil, err
	}
	dir, err := storeRoot(absPath, fileRoots)
	if err != nil {
		return nil, err
	}
	s := &Store{path: absPath, filename: filepath.Base(absPath), data: durableState{SchemaVersion: currentStoreSchemaVersion, Connections: map[string]ConnectionRecord{}, Requests: map[string]string{}}}
	if len(fileRoots) > 0 {
		s.fileRoots = fileRoots[0]
	}
	contents, err := readStoreFile(dir, s.filename)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	// Existing files must decode from zero so an absent schema_version is
	// interpreted as legacy v0 rather than inheriting the new-store default.
	s.data = durableState{}
	if err := json.Unmarshal(contents, &s.data); err != nil {
		return nil, fmt.Errorf("decode connection state: %w", err)
	}
	if err := migrateStore(s); err != nil {
		return nil, err
	}
	return s, nil
}

func readStoreFile(dir, filename string) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open connection state root: %w", err)
	}
	contents, readErr := root.ReadFile(filename)
	closeErr := root.Close()
	if readErr != nil {
		if closeErr != nil {
			readErr = errors.Join(readErr, fmt.Errorf("close connection state root: %w", closeErr))
		}
		return nil, fmt.Errorf("read connection state: %w", readErr)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close connection state root: %w", closeErr)
	}
	return contents, nil
}

func resolveStorePath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("connection state path is required")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve connection state path: %w", err)
	}
	return absPath, nil
}

func storeRoot(absPath string, roots []*filerouting.RoutedRoots) (string, error) {
	dir := filepath.Dir(absPath)
	if len(roots) == 0 || roots[0] == nil {
		return dir, nil
	}
	dir, err := roots[0].Pick(context.Background(), storage.ClassData)
	if err != nil {
		return "", fmt.Errorf("select connection state root: %w", err)
	}
	return dir, nil
}

func migrateStore(s *Store) error {
	if s.data.SchemaVersion > currentStoreSchemaVersion {
		return fmt.Errorf("connection state schema version %d is newer than supported version %d", s.data.SchemaVersion, currentStoreSchemaVersion)
	}
	for s.data.SchemaVersion < currentStoreSchemaVersion {
		switch s.data.SchemaVersion {
		case 0:
			initializeStoreMaps(s)
			quarantineLegacyOwners(s)
			s.data.SchemaVersion = 1
		default:
			return fmt.Errorf("no connection state migration from schema version %d", s.data.SchemaVersion)
		}
	}
	initializeStoreMaps(s)
	return nil
}

func initializeStoreMaps(s *Store) {
	if s.data.Connections == nil {
		s.data.Connections = map[string]ConnectionRecord{}
	}
	if s.data.Requests == nil {
		s.data.Requests = map[string]string{}
	}
	if s.data.GoogleCandidates == nil {
		s.data.GoogleCandidates = map[string]googleCandidate{}
	}
	if s.data.GoogleProfiles == nil {
		s.data.GoogleProfiles = map[string]googleProfileRecord{}
	}
}

func quarantineLegacyOwners(s *Store) {
	// Older pilot records used caller-supplied owner headers and globally
	// addressed credential identities. Quarantine unverified ownership rather
	// than silently assigning the old secret to a verified account.
	normalized := make(map[string]ConnectionRecord, len(s.data.Connections))
	legacyOwnershipFound := false
	for key, record := range s.data.Connections {
		if strings.TrimSpace(record.ID) == "" {
			record.ID = key
		}
		validCredentialRef := record.CredentialAuthorityRef == authorityRef(record.Owner, record.ID) || (record.ConnectorID == "gmail" && validAttemptID(record.GoogleCandidateID) && record.ID == googleConnectionID(record.GoogleCandidateID) && record.CredentialAuthorityRef == googleCandidateCredential(record.Owner, record.GoogleCandidateID))
		if record.Owner == "" || !validCredentialRef {
			legacyOwnershipFound = true
			record.Owner = ""
			record.Status = commonv1.ConnectionStatus_CONNECTION_STATUS_DISCONNECTED
			record.ReasonCode = "legacy_unverified_owner"
			record.NextAction = "Reconnect this account under verified sign-in"
		}
		normalized[connectionStoreKey(record.Owner, record.ID)] = record
	}
	s.data.Connections = normalized
	if legacyOwnershipFound {
		// Idempotency keys from the pilot were partitioned by an unverified
		// caller string and cannot safely be rebound to verified principals.
		s.data.Requests = map[string]string{}
	}
}

func (s *Store) snapshot() durableState {
	return durableState{SchemaVersion: s.data.SchemaVersion, Connections: s.data.Connections, Requests: s.data.Requests, GoogleCandidates: s.data.GoogleCandidates, GoogleProfiles: s.data.GoogleProfiles}
}

func (s *Store) saveLocked(ctx context.Context) error {
	encoded, err := json.MarshalIndent(s.snapshot(), "", "  ")
	if err != nil {
		return fmt.Errorf("encode connection state: %w", err)
	}
	dir := filepath.Dir(s.path)
	if s.fileRoots != nil {
		dir, err = s.fileRoots.Pick(ctx, storage.ClassData)
		if err != nil {
			return fmt.Errorf("select connection data root: %w", err)
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open connection data root: %w", err)
	}
	writeErr := storage.WriteFileAtomicInRoot(root, s.filename, append(encoded, '\n'), 0o600)
	closeErr := root.Close()
	if writeErr != nil {
		return fmt.Errorf("commit connection state: %w", writeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close connection data root: %w", closeErr)
	}
	if s.fileRoots != nil {
		s.fileRoots.RecordWrite(ctx)
	}
	return nil
}
