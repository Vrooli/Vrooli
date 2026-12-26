package deployment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const portableDeploymentSchemaVersion = 1
const portableDeploymentMaxCARBytes = 64 * 1024 * 1024
const portableAuthorityMaxBytes = 64 * 1024
const portableDeploymentMaxNames = 16

var portableDeploymentIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

// PortableNameAuthority contains disposable local authority needed to resume
// a task-owned IPNS name. Callers must treat AuthorityBytes as a secret.
type PortableNameAuthority struct {
	Provider        string `json:"provider"`
	Name            string `json:"name"`
	Target          string `json:"target"`
	AuthorityBytes  []byte `json:"authority_bytes"`
	AuthoritySHA256 string `json:"authority_sha256"`
}

// PortableDeployment packages one current Kubo release with enough receipt
// metadata and local IPNS authority for another operator to restore it.
// Storage repo IDs are intentionally removed before export.
type PortableDeployment struct {
	SchemaVersion     uint32                  `json:"schema_version"`
	Deployment        Record                  `json:"deployment"`
	ArtifactCAR       []byte                  `json:"artifact_car"`
	ArtifactCARSHA256 string                  `json:"artifact_car_sha256"`
	NameAuthorities   []PortableNameAuthority `json:"name_authorities"`
}

type portableCARExporter interface {
	ExportCAR(context.Context, StoredContent) ([]byte, error)
}

type portableAuthorityAdapter interface {
	ExportAuthority(context.Context, NamedContent) ([]byte, error)
	ImportAuthority(context.Context, string, []byte, StoredContent) (NamedContent, error)
	Teardown(context.Context, NamedContent) error
}

func (s *Service) ExportPortable(ctx context.Context, id string) (PortableDeployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Records == nil || s.Storage == nil {
		return PortableDeployment{}, errors.New("deployment export service is unavailable")
	}
	record, err := s.Records.Get(ctx, id)
	if err != nil {
		return PortableDeployment{}, fmt.Errorf("read deployment for export: %w", err)
	}
	if !portableReadyState(record.State) || record.PendingUpdateID != "" || record.PendingStorage != nil {
		return PortableDeployment{}, fmt.Errorf("deployment %q is not in a portable stable state %q", id, record.State)
	}
	if record.Storage.Provider != "kubo" || record.Storage.CID == "" || record.Storage.RepoID == "" {
		return PortableDeployment{}, errors.New("portable export currently requires task-owned Kubo content")
	}
	if len(record.Names) == 0 || len(record.Names) > portableDeploymentMaxNames {
		return PortableDeployment{}, fmt.Errorf("portable export requires between 1 and %d task-owned names", portableDeploymentMaxNames)
	}
	storage, err := portableStorageExporter(s.Storage, record.Storage.Provider)
	if err != nil {
		return PortableDeployment{}, err
	}
	car, err := storage.ExportCAR(ctx, record.Storage)
	if err != nil {
		return PortableDeployment{}, fmt.Errorf("export pinned Kubo release CAR: %w", err)
	}
	if len(car) == 0 || len(car) > portableDeploymentMaxCARBytes {
		return PortableDeployment{}, fmt.Errorf("portable CAR must be between 1 byte and %d bytes", portableDeploymentMaxCARBytes)
	}
	portableRecord := cloneRecord(record)
	portableRecord.Storage.RepoID = ""
	portableRecord.PendingStorage = nil
	portableRecord.PreviousStorage = nil

	portable := PortableDeployment{
		SchemaVersion:     portableDeploymentSchemaVersion,
		Deployment:        portableRecord,
		ArtifactCAR:       car,
		ArtifactCARSHA256: sha256Hex(car),
		NameAuthorities:   make([]PortableNameAuthority, 0, len(record.Names)),
	}
	for _, named := range record.Names {
		adapter, err := s.namingAdapter(named.Provider)
		if err != nil {
			return PortableDeployment{}, err
		}
		resolved, err := adapter.Resolve(ctx, named)
		if err != nil || resolved != record.Storage.URI || named.Target != record.Storage.URI {
			if err != nil {
				return PortableDeployment{}, fmt.Errorf("verify current local name %q before export: %w", named.Name, err)
			}
			return PortableDeployment{}, fmt.Errorf("local name %q resolves to %q; deployment content is %q", named.Name, resolved, record.Storage.URI)
		}
		authorityAdapter, ok := adapter.(portableAuthorityAdapter)
		if !ok {
			return PortableDeployment{}, fmt.Errorf("naming provider %q does not support portable authority export", named.Provider)
		}
		authority, err := authorityAdapter.ExportAuthority(ctx, named)
		if err != nil {
			return PortableDeployment{}, fmt.Errorf("export authority for local name %q: %w", named.Name, err)
		}
		if len(authority) == 0 || len(authority) > portableAuthorityMaxBytes {
			return PortableDeployment{}, fmt.Errorf("portable authority for %q has invalid size %d", named.Name, len(authority))
		}
		portable.NameAuthorities = append(portable.NameAuthorities, PortableNameAuthority{
			Provider: named.Provider, Name: named.Name, Target: named.Target,
			AuthorityBytes: authority, AuthoritySHA256: sha256Hex(authority),
		})
	}
	return portable, nil
}

