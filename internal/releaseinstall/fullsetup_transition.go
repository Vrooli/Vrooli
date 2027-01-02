package releaseinstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/vrooli/internal/cliinstall"
	"github.com/vrooli/vrooli/internal/config"
	publicbundle "github.com/vrooli/vrooli/packages/node-bundle"
	setupcontract "github.com/vrooli/vrooli/packages/setup-contract"
)

const (
	// FullSetupTransitionSchemaVersion versions explicit full-setup upgrade and
	// rollback plans.
	FullSetupTransitionSchemaVersion = 1

	fullSetupOpUpgrade  = "full_setup_upgrade"
	fullSetupOpRollback = "full_setup_rollback"

	fullSetupTransitionSchemaVersion    = 1
	fullSetupTransitionRecordName       = "transition-record.json"
	fullSetupTransitionPlanName         = "plan.json"
	fullSetupTransitionEvidenceName     = "evidence"
	fullSetupTransitionStagePrefix      = ".transition-"
	fullSetupTransitionQuarantinePrefix = ".quarantine-transition-"
	fullSetupGenerationSchemaVersion    = 1
	fullSetupGenerationMetaName         = "generation.json"
	fullSetupGenerationFilesName        = "files"
	fullSetupGenerationEvidenceName     = "evidence"
	fullSetupGenerationStagePrefix      = ".generation-"
	fullSetupGenerationQuarantinePrefix = ".quarantine-generation-"
	fullSetupGenerationModeMask         = 0o777
	fullSetupTransitionMaxRecordBytes   = 4 << 20
)

// FullSetupGenerationRef is the frozen public identity of one retained signed
// full-setup generation. It never carries paths or account identity.
type FullSetupGenerationRef struct {
	ManifestSHA256   string              `json:"manifest_sha256"`
	Version          string              `json:"version"`
	Revision         string              `json:"revision"`
	Channel          string              `json:"channel"`
	SourceDigest     string              `json:"source_digest"`
	Publisher        string              `json:"publisher"`
	Profile          string              `json:"profile"`
	Target           publicbundle.Target `json:"target"`
	SourceTreeDigest string              `json:"source_tree_digest"`
	Bytes            uint64              `json:"bytes"`
	SnapshotSHA256   string              `json:"snapshot_sha256"`
}

// FullSetupTransitionPlan is the immutable review of one explicit full-setup
// upgrade or rollback within the same verified current-account installation.
type FullSetupTransitionPlan struct {
	SchemaVersion      int                          `json:"schema_version"`
	Operation          string                       `json:"operation"`
	Supported          bool                         `json:"supported"`
	State              string                       `json:"state"`
	From               FullSetupRelease             `json:"from"`
	Release            FullSetupRelease             `json:"release"`
	Target             publicbundle.Target          `json:"target"`
	Account            string                       `json:"account"`
	Profile            setupcontract.Profile        `json:"profile"`
	Location           FullSetupLocation            `json:"location"`
	Selection          FullSetupSelection           `json:"selection"`
	Acquisition        FullSetupAcquisition         `json:"acquisition"`
	Footprint          FullSetupFootprint           `json:"footprint"`
	Dependencies       []FullSetupDependency        `json:"dependencies"`
	ApprovalBoundaries []FullSetupApprovalBoundary  `json:"approval_boundaries"`
	CurrentGeneration  FullSetupGenerationRef       `json:"current_generation"`
	RetainedGeneration FullSetupGenerationRef       `json:"retained_generation"`
	RemovePaths        []string                     `json:"remove_paths,omitempty"`
	Removals           []FullSetupTransitionRemoval `json:"removals,omitempty"`
	Blockers           []FullSetupBlocker           `json:"blockers,omitempty"`
	ReviewSHA256       string                       `json:"review_sha256,omitempty"`
}

// FullSetupTransitionRemoval is one exact file removal authorized by a frozen
// rollback plan. Present is false when the path was authorized absent and must
// never be deleted if it appears later.
type FullSetupTransitionRemoval struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Mode    uint32 `json:"mode"`
	Present bool   `json:"present"`
}

type fullSetupTransitionRemovalPath = FullSetupTransitionRemoval

// FullSetupTransitionOutcome reports the observed result of one explicit
// reviewed upgrade or rollback.
type FullSetupTransitionOutcome struct {
	Plan         FullSetupTransitionPlan `json:"plan"`
	Result       Result                  `json:"result,omitempty"`
	ReceiptPath  string                  `json:"receipt_path,omitempty"`
	Verification FullSetupReadiness      `json:"verification,omitempty"`
	Complete     bool                    `json:"complete"`
	Message      string                  `json:"message,omitempty"`
}

type FullSetupGenerationFile struct {
	Path   string `json:"path"`
	Asset  string `json:"asset"`
	Kind   string `json:"kind"`
	SHA256 string `json:"sha256"`
	Mode   uint32 `json:"mode"`
	Size   int64  `json:"size"`
	Stored string `json:"stored"`
}

type fullSetupGenerationRecord struct {
	SchemaVersion     int                       `json:"schema_version"`
	ManifestSHA256    string                    `json:"manifest_sha256"`
	AccountBinding    string                    `json:"account_binding"`
	Version           string                    `json:"version"`
	Revision          string                    `json:"revision"`
	Channel           string                    `json:"channel"`
	Dirty             bool                      `json:"dirty,omitempty"`
	BuiltAt           string                    `json:"built_at,omitempty"`
	SourceDigest      string                    `json:"source_digest"`
	Publisher         string                    `json:"publisher"`
	SourceTreeDigest  string                    `json:"source_tree_digest"`
	Target            publicbundle.Target       `json:"target"`
	Profile           string                    `json:"profile"`
	ResourceArtifacts bool                      `json:"resource_artifacts,omitempty"`
	InstallDir        string                    `json:"install_dir"`
	SourceRoot        string                    `json:"source_root"`
	Receipt           Receipt                   `json:"receipt"`
	SourcePointer     string                    `json:"source_pointer"`
	EvidenceDigest    string                    `json:"evidence_digest"`
	EvidenceBytes     uint64                    `json:"evidence_bytes"`
	Files             []FullSetupGenerationFile `json:"files"`
	TotalBytes        uint64                    `json:"total_bytes"`
	SnapshotSHA256    string                    `json:"snapshot_sha256"`
}

type fullSetupTransitionRecord struct {
	SchemaVersion          int    `json:"schema_version"`
	CurrentManifestSHA256  string `json:"current_manifest_sha256"`
	RetainedManifestSHA256 string `json:"retained_manifest_sha256,omitempty"`
}

type fullSetupTransitionMarker struct {
	SchemaVersion        int                          `json:"schema_version"`
	Operation            string                       `json:"operation"`
	ReviewSHA256         string                       `json:"review_sha256"`
	From                 FullSetupRelease             `json:"from"`
	To                   FullSetupRelease             `json:"to"`
	Retained             FullSetupGenerationRef       `json:"retained"`
	CurrentGeneration    FullSetupGenerationRef       `json:"current_generation"`
	Target               publicbundle.Target          `json:"target"`
	Profile              string                       `json:"profile"`
	InstallDir           string                       `json:"install_dir"`
	SourceRootFrom       string                       `json:"source_root_from"`
	SourceRootTo         string                       `json:"source_root_to"`
	TargetEvidenceDigest string                       `json:"target_evidence_digest,omitempty"`
	RemovePaths          []string                     `json:"remove_paths,omitempty"`
	Removals             []FullSetupTransitionRemoval `json:"removals,omitempty"`
}

func fullSetupTransitionRoot(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), "state", "full-setup", "transition")
}

func fullSetupTransitionPlanPath(home string) string {
	return filepath.Join(fullSetupTransitionRoot(home), fullSetupTransitionPlanName)
}

func fullSetupTransitionEvidenceDir(home string) string {
	return filepath.Join(fullSetupTransitionRoot(home), fullSetupTransitionEvidenceName)
}

func fullSetupTransitionRecordPath(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), "state", "full-setup", fullSetupTransitionRecordName)
}

func fullSetupGenerationRoot(home string) string {
	return filepath.Join(filepath.Dir(ReceiptPath(home)), "state", "full-setup", "generations")
}

func fullSetupGenerationDir(home, manifestSHA string) string {
	return filepath.Join(fullSetupGenerationRoot(home), manifestSHA)
}

func readFullSetupTransitionMarker(home string) (*fullSetupTransitionMarker, error) {
	path := fullSetupTransitionPlanPath(home)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return nil, fmt.Errorf("check full setup transition record: %w", err)
	}
	raw, err := readRegular(path, fullSetupTransitionMaxRecordBytes)
	if err != nil {
		return nil, err
	}
	var marker fullSetupTransitionMarker
	if err := json.Unmarshal(raw, &marker); err != nil {
		return nil, fmt.Errorf("decode full setup transition record: %w", err)
	}
	if marker.SchemaVersion != fullSetupTransitionSchemaVersion ||
		(marker.Operation != fullSetupOpUpgrade && marker.Operation != fullSetupOpRollback) ||
		!isHexSHA256(marker.ReviewSHA256) || !isHexSHA256(marker.Retained.ManifestSHA256) ||
		marker.InstallDir == "" || !filepath.IsAbs(marker.InstallDir) ||
		marker.SourceRootFrom == "" || !filepath.IsAbs(marker.SourceRootFrom) ||
		(marker.SourceRootTo != "" && !filepath.IsAbs(marker.SourceRootTo)) {
		return nil, errors.New("invalid full setup transition record")
	}
	return &marker, nil
}