func (s *Service) RestorePortable(ctx context.Context, portable PortableDeployment) (Record, error) {
	if err := validatePortableDeployment(portable); err != nil {
		return Record{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Records == nil || s.Storage == nil {
		return Record{}, errors.New("deployment restore service is unavailable")
	}
	if existing, err := s.Records.Get(ctx, portable.Deployment.ID); err == nil {
		if existing.Storage.Provider == portable.Deployment.Storage.Provider && existing.Storage.CID == portable.Deployment.Storage.CID && existing.Storage.URI == portable.Deployment.Storage.URI && existing.Storage.EntryPath == portable.Deployment.Storage.EntryPath && existing.ComputeReference == portable.Deployment.ComputeReference && sameNamedTargets(existing.Names, portable.Deployment.Names) {
			return existing, nil
		}
		return Record{}, fmt.Errorf("deployment %q already exists with different portable content", portable.Deployment.ID)
	} else if !errors.Is(err, ErrRecordNotFound) {
		return Record{}, fmt.Errorf("inspect restore target record: %w", err)
	}

	tempDir, err := createPortableTempDir()
	if err != nil {
		return Record{}, err
	}
	defer removePortableTempDir(tempDir)
	carPath := filepath.Join(tempDir, "release.car")
	if err := writePortableFile(carPath, portable.ArtifactCAR); err != nil {
		return Record{}, fmt.Errorf("stage portable CAR: %w", err)
	}
	source := portable.Deployment
	entryPath := source.Storage.EntryPath
	stored, err := s.Storage.Deploy(ctx, Artifact{
		Path: carPath, Name: "portable-" + source.ID, DeploymentID: source.ID,
		StorageProvider: "kubo", EntryPath: entryPath,
	})
	if err != nil {
		return Record{}, fmt.Errorf("restore portable Kubo CAR: %w", err)
	}
	cleanupStorage := true
	defer func() {
		if cleanupStorage {
			_ = s.Storage.Teardown(context.Background(), stored)
		}
	}()
	if stored.CID != source.Storage.CID {
		return Record{}, fmt.Errorf("restored CAR root %q does not match exported content %q", stored.CID, source.Storage.CID)
	}
	stored.EntryPath = entryPath
	if _, err := s.Storage.Resolve(ctx, stored); err != nil {
		return Record{}, fmt.Errorf("verify restored v1 entry bytes: %w", err)
	}

	newNames := make([]NamedContent, 0, len(portable.NameAuthorities))
	for _, authority := range portable.NameAuthorities {
		adapter, err := s.namingAdapter(authority.Provider)
		if err != nil {
			return Record{}, err
		}
		importer, ok := adapter.(portableAuthorityAdapter)
		if !ok {
			return Record{}, fmt.Errorf("naming provider %q does not support portable authority restore", authority.Provider)
		}
		named, err := importer.ImportAuthority(ctx, authority.Name, authority.AuthorityBytes, stored)
		if err != nil {
			for i := len(newNames) - 1; i >= 0; i-- {
				if cleanup, cleanupErr := s.namingAdapter(newNames[i].Provider); cleanupErr == nil {
					_ = cleanup.Teardown(context.Background(), newNames[i])
				}
			}
			return Record{}, fmt.Errorf("restore local name authority %q: %w", authority.Name, err)
		}
		if named.Target != authority.Target {
			_ = importer.Teardown(context.Background(), named)
			return Record{}, fmt.Errorf("restored name %q points at %q, expected exported target %q", named.Name, named.Target, authority.Target)
		}
		newNames = append(newNames, named)
	}
	restored := Record{
		ID: source.ID, ComputeReference: source.ComputeReference,
		Storage: stored, Names: newNames, State: "deployed",
	}
	if err := s.Records.Put(ctx, restored); err != nil {
		for i := len(newNames) - 1; i >= 0; i-- {
			if adapter, err := s.namingAdapter(newNames[i].Provider); err == nil {
				_ = adapter.Teardown(context.Background(), newNames[i])
			}
		}
		return Record{}, fmt.Errorf("persist restored deployment receipt: %w", err)
	}
	cleanupStorage = false
	return restored, nil
}

func portableStorageExporter(storage StorageAdapter, provider string) (portableCARExporter, error) {
	if router, ok := storage.(StorageRouter); ok {
		adapter, err := router.adapter(provider)
		if err != nil {
			return nil, err
		}
		if exporter, ok := adapter.(portableCARExporter); ok {
			return exporter, nil
		}
		return nil, fmt.Errorf("storage provider %q does not support portable CAR export", provider)
	}
	if exporter, ok := storage.(portableCARExporter); ok && storage.Name() == provider {
		return exporter, nil
	}
	return nil, fmt.Errorf("storage provider %q does not support portable CAR export", provider)
}

func validatePortableDeployment(portable PortableDeployment) error {
	if portable.SchemaVersion != portableDeploymentSchemaVersion {
		return fmt.Errorf("portable deployment schema version %d is not supported", portable.SchemaVersion)
	}
	record := portable.Deployment
	if !portableDeploymentIDPattern.MatchString(record.ID) || record.Storage.Provider != "kubo" || record.Storage.CID == "" || !ipnsCID.MatchString(record.Storage.CID) || record.Storage.URI != "ipfs://"+record.Storage.CID || record.Storage.RepoID != "" {
		return errors.New("portable deployment metadata has invalid Kubo content identity")
	}
	if !portableReadyState(record.State) || record.PendingUpdateID != "" || record.PendingExpected != "" || record.PendingArtifact != "" || record.PendingStorage != nil {
		return errors.New("portable deployment metadata is not a stable release")
	}
	entryPath := record.Storage.EntryPath
	clean := filepath.Clean(entryPath)
	if entryPath == "" || filepath.IsAbs(entryPath) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return errors.New("portable deployment entry path must stay inside its CAR")
	}
	if len(portable.ArtifactCAR) == 0 || len(portable.ArtifactCAR) > portableDeploymentMaxCARBytes || sha256Hex(portable.ArtifactCAR) != portable.ArtifactCARSHA256 {
		return errors.New("portable CAR is empty, oversized or has a mismatched SHA256")
	}
	if len(record.Names) == 0 || len(record.Names) > portableDeploymentMaxNames || len(portable.NameAuthorities) != len(record.Names) {
		return errors.New("portable deployment must include authority bytes for each stored name")
	}
	seen := map[string]bool{}
	for _, authority := range portable.NameAuthorities {
		if authority.Provider != "kubo-ipns" || authority.Name == "" || authority.Target != record.Storage.URI || len(authority.AuthorityBytes) == 0 || len(authority.AuthorityBytes) > portableAuthorityMaxBytes || sha256Hex(authority.AuthorityBytes) != authority.AuthoritySHA256 {
			return fmt.Errorf("portable authority for %q has invalid provider, target, size or checksum", authority.Name)
		}
		if seen[authority.Name] {
			return fmt.Errorf("portable authority repeats local name %q", authority.Name)
		}
		seen[authority.Name] = true
		found := false
		for _, named := range record.Names {
			if named.Provider == authority.Provider && named.Name == authority.Name && named.Target == authority.Target {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("portable authority %q does not match the deployment receipt", authority.Name)
		}
	}
	return nil
}

func portableReadyState(state string) bool {
	return state == "deployed" || state == "renewed" || state == "updated"
}

func sameNamedTargets(left, right []NamedContent) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].Provider != right[i].Provider || left[i].Name != right[i].Name || left[i].Target != right[i].Target {
			return false
		}
	}
	return true
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func createPortableTempDir() (string, error) {
	dir, err := os.MkdirTemp("", "decentralized-deploy-portable-")
	if err != nil {
		return "", fmt.Errorf("create private portable staging directory: %w", err)
	}
	return dir, nil
}

func removePortableTempDir(dir string) {
	_ = os.RemoveAll(dir)
}

func writePortableFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}