func writeFullSetupTransitionMarker(home string, marker fullSetupTransitionMarker) error {
	if err := checkRuntimePath(filepath.Dir(fullSetupTransitionRoot(home))); err != nil {
		return err
	}
	if err := config.EnsurePrivateDirectory(fullSetupTransitionRoot(home), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(marker, "", "  ")
	if err != nil {
		return err
	}
	return config.WritePrivateFileDurable(fullSetupTransitionPlanPath(home), append(raw, '\n'), 0o600, config.PrivatePathPolicy{})
}

func clearFullSetupTransitionMarker(home string) error {
	root := fullSetupTransitionRoot(home)
	info, err := os.Lstat(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := config.VerifyPrivatePath(root, info, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	allowedTop := map[string]bool{
		fullSetupTransitionPlanName: true, fullSetupTransitionPlanName + ".write.lock": true,
		fullSetupTransitionEvidenceName: true,
	}
	for _, entry := range entries {
		if !allowedTop[entry.Name()] {
			return fmt.Errorf("full setup transition record contains foreign file %q; preserve it", entry.Name())
		}
		path := filepath.Join(root, entry.Name())
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if entry.Name() == fullSetupTransitionEvidenceName {
			if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return errors.New("full setup transition evidence is redirected or not a directory; preserve it")
			}
			continue
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("full setup transition record entry %q is not regular; preserve it", entry.Name())
		}
		if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	evidenceDir := fullSetupTransitionEvidenceDir(home)
	if evidenceInfo, err := os.Lstat(evidenceDir); err == nil {
		if err := config.VerifyPrivatePath(evidenceDir, evidenceInfo, config.PrivatePathPolicy{}); err != nil {
			return err
		}
		nested, err := os.ReadDir(evidenceDir)
		if err != nil {
			return err
		}
		allowedProof := fullSetupTransitionProofAllowedNames()
		for _, entry := range nested {
			if entry.IsDir() || !allowedProof[entry.Name()] {
				return fmt.Errorf("full setup transition evidence contains unknown nested entry %q; preserve it", entry.Name())
			}
			path := filepath.Join(evidenceDir, entry.Name())
			info, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
				return err
			}
		}
		for _, entry := range nested {
			if err := config.RemovePrivateFileDurable(filepath.Join(evidenceDir, entry.Name()), config.PrivatePathPolicy{}); err != nil {
				return err
			}
		}
		remaining, err := os.ReadDir(evidenceDir)
		if err != nil {
			return err
		}
		if len(remaining) != 0 {
			return errors.New("full setup transition evidence still contains unknown entries; preserve it")
		}
		if err := os.Remove(evidenceDir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, name := range []string{fullSetupTransitionPlanName, fullSetupTransitionPlanName + ".write.lock"} {
		path := filepath.Join(root, name)
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := config.RemovePrivateFileDurable(path, config.PrivatePathPolicy{}); err != nil {
			return err
		}
	}
	remaining, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	if len(remaining) != 0 {
		return errors.New("full setup transition directory still contains unknown entries; preserve it")
	}
	if err := os.Remove(root); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func readFullSetupTransitionRecord(home string) (*fullSetupTransitionRecord, error) {
	path := fullSetupTransitionRecordPath(home)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := config.VerifyPrivatePath(path, info, config.PrivatePathPolicy{}); err != nil {
		return nil, fmt.Errorf("check full setup transition history: %w", err)
	}
	raw, err := readRegular(path, fullSetupTransitionMaxRecordBytes)
	if err != nil {
		return nil, err
	}
	var record fullSetupTransitionRecord
	if err := json.Unmarshal(raw, &record); err != nil {
		return nil, fmt.Errorf("decode full setup transition history: %w", err)
	}
	if record.SchemaVersion != fullSetupTransitionSchemaVersion || !isHexSHA256(record.CurrentManifestSHA256) ||
		(record.RetainedManifestSHA256 != "" && !isHexSHA256(record.RetainedManifestSHA256)) {
		return nil, errors.New("invalid full setup transition history record")
	}
	return &record, nil
}

func writeFullSetupTransitionRecord(home string, record fullSetupTransitionRecord) error {
	record.SchemaVersion = fullSetupTransitionSchemaVersion
	path := fullSetupTransitionRecordPath(home)
	if err := checkRuntimePath(filepath.Dir(path)); err != nil {
		return err
	}
	if err := config.EnsurePrivateDirectory(filepath.Dir(path), config.PrivatePathPolicy{}); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	if err := config.WritePrivateFileDurable(path, append(raw, '\n'), 0o600, config.PrivatePathPolicy{}); err != nil {
		return err
	}
	return (Options{Home: home}).recordInstall(cliinstall.InstallEntry{
		Scope: cliinstall.ScopeRuntime, Kind: cliinstall.EntryFile, Path: path, Prefix: filepath.Dir(path),
	})
}
