package components

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	"react-component-library/internal/libspec"
)

const defaultInitialVersion = "0.1.0"

type SourceStore interface {
	InitializeComponent(ctx context.Context, in InitializeComponentInput) (manifestPath string, sourcePath string, error error)
	CreateVersion(ctx context.Context, c Component, in CreateComponentVersionInput) (sourcePath string, error error)
	UpdateManifest(ctx context.Context, c Component, in UpdateComponentManifestInput) error
	Root() string
}

// ErrMaterializationHashMismatch means the durable file mirror cannot be
// trusted to recreate the requested version. Materialization is all-or-nothing
// in this case: no destination directory is created.
type ErrMaterializationHashMismatch struct {
	LibraryID string
	Version   string
	Path      string
	Expected  string
	Actual    string
}

func (e ErrMaterializationHashMismatch) Error() string {
	return fmt.Sprintf("cannot materialize %s@%s/%s: mirror hash %s does not match content hash %s", e.LibraryID, e.Version, e.Path, e.Expected, e.Actual)
}

var materializeMu sync.Mutex

type sourceManifestFile struct {
	LibraryID          string                 `json:"libraryId"`
	DisplayName        string                 `json:"displayName"`
	Description        string                 `json:"description"`
	Kind               string                 `json:"kind"`
	Tags               []string               `json:"tags"`
	Slot               string                 `json:"slot,omitempty"`
	Category           string                 `json:"category,omitempty"`
	Entry              string                 `json:"entry,omitempty"`
	Latest             string                 `json:"latest"`
	Draft              string                 `json:"draft,omitempty"`
	DeprecatedVersions []string               `json:"deprecatedVersions"`
	EvictedVersions    []string               `json:"evictedVersions,omitempty"`
	DesignStyles       []sourceDesignAffinity `json:"designStyles"`
}

type sourceDesignAffinity struct {
	StyleID  string `json:"styleId"`
	Affinity string `json:"affinity"`
	Reason   string `json:"reason,omitempty"`
}

func (s *FSContentStore) Root() string { return s.root }

// writeAtomic publishes a source artifact through api-core's rooted storage
// seam. The absolute path is accepted only when it is lexically beneath the
// store root, then all parent traversal and the final rename stay anchored to
// the opened root even if an intermediate path is replaced with a symlink.
func (s *FSContentStore) writeAtomic(path string, body []byte, mode os.FileMode) error {
	return writeFileAtomicInRoot(s.root, path, body, mode)
}

func writeFileAtomicInRoot(rootPath, path string, body []byte, mode os.FileMode) error {
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return fmt.Errorf("resolve source root: %w", err)
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(rootPath, path)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve source path: %w", err)
	}
	relative, err := filepath.Rel(rootPath, path)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ErrPathEscape{SourcePath: path, Root: rootPath}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return fmt.Errorf("open source root: %w", err)
	}
	defer root.Close()
	if err := storage.WriteFileAtomicInRoot(root, filepath.ToSlash(relative), body, mode); err != nil {
		return fmt.Errorf("write source artifact %q: %w", relative, err)
	}
	return nil
}

// rootedMutation applies a filesystem mutation through an open, containment-
// enforcing root. The lexical check keeps callers from accidentally selecting
// a sibling path; os.Root then protects every component from symlink escapes.
func rootedMutation(rootPath, path string, mutate func(*os.Root, string) error) error {
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return fmt.Errorf("resolve filesystem root: %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return fmt.Errorf("resolve filesystem path: %w", err)
	}
	relative, err := filepath.Rel(rootPath, path)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return ErrPathEscape{SourcePath: path, Root: rootPath}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return fmt.Errorf("open filesystem root: %w", err)
	}
	defer root.Close()
	return mutate(root, filepath.ToSlash(relative))
}

func ensureDirectoryInRoot(rootPath, path string) error {
	return rootedMutation(rootPath, path, func(root *os.Root, relative string) error { return root.MkdirAll(relative, 0o755) })
}

func renameInRoot(rootPath, source, destination string) error {
	return rootedTwoPathMutation(rootPath, source, destination, func(root *os.Root, sourceRel, destinationRel string) error {
		return root.Rename(sourceRel, destinationRel)
	})
}

func linkInRoot(rootPath, source, destination string) error {
	return rootedTwoPathMutation(rootPath, source, destination, func(root *os.Root, sourceRel, destinationRel string) error {
		return root.Link(sourceRel, destinationRel)
	})
}

func rootedTwoPathMutation(rootPath, source, destination string, mutate func(*os.Root, string, string) error) error {
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return err
	}
	source, err = filepath.Abs(source)
	if err != nil {
		return err
	}
	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	sourceRel, err := filepath.Rel(rootPath, source)
	if err != nil {
		return err
	}
	destinationRel, err := filepath.Rel(rootPath, destination)
	if err != nil {
		return err
	}
	if sourceRel == ".." || strings.HasPrefix(sourceRel, ".."+string(filepath.Separator)) {
		return ErrPathEscape{SourcePath: source, Root: rootPath}
	}
	if destinationRel == ".." || strings.HasPrefix(destinationRel, ".."+string(filepath.Separator)) {
		return ErrPathEscape{SourcePath: destination, Root: rootPath}
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return fmt.Errorf("open filesystem root: %w", err)
	}
	defer root.Close()
	return mutate(root, filepath.ToSlash(sourceRel), filepath.ToSlash(destinationRel))
}

func removeInRoot(rootPath, path string) error {
	return rootedMutation(rootPath, path, func(root *os.Root, relative string) error { return root.Remove(relative) })
}

func removeAllInRoot(rootPath, path string) error {
	return rootedMutation(rootPath, path, func(root *os.Root, relative string) error { return root.RemoveAll(relative) })
}

func createTempFileInRoot(rootPath, directory, prefix string, mode os.FileMode) (*os.File, string, error) {
	rootPath, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, "", err
	}
	directory, err = filepath.Abs(directory)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, "", fmt.Errorf("open filesystem root: %w", err)
	}
	defer root.Close()
	relativeDir, err := filepath.Rel(rootPath, directory)
	if err != nil || relativeDir == ".." || strings.HasPrefix(relativeDir, ".."+string(filepath.Separator)) {
		return nil, "", ErrPathEscape{SourcePath: directory, Root: rootPath}
	}
	for attempt := 0; attempt < 10; attempt++ {
		var token [12]byte
		if _, err := rand.Read(token[:]); err != nil {
			return nil, "", err
		}
		name := filepath.ToSlash(filepath.Join(relativeDir, prefix+hex.EncodeToString(token[:])+".tmp"))
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, "", err
		}
		return file, name, nil
	}
	return nil, "", fmt.Errorf("could not reserve a unique temporary file")
}

// RestoreRetiredSource restores a version directory from the durable cold
// source archive. This is a recovery path for databases whose file mirror was
// lost after the version was evicted; it does not synthesize or alter bytes.
func (s *FSContentStore) RestoreRetiredSource(v ComponentVersion) (bool, error) {
	if s == nil {
		return false, fmt.Errorf("source store is not configured")
	}
	if strings.TrimSpace(v.LibraryID) == "" || strings.TrimSpace(v.Version) == "" {
		return false, fmt.Errorf("library id and version are required to restore retired source")
	}
	if filepath.IsAbs(v.SourcePath) || filepath.Clean(v.SourcePath) != filepath.ToSlash(v.SourcePath) {
		return false, ErrPathEscape{SourcePath: v.SourcePath, Root: s.root}
	}
	key := sha256.Sum256([]byte(v.LibraryID + "@" + v.Version))
	backup := filepath.Join(s.root, ".retired", hex.EncodeToString(key[:]))
	if _, err := os.Stat(backup); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, fmt.Errorf("inspect retired source archive: %w", err)
	}
	destination := filepath.Clean(filepath.Join(s.root, filepath.Dir(v.SourcePath)))
	root := filepath.Clean(s.root) + string(os.PathSeparator)
	if destination != filepath.Clean(s.root) && !strings.HasPrefix(destination, root) {
		return false, ErrPathEscape{SourcePath: v.SourcePath, Root: s.root}
	}
	if _, err := os.Stat(destination); err == nil {
		return false, fmt.Errorf("refusing to restore retired source over existing directory %q", destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("inspect retired source destination: %w", err)
	}
	if err := ensureDirectoryInRoot(s.root, filepath.Dir(destination)); err != nil {
		return false, fmt.Errorf("create retired source destination: %w", err)
	}
	if err := renameInRoot(s.root, backup, destination); err != nil {
		return false, fmt.Errorf("restore retired source: %w", err)
	}
	return true, nil
}

// Materialize restores one version from the database mirror. Validation is
// completed before any destination is touched, then the complete version unit
// is written into a sibling temporary directory and atomically renamed into
// place. The mutex covers same-process concurrent callers; the destination
// existence check makes retries safe after another process wins the race.
func (s *FSContentStore) Materialize(_ context.Context, v ComponentVersion, into string) (MaterializeResult, error) {
	repairWorkingTree := strings.TrimSpace(into) == ""
	if repairWorkingTree {
		into = s.root
	}
	root, err := filepath.Abs(into)
	if err != nil {
		return MaterializeResult{}, err
	}
	if len(v.Files) == 0 {
		return MaterializeResult{}, fmt.Errorf("cannot materialize %s@%s: file mirror is empty", v.LibraryID, v.Version)
	}
	for _, file := range v.Files {
		if filepath.Base(file.Path) != file.Path || file.Path == "." || file.Path == ".." {
			return MaterializeResult{}, ErrPathEscape{SourcePath: file.Path, Root: root}
		}
		actual := digest([]byte(file.Content))
		if actual != file.ContentSHA256 {
			return MaterializeResult{}, ErrMaterializationHashMismatch{LibraryID: v.LibraryID, Version: v.Version, Path: file.Path, Expected: file.ContentSHA256, Actual: actual}
		}
	}
	destination := filepath.Join(root, filepath.FromSlash(filepath.Dir(v.SourcePath)))
	if filepath.IsAbs(v.SourcePath) || destination != root && !strings.HasPrefix(destination, root+string(filepath.Separator)) {
		return MaterializeResult{}, ErrPathEscape{SourcePath: v.SourcePath, Root: root}
	}
	materializeMu.Lock()
	defer materializeMu.Unlock()
	repairExisting := false
	if entries, statErr := os.ReadDir(destination); statErr == nil {
		if len(entries) == 0 {
			repairExisting = true
		}
		if !repairExisting {
			for _, file := range v.Files {
				body, readErr := os.ReadFile(filepath.Join(destination, file.Path))
				if readErr != nil || digest(body) != file.ContentSHA256 {
					repairExisting = true
					break
				}
			}
		}
		if len(entries) != len(v.Files) {
			repairExisting = true
		}
		if !repairExisting {
			return MaterializeResult{Directory: filepath.ToSlash(destination), AlreadyPresent: true}, nil
		}
		if !repairWorkingTree {
			return MaterializeResult{}, fmt.Errorf("existing materialization %q differs from the durable mirror", destination)
		}
	} else if statErr != nil && !os.IsNotExist(statErr) {
		return MaterializeResult{}, fmt.Errorf("inspect materialization destination %q: %w", destination, statErr)
	}
	if err := ensureDirectoryInRoot(root, filepath.Dir(destination)); err != nil {
		return MaterializeResult{}, fmt.Errorf("create materialization parent: %w", err)
	}
	temporary, err := os.MkdirTemp(filepath.Dir(destination), ".vrooli-materialize-")
	if err != nil {
		return MaterializeResult{}, fmt.Errorf("create materialization temporary directory: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = removeAllInRoot(filepath.Dir(destination), temporary)
		}
	}()
	for _, file := range v.Files {
		if err := writeFileAtomicInRoot(temporary, file.Path, []byte(file.Content), 0o600); err != nil {
			return MaterializeResult{}, fmt.Errorf("write materialized file %q: %w", file.Path, err)
		}
	}
	backup := ""
	if repairExisting {
		backupDir, backupErr := os.MkdirTemp(filepath.Dir(destination), ".vrooli-materialize-backup-")
		if backupErr != nil {
			return MaterializeResult{}, fmt.Errorf("reserve materialization backup: %w", backupErr)
		}
		if removeErr := removeInRoot(filepath.Dir(destination), backupDir); removeErr != nil {
			return MaterializeResult{}, fmt.Errorf("prepare materialization backup: %w", removeErr)
		}
		backup = backupDir
		if renameErr := renameInRoot(filepath.Dir(destination), destination, backup); renameErr != nil {
			return MaterializeResult{}, fmt.Errorf("back up divergent materialization: %w", renameErr)
		}
	}
	if err := renameInRoot(filepath.Dir(destination), temporary, destination); err != nil {
		if backup != "" {
			_ = renameInRoot(filepath.Dir(destination), backup, destination)
		}
		if os.IsExist(err) {
			return MaterializeResult{Directory: filepath.ToSlash(destination), AlreadyPresent: true}, nil
		}
		return MaterializeResult{}, fmt.Errorf("commit materialized version %s@%s: %w", v.LibraryID, v.Version, err)
	}
	committed = true
	if backup != "" {
		if err := removeAllInRoot(filepath.Dir(destination), backup); err != nil {
			return MaterializeResult{}, fmt.Errorf("remove repaired materialization backup: %w", err)
		}
	}
	return MaterializeResult{Directory: filepath.ToSlash(destination), FilesWritten: len(v.Files)}, nil
}

func (s *FSContentStore) InitializeComponent(_ context.Context, in InitializeComponentInput) (string, string, error) {
	slug := normalizeSlug(firstNonEmpty(in.Slug, in.DisplayName, in.LibraryID))
	if slug == "" {
		return "", "", ErrInvalidHeader{SourcePath: "component.json", Field: "slug", Reason: "required"}
	}
	libraryID := strings.TrimSpace(in.LibraryID)
	if libraryID == "" {
		libraryID = "react-component-library:" + slug
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		displayName = slug
	}
	version := strings.TrimSpace(in.InitialVersion)
	if version == "" {
		version = defaultInitialVersion
	}
	if err := validateVersionToken(version); err != nil {
		return "", "", err
	}
	if strings.Contains(version, "-") {
		return "", "", ErrInvalidHeader{SourcePath: "component.json", Field: "initialVersion", Reason: "initial component version must be a released semver-like version"}
	}
	files, fileName, err := normalizeVersionFiles(in.InitialFiles, firstNonEmpty(in.FileName, slug+".tsx"), in.InitialSource)
	if err != nil {
		return "", "", err
	}
	latest, draft := version, ""
	if in.DraftOnly {
		version = version + "-draft.1"
		latest, draft = "", version
	} else {
		// A freshly initialized release is subject to the same immutable dependency
		// contract as a release promoted from a draft. Generate the lock before the
		// indexer sees the new version directory; otherwise the global lock gate
		// rejects the asset after its source files have already been written.
		files, err = s.freezeReleaseDependencies(Component{LibraryID: libraryID}, version, files)
		if err != nil {
			return "", "", err
		}
	}
	manifestPath := filepath.ToSlash(filepath.Join("components", slug, "component.json"))
	sourcePath := filepath.ToSlash(filepath.Join("components", slug, "versions", version, fileName))
	manifestAbs, err := s.resolveCreatable(manifestPath)
	if err != nil {
		return "", "", err
	}
	sourceAbs, err := s.resolveCreatable(sourcePath)
	if err != nil {
		return "", "", err
	}
	if _, err := os.Stat(manifestAbs); err == nil {
		return "", "", ErrComponentAlreadyExists{Slug: slug}
	} else if !os.IsNotExist(err) {
		return "", "", fmt.Errorf("stat component manifest %q: %w", manifestPath, err)
	}
	mf := sourceManifestFile{
		LibraryID:          libraryID,
		DisplayName:        displayName,
		Description:        strings.TrimSpace(in.Description),
		Kind:               experienceKindOrDefault(in.Kind),
		Tags:               cleanTags(in.Tags),
		Slot:               strings.TrimSpace(in.Slot),
		Category:           strings.TrimSpace(in.Category),
		Entry:              fileName,
		Latest:             latest,
		Draft:              draft,
		DeprecatedVersions: []string{},
		DesignStyles: []sourceDesignAffinity{{
			StyleID: "vrooli-default", Affinity: "native", Reason: "token-native operational-console baseline",
		}},
	}
	if err := s.writeJSONFile(manifestAbs, mf); err != nil {
		return "", "", err
	}
	if err := ensureDirectoryInRoot(s.root, filepath.Dir(sourceAbs)); err != nil {
		return "", "", fmt.Errorf("create component version dir: %w", err)
	}
	for _, file := range files {
		body := strings.TrimSpace(file.Content)
		if file.IsEntry {
			if body == "" {
				body = defaultComponentSource(libraryID, displayName, mf.Description, version, mf.Tags)
			} else {
				body = ensureHeaderFields(body, libraryID, displayName, mf.Description, version, mf.Tags)
			}
		}
		if isSourceFile(file.Path) {
			body = StampAssetIdentityVersions(body, libraryID, version)
		}
		path := filepath.Join(filepath.Dir(sourceAbs), file.Path)
		if err := s.writeAtomic(path, []byte(body), 0o600); err != nil {
			return "", "", fmt.Errorf("write component source %q: %w", filepath.ToSlash(filepath.Join(filepath.Dir(sourcePath), file.Path)), err)
		}
	}
	if in.ScaffoldExamples {
		if err := s.scaffoldStoryFile(filepath.Dir(sourceAbs), displayName); err != nil {
			return "", "", err
		}
		// Experience contracts belong to the scenario-level authority. Keep the
		// legacy scaffold only for isolated fixture roots that have no canonical
		// experience tree; real library writes must not create a version peer.
		// A draft-only asset is a harvest: it carries the origin's contract when
		// one is supplied and otherwise none, exactly as an ingested draft did.
		if isolatedLibraryRoot(s.root) && !in.DraftOnly {
			if err := scaffoldExperienceContractFile(filepath.Dir(sourceAbs), mf.Kind, libraryID, displayName, version); err != nil {
				return "", "", err
			}
		}
	}
	if in.DraftOnly {
		versionDir := filepath.Dir(sourceAbs)
		if err := s.formatSourceArtifacts(versionDir); err != nil {
			return "", "", err
		}
		if in.ParityReport != nil && isolatedLibraryRoot(s.root) {
			if err := s.writeParityReport(filepath.Join(versionDir, "parity.json"), *in.ParityReport); err != nil {
				return "", "", err
			}
		}
		if strings.TrimSpace(in.ExperienceContract) != "" && isolatedLibraryRoot(s.root) {
			formatted, formatErr := canonicalJSON([]byte(in.ExperienceContract))
			if formatErr != nil {
				return "", "", fmt.Errorf("format experience contract: %w", formatErr)
			}
			if err := s.writeAtomic(filepath.Join(versionDir, "experience-contract.json"), formatted, 0o600); err != nil {
				return "", "", fmt.Errorf("write version experience contract: %w", err)
			}
		}
	}
	return manifestPath, sourcePath, nil
}

func (s *FSContentStore) CreateVersion(_ context.Context, c Component, in CreateComponentVersionInput) (string, error) {
	version := strings.TrimSpace(in.Version)
	if err := validateVersionToken(version); err != nil {
		return "", err
	}
	intent := in.Intent
	if intent == "" {
		if strings.Contains(version, "-") {
			intent = VersionIntentDraft
		} else {
			intent = VersionIntentRelease
		}
	}
	if intent == VersionIntentRelease && strings.Contains(version, "-") {
		return "", ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "version", Reason: "release versions must not be prerelease values"}
	}
	if intent == VersionIntentDraft && !strings.Contains(version, "-") {
		return "", ErrInvalidHeader{SourcePath: c.ManifestPath, Field: "version", Reason: "draft versions must be prerelease values"}
	}
	files, fileName, err := normalizeVersionFiles(in.Files, firstNonEmpty(in.FileName, filepath.Base(c.SourcePath), normalizeSlug(c.DisplayName)+".tsx"), in.Source)
	if err != nil {
		return "", err
	}
	assetRoot := componentAssetRoot(c)
	sourcePath := filepath.ToSlash(filepath.Join(assetRoot, c.Slug, "versions", version, fileName))
	sourceAbs, err := s.resolveCreatable(sourcePath)
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(sourceAbs); err == nil {
		return "", ErrInvalidHeader{SourcePath: sourcePath, Field: "version", Reason: "version source already exists"}
	} else if !os.IsNotExist(err) {
		return "", fmt.Errorf("stat component source %q: %w", sourcePath, err)
	}
	if len(in.Files) == 0 {
		from := firstNonEmpty(in.FromVersion, c.DraftVersion, c.LatestVersion, c.Version)
		fromDir := filepath.Join(s.root, assetRoot, c.Slug, "versions", from)
		if entries, err := os.ReadDir(fromDir); err == nil {
			files = files[:0]
			for _, entry := range entries {
				if entry.IsDir() {
					continue
				}
				// In the real library the scenario-level experience declaration
				// is the only claims authority, so a new version never carries
				// a copy of it. Isolated fixture roots have no such tree and
				// keep their version-local contract.
				if entry.Name() == "experience-contract.json" && !isolatedLibraryRoot(s.root) {
					continue
				}
				if entry.Type()&os.ModeSymlink != 0 {
					return "", fmt.Errorf("copy version artifact %q: symbolic links are not supported", entry.Name())
				}
				raw, err := os.ReadFile(filepath.Join(fromDir, entry.Name()))
				if err != nil {
					return "", fmt.Errorf("read source to copy %q: %w", entry.Name(), err)
				}
				files = append(files, ComponentVersionFile{Path: entry.Name(), Content: string(raw), IsEntry: entry.Name() == fileName})
			}
			if intent == VersionIntentDraft && versionShapeInForce(s.root) {
				files = dropUnshapedFiles(files, c.Slug)
			}
			if len(files) > 0 {
				sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
			}
			if strings.TrimSpace(in.Source) != "" {
				for i := range files {
					if files[i].IsEntry {
						files[i].Content = in.Source
						break
					}
				}
			}
		}
		if len(files) == 0 || !hasEntryFile(files) {
			files, _, err = normalizeVersionFiles(nil, fileName, defaultComponentSource(c.LibraryID, c.DisplayName, c.Description, version, c.Tags))
			if err != nil {
				return "", err
			}
		}
	}
	if intent == VersionIntentDraft && componentAssetRoot(c) == "components" && !hasVersionFile(files, "usage-contract.json") {
		// A component draft must carry a usage contract or publication refuses
		// it. A release that had one has already passed it on; an asset that
		// never had one starts the draft with the minimal contract (identity only,
		// stamped below) rather than failing at publish.
		files = append(files, ComponentVersionFile{Path: "usage-contract.json", Content: "{}\n"})
	}
	if intent == VersionIntentRelease {
		files, err = s.freezeReleaseDependencies(c, version, files)
		if err != nil {
			return "", err
		}
	}
	if err := ensureDirectoryInRoot(s.root, filepath.Dir(sourceAbs)); err != nil {
		return "", fmt.Errorf("create component version dir: %w", err)
	}
	versionDir := filepath.Dir(sourceAbs)
	committed := false
	var restoreLedger func() error
	defer func() {
		if !committed {
			_ = removeAllInRoot(s.root, versionDir)
			if restoreLedger != nil {
				_ = restoreLedger()
			}
		}
	}()
	for _, file := range files {
		body := file.Content
		if isSourceFile(file.Path) {
			// The stylesheet key literal is part of the version's identity,
			// like the header (stylesheet_identity.go).
			body = StampAssetIdentityVersions(body, c.LibraryID, version)
		}
		if file.IsEntry {
			body = strings.TrimSpace(body)
			body = ensureHeaderFields(body, c.LibraryID, c.DisplayName, c.Description, version, c.Tags)
		} else if intent == VersionIntentDraft && file.Path == "dependencies.json" {
			// A draft inherits the current release's artifacts, but its lock is
			// still an owned version artifact. Keep the inherited dependency
			// candidates while rewriting the identity fields so the indexer does
			// not reject the draft as belonging to the source release.
			var lock VersionLock
			if err := json.Unmarshal([]byte(body), &lock); err != nil {
				return "", fmt.Errorf("decode draft dependency lock: %w", err)
			}
			// The inherited entries keep the schema they were written under;
			// relabelling v2 entries as v1 would misdescribe the record.
			if lock.SchemaVersion == 0 {
				lock.SchemaVersion = 2
			}
			lock.LibraryID = c.LibraryID
			lock.Version = version
			lock.ResolvedAt = time.Now().UTC().Format(time.RFC3339)
			formatted, formatErr := json.MarshalIndent(lock, "", "  ")
			if formatErr != nil {
				return "", fmt.Errorf("format draft dependency lock: %w", formatErr)
			}
			body = string(append(formatted, '\n'))
		} else if file.Path == "usage-contract.json" && (intent == VersionIntentDraft || intent == VersionIntentRelease) {
			// A usage contract is version-owned data. Draft-begin stamps the
			// prerelease identity; publication must stamp the immutable release
			// identity too, or the latest-asset gate rejects the published copy.
			var contract map[string]any
			if err := json.Unmarshal([]byte(body), &contract); err != nil {
				return "", fmt.Errorf("decode draft usage contract: %w", err)
			}
			if contract == nil {
				return "", fmt.Errorf("decode draft usage contract: expected a JSON object")
			}
			contract["componentId"] = c.LibraryID
			contract["version"] = version
			formatted, formatErr := json.MarshalIndent(contract, "", "  ")
			if formatErr != nil {
				return "", fmt.Errorf("format draft usage contract: %w", formatErr)
			}
			body = string(append(formatted, '\n'))
		} else if file.Path == "experience-contract.json" {
			// Only isolated fixture roots reach here (see the copy above).
			// Keep the story binding local to the copy being created instead
			// of carrying the source release's path into it.
			body = normalizeExperienceContractStoryRef(body, version)
			if formatted, formatErr := canonicalJSON([]byte(body)); formatErr != nil {
				return "", fmt.Errorf("format experience contract: %w", formatErr)
			} else {
				body = string(formatted)
			}
		}
		path := filepath.Join(filepath.Dir(sourceAbs), file.Path)
		if err := s.writeAtomic(path, []byte(body), 0o600); err != nil {
			return "", fmt.Errorf("write component source %q: %w", filepath.ToSlash(filepath.Join(filepath.Dir(sourcePath), file.Path)), err)
		}
	}
	if err := s.formatSourceArtifacts(versionDir); err != nil {
		return "", err
	}
	if in.ParityReport != nil && isolatedLibraryRoot(s.root) {
		if err := s.writeParityReport(filepath.Join(filepath.Dir(sourceAbs), "parity.json"), *in.ParityReport); err != nil {
			return "", err
		}
	}
	if strings.TrimSpace(in.ExperienceContract) != "" && isolatedLibraryRoot(s.root) {
		contract := []byte(in.ExperienceContract)
		formatted, formatErr := canonicalJSON(contract)
		if formatErr != nil {
			return "", fmt.Errorf("format experience contract: %w", formatErr)
		}
		if err := s.writeAtomic(filepath.Join(filepath.Dir(sourceAbs), "experience-contract.json"), formatted, 0o600); err != nil {
			return "", fmt.Errorf("write version experience contract: %w", err)
		}
	}
	if in.ScaffoldExamples {
		if err := s.scaffoldStoryFile(filepath.Dir(sourceAbs), c.DisplayName); err != nil {
			return "", err
		}
	}
	if intent == VersionIntentRelease {
		restoreHashes, hashErr := s.recordReleasedVersionHashes(versionDir)
		if hashErr != nil {
			return "", hashErr
		}
		restoreProvenance, provenanceErr := s.recordReleaseProvenance(c, version, in.FromVersion)
		if provenanceErr != nil {
			_ = restoreHashes()
			return "", provenanceErr
		}
		restoreLedger = func() error {
			return errors.Join(restoreHashes(), restoreProvenance())
		}
	}
	update := UpdateComponentManifestInput{
		ComponentID:        c.ID,
		DisplayName:        c.DisplayName,
		Description:        c.Description,
		Tags:               c.Tags,
		LatestVersion:      c.LatestVersion,
		DraftVersion:       c.DraftVersion,
		DeprecatedVersions: nil,
	}
	if fileName != filepath.Base(c.SourcePath) {
		update.VersionEntries = map[string]string{version: fileName}
	}
	if intent == VersionIntentDraft {
		update.DraftVersion = version
	} else {
		update.LatestVersion = version
		if in.FromVersion != "" && in.FromVersion == c.DraftVersion {
			update.DraftVersion = ""
		}
	}
	if err := s.UpdateManifest(context.Background(), c, update); err != nil {
		return "", err
	}
	committed = true
	return sourcePath, nil
}

type LibraryPackageSpecifier struct {
	Name             string
	RequestedVersion string
}

// LibraryPackageSpecifiers exposes the package-export matcher to consumers
// that need to reason about imports. Keeping the regexp here prevents token
// sync, retention, and release freezing from drifting into distinct grammars.
func LibraryPackageSpecifiers(source string) []LibraryPackageSpecifier {
	parsed := libspec.ParseAll(source)
	result := make([]LibraryPackageSpecifier, 0, len(parsed))
	seen := map[LibraryPackageSpecifier]bool{}
	for _, parsedSpecifier := range parsed {
		specifier := LibraryPackageSpecifier{Name: parsedSpecifier.Name, RequestedVersion: parsedSpecifier.Selector}
		if !seen[specifier] {
			seen[specifier] = true
			result = append(result, specifier)
		}
	}
	return result
}

// SelectActivePackageVersion applies the same newest-compatible rule as the
// package export map: bare selects newest, a major selects newest in that
// major, and an exact version selects only itself. Callers supply only active,
// materialized releases so drafts and deprecated/evicted versions cannot win.
func SelectActivePackageVersion(versions []string, requested string) (string, bool) {
	var candidates []string
	for _, candidate := range versions {
		if !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(candidate) {
			continue
		}
		if requested == "" || candidate == requested || (!strings.Contains(requested, ".") && strings.HasPrefix(candidate, requested+".")) {
			candidates = append(candidates, candidate)
		}
	}
	if len(candidates) == 0 {
		return "", false
	}
	sort.Slice(candidates, func(i, j int) bool { return compareSemver(candidates[i], candidates[j]) < 0 })
	return candidates[len(candidates)-1], true
}

func (s *FSContentStore) freezeReleaseDependencies(c Component, version string, files []ComponentVersionFile) ([]ComponentVersionFile, error) {
	dependencies := map[string]VersionLockDependency{}
	for i := range files {
		if ext := filepath.Ext(files[i].Path); ext != ".ts" && ext != ".tsx" {
			continue
		}
		var resolveErr error
		files[i].Content = libspec.Rewrite(files[i].Content, func(parsed libspec.Specifier) string {
			if resolveErr != nil {
				return ""
			}
			dependency, err := s.resolveSourceDependency(parsed.Name, parsed.Selector)
			if err != nil {
				resolveErr = fmt.Errorf("freeze %s in %s: %w", libspec.Prefix+parsed.Name, files[i].Path, err)
				return ""
			}
			version := dependency.Pin()
			dependency.Version = version
			dependency.Major = 0
			if parts := strings.Split(version, "."); len(parts) > 0 {
				dependency.Major, _ = strconv.Atoi(parts[0])
			}
			dependency.Observed = version
			dependencies[dependency.LibraryID+"@"+version] = dependency
			// Published source floats within the dependency's major line. The
			// generated lock above remains the exact reproducibility record.
			major := dependency.Major
			if major == 0 {
				major, _ = strconv.Atoi(strings.Split(dependency.Version, ".")[0])
			}
			return libspec.Prefix + parsed.Name + "/" + strconv.Itoa(major)
		})
		if resolveErr != nil {
			return nil, resolveErr
		}
	}
	ordered := make([]VersionLockDependency, 0, len(dependencies))
	for _, dependency := range dependencies {
		// v2 records the imported major and the observed resolution. The
		// exact version field is accepted only as a v1 read compatibility alias
		// and must not be emitted by newly published locks.
		dependency.Version = ""
		ordered = append(ordered, dependency)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].LibraryID == ordered[j].LibraryID {
			return ordered[i].Version < ordered[j].Version
		}
		return ordered[i].LibraryID < ordered[j].LibraryID
	})
	lock, err := json.MarshalIndent(VersionLock{SchemaVersion: 2, LibraryID: c.LibraryID, Version: version, ResolvedAt: time.Now().UTC().Format(time.RFC3339), Dependencies: ordered}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode frozen dependency lock: %w", err)
	}
	lock = append(lock, '\n')
	for i := range files {
		if files[i].Path == "dependencies.json" {
			files[i].Content = string(lock)
			return files, nil
		}
	}
	return append(files, ComponentVersionFile{Path: "dependencies.json", Content: string(lock)}), nil
}

func (s *FSContentStore) resolveSourceDependency(name, requested string) (VersionLockDependency, error) {
	ranks := map[string]int{"foundations": 1, "hooks": 2, "services": 2, "adapters": 2, "primitives": 3, "components": 4, "patterns": 5, "navigation": 5, "page-templates": 6}
	kinds := make([]string, 0, len(ranks))
	for kind := range ranks {
		kinds = append(kinds, kind)
	}
	sort.Strings(kinds)
	type candidateManifest struct {
		kind string
		rank int
		path string
	}
	var matches []candidateManifest
	for _, kind := range kinds {
		manifestPath := filepath.Join(s.root, kind, name, "component.json")
		if _, err := os.Stat(manifestPath); os.IsNotExist(err) {
			continue
		} else if err != nil {
			return VersionLockDependency{}, err
		}
		matches = append(matches, candidateManifest{kind: kind, rank: ranks[kind], path: manifestPath})
	}
	if len(matches) > 1 {
		found := make([]string, len(matches))
		for i := range matches {
			found[i] = matches[i].kind
		}
		return VersionLockDependency{}, fmt.Errorf("ambiguous intra-library asset %s: found in %s", name, strings.Join(found, ", "))
	}
	if len(matches) == 1 {
		match := matches[0]
		kind, rank, manifestPath := match.kind, match.rank, match.path
		raw, err := os.ReadFile(manifestPath)
		if err != nil {
			return VersionLockDependency{}, err
		}
		var manifest struct {
			LibraryID          string   `json:"libraryId"`
			DeprecatedVersions []string `json:"deprecatedVersions"`
			EvictedVersions    []string `json:"evictedVersions"`
		}
		if err := json.Unmarshal(raw, &manifest); err != nil {
			return VersionLockDependency{}, fmt.Errorf("decode %s: %w", manifestPath, err)
		}
		entries, err := os.ReadDir(filepath.Join(s.root, kind, name, "versions"))
		if err != nil {
			return VersionLockDependency{}, err
		}
		unavailable := map[string]bool{}
		for _, value := range append(manifest.DeprecatedVersions, manifest.EvictedVersions...) {
			unavailable[value] = true
		}
		var candidates []string
		for _, entry := range entries {
			candidate := entry.Name()
			if entry.IsDir() && regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(candidate) && !unavailable[candidate] {
				candidates = append(candidates, candidate)
			}
		}
		selected, ok := SelectActivePackageVersion(candidates, requested)
		if !ok {
			return VersionLockDependency{}, fmt.Errorf("%s has no active release matching %q", name, requested)
		}
		return VersionLockDependency{LibraryID: manifest.LibraryID, Version: selected, Rank: rank}, nil
	}
	return VersionLockDependency{}, fmt.Errorf("unknown intra-library asset %s", name)
}

func compareSemver(left, right string) int {
	var l, r [3]int
	_, _ = fmt.Sscanf(left, "%d.%d.%d", &l[0], &l[1], &l[2])
	_, _ = fmt.Sscanf(right, "%d.%d.%d", &r[0], &r[1], &r[2])
	for i := range l {
		if l[i] < r[i] {
			return -1
		}
		if l[i] > r[i] {
			return 1
		}
	}
	return 0
}

func (s *FSContentStore) recordReleasedVersionHashes(versionDir string) (func() error, error) {
	ledgerPath := filepath.Join(s.root, "released-version-hashes.json")
	original, err := os.ReadFile(ledgerPath)
	ledgerExisted := err == nil
	if os.IsNotExist(err) {
		original = []byte("{\n  \"schemaVersion\": 1,\n  \"entries\": []\n}\n")
	} else if err != nil {
		return nil, fmt.Errorf("read released-version hash ledger: %w", err)
	}
	var ledger struct {
		SchemaVersion int `json:"schemaVersion"`
		Entries       []struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		} `json:"entries"`
	}
	if err := json.Unmarshal(original, &ledger); err != nil {
		return nil, fmt.Errorf("decode released-version hash ledger: %w", err)
	}
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		// Every shipped file is a release byte except the tooling-owned
		// dependencies.json and preview.png (see IsAuthoredReleaseFile).
		if entry.IsDir() || !IsAuthoredReleaseFile(entry.Name()) {
			continue
		}
		raw, readErr := os.ReadFile(filepath.Join(versionDir, entry.Name()))
		if readErr != nil {
			return nil, readErr
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(raw))
		relative, relErr := filepath.Rel(s.root, filepath.Join(versionDir, entry.Name()))
		if relErr != nil {
			return nil, relErr
		}
		ledger.Entries = append(ledger.Entries, struct {
			Path   string `json:"path"`
			SHA256 string `json:"sha256"`
		}{Path: filepath.ToSlash(relative), SHA256: digest})
	}
	sort.Slice(ledger.Entries, func(i, j int) bool { return ledger.Entries[i].Path < ledger.Entries[j].Path })
	formatted, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return nil, err
	}
	formatted = append(formatted, '\n')
	if err := s.writeAtomic(ledgerPath, formatted, 0o600); err != nil {
		return nil, err
	}
	return func() error {
		if !ledgerExisted {
			return removeInRoot(s.root, ledgerPath)
		}
		return s.writeAtomic(ledgerPath, original, 0o600)
	}, nil
}

type releaseProvenanceEntry struct {
	LibraryID    string `json:"libraryId"`
	Version      string `json:"version"`
	DraftVersion string `json:"draftVersion,omitempty"`
	PublishedAt  string `json:"publishedAt"`
	Backfilled   bool   `json:"backfilled,omitempty"`
}

// ReleaseProvenance returns the ledger entry of one published release, if the
// ledger holds it.
func (s *FSContentStore) ReleaseProvenance(libraryID, version string) (ReleaseProvenance, bool, error) {
	raw, err := os.ReadFile(filepath.Join(s.root, "release-provenance.json"))
	if os.IsNotExist(err) {
		return ReleaseProvenance{}, false, nil
	}
	if err != nil {
		return ReleaseProvenance{}, false, fmt.Errorf("read release provenance ledger: %w", err)
	}
	var ledger struct {
		Entries []releaseProvenanceEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &ledger); err != nil {
		return ReleaseProvenance{}, false, fmt.Errorf("decode release provenance ledger: %w", err)
	}
	for _, entry := range ledger.Entries {
		if entry.LibraryID != libraryID || entry.Version != version {
			continue
		}
		published, _ := time.Parse(time.RFC3339, entry.PublishedAt)
		return ReleaseProvenance{LibraryID: entry.LibraryID, Version: entry.Version, DraftVersion: entry.DraftVersion, PublishedAt: published, Backfilled: entry.Backfilled}, true, nil
	}
	return ReleaseProvenance{}, false, nil
}

func (s *FSContentStore) recordReleaseProvenance(c Component, version, draftVersion string) (func() error, error) {
	path := filepath.Join(s.root, "release-provenance.json")
	original, err := os.ReadFile(path)
	existed := err == nil
	if os.IsNotExist(err) {
		original = []byte("{\n  \"schemaVersion\": 1,\n  \"entries\": []\n}\n")
	} else if err != nil {
		return nil, fmt.Errorf("read release provenance ledger: %w", err)
	}
	var ledger struct {
		SchemaVersion int                      `json:"schemaVersion"`
		Entries       []releaseProvenanceEntry `json:"entries"`
	}
	if err := json.Unmarshal(original, &ledger); err != nil {
		return nil, fmt.Errorf("decode release provenance ledger: %w", err)
	}
	ledger.Entries = append(ledger.Entries, releaseProvenanceEntry{
		LibraryID: c.LibraryID, Version: version, DraftVersion: draftVersion,
		PublishedAt: time.Now().UTC().Format(time.RFC3339),
	})
	sort.Slice(ledger.Entries, func(i, j int) bool {
		if ledger.Entries[i].LibraryID == ledger.Entries[j].LibraryID {
			return compareSemver(ledger.Entries[i].Version, ledger.Entries[j].Version) < 0
		}
		return ledger.Entries[i].LibraryID < ledger.Entries[j].LibraryID
	})
	formatted, err := json.MarshalIndent(ledger, "", "  ")
	if err != nil {
		return nil, err
	}
	formatted = append(formatted, '\n')
	if err := s.writeAtomic(path, formatted, 0o600); err != nil {
		return nil, err
	}
	return func() error {
		if !existed {
			return removeInRoot(s.root, path)
		}
		return s.writeAtomic(path, original, 0o600)
	}, nil
}

// formatSourceArtifacts delegates source formatting to the canonical Prettier
// configuration already owned by the scenario UI. Test stores and
// packaged installations may not carry node_modules; in those environments
// JSON contracts still receive the API-owned canonical formatter and source
// formatting remains a no-op rather than making storage unusable.
func (s *FSContentStore) formatSourceArtifacts(versionDir string) error {
	prettier := filepath.Join(filepath.Dir(s.root), "ui", "node_modules", ".bin", "prettier")
	if _, err := os.Stat(prettier); err != nil {
		return nil
	}
	var files []string
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		return fmt.Errorf("list version artifacts for formatting: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() || ((filepath.Ext(entry.Name()) != ".ts" && filepath.Ext(entry.Name()) != ".tsx") && entry.Name() != "experience-contract.json") {
			continue
		}
		files = append(files, filepath.Join(versionDir, entry.Name()))
	}
	if len(files) == 0 {
		return nil
	}
	args := append([]string{"--write", "--config", filepath.Join(filepath.Dir(s.root), "ui", ".prettierrc.json")}, files...)
	if output, err := exec.Command(prettier, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("format TypeScript artifacts: %w: %s", err, strings.TrimSpace(string(output)))
	}
	return nil
}

// RollbackVersion restores the prior manifest pointers and removes only the
// exact version directory created by the failed operation.
func (s *FSContentStore) RollbackVersion(ctx context.Context, c Component, version string) error {
	if err := validateVersionToken(version); err != nil {
		return err
	}
	if err := s.UpdateManifest(ctx, c, UpdateComponentManifestInput{
		ComponentID:        c.ID,
		DisplayName:        c.DisplayName,
		Description:        c.Description,
		Tags:               c.Tags,
		LatestVersion:      c.LatestVersion,
		DraftVersion:       c.DraftVersion,
		DeprecatedVersions: nil,
		VersionEntries:     map[string]string{version: ""},
	}); err != nil {
		return fmt.Errorf("restore manifest during version rollback: %w", err)
	}
	relativeGuard := filepath.ToSlash(filepath.Join(componentAssetRoot(c), c.Slug, "versions", version, "rollback.guard"))
	resolvedGuard, err := s.resolveCreatable(relativeGuard)
	if err != nil {
		return err
	}
	versionDir := filepath.Dir(resolvedGuard)
	if err := removeAllInRoot(s.root, versionDir); err != nil {
		return fmt.Errorf("remove rolled-back version directory: %w", err)
	}
	return nil
}

// RemoveVersion deletes an exact, already-superseded version directory. It is
// called only after the replacement release has indexed successfully, so a
// failed publish can still roll back to the original draft directory.
func (s *FSContentStore) RemoveVersion(_ context.Context, c Component, version string) error {
	if err := validateVersionToken(version); err != nil {
		return err
	}
	relativeGuard := filepath.ToSlash(filepath.Join(componentAssetRoot(c), c.Slug, "versions", version, "remove.guard"))
	resolvedGuard, err := s.resolveCreatable(relativeGuard)
	if err != nil {
		return err
	}
	versionDir := filepath.Dir(resolvedGuard)
	if err := removeAllInRoot(s.root, versionDir); err != nil {
		return fmt.Errorf("remove superseded version directory: %w", err)
	}
	if err := s.UpdateManifest(context.Background(), c, UpdateComponentManifestInput{
		ComponentID: c.ID, VersionEntries: map[string]string{version: ""}, PreserveVersionPointers: true,
	}); err != nil {
		return fmt.Errorf("remove superseded version entry mapping: %w", err)
	}
	return nil
}

// componentAssetRoot keeps source authoring aligned with the manifest that
// was indexed. New components still default to components/, while existing
// primitives (and any future renderable root) retain their real location.
func componentAssetRoot(c Component) string {
	manifest := filepath.ToSlash(strings.TrimSpace(c.ManifestPath))
	if manifest != "" {
		root := filepath.ToSlash(filepath.Dir(filepath.Dir(manifest)))
		if root != "." && root != "" {
			return root
		}
	}
	return "components"
}

func (s *FSContentStore) scaffoldStoryFile(versionDir, asset string) error {
	path := filepath.Join(versionDir, "story.json")
	if _, err := os.Stat(path); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("stat story scaffold %q: %w", path, err)
	}
	generated, err := GenerateStoryContract(context.Background(), s.root, versionDir, asset)
	if err != nil {
		return fmt.Errorf("generate story scaffold %q: %w", path, err)
	}
	if err := s.writeAtomic(path, generated, 0o600); err != nil {
		return fmt.Errorf("write story scaffold %q: %w", path, err)
	}
	return nil
}

func (s *FSContentStore) writeParityReport(path string, report IngestParityReport) error {
	raw, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return fmt.Errorf("encode ingest parity report: %w", err)
	}
	if err := s.writeAtomic(path, append(raw, '\n'), 0o600); err != nil {
		return fmt.Errorf("write ingest parity report %q: %w", path, err)
	}
	return nil
}

var experienceStoryRefRe = regexp.MustCompile(`(/versions/)[^/"\s]+(/story\.json)`)

func normalizeExperienceContractStoryRef(body, version string) string {
	version = strings.TrimSpace(version)
	if version == "" || strings.TrimSpace(body) == "" {
		return body
	}
	return experienceStoryRefRe.ReplaceAllString(body, `${1}`+version+`${2}`)
}

func hasVersionFile(files []ComponentVersionFile, path string) bool {
	for _, file := range files {
		if file.Path == path {
			return true
		}
	}
	return false
}

func hasEntryFile(files []ComponentVersionFile) bool {
	for _, file := range files {
		if file.IsEntry {
			return true
		}
	}
	return false
}

func normalizeVersionFiles(files []ComponentVersionFile, fallbackName, fallbackSource string) ([]ComponentVersionFile, string, error) {
	if len(files) == 0 {
		name, err := normalizeSourceFileName(fallbackName)
		if err != nil {
			return nil, "", err
		}
		return []ComponentVersionFile{{Path: name, Content: fallbackSource, IsEntry: true}}, name, nil
	}
	normalized := make([]ComponentVersionFile, 0, len(files))
	seen := map[string]bool{}
	entry := ""
	for _, file := range files {
		path := strings.TrimSpace(file.Path)
		if filepath.Base(path) != path || (!strings.HasSuffix(path, ".ts") && !strings.HasSuffix(path, ".tsx")) {
			return nil, "", ErrInvalidHeader{SourcePath: path, Field: "files", Reason: "files must be .ts or .tsx basenames"}
		}
		if seen[path] {
			return nil, "", ErrInvalidHeader{SourcePath: path, Field: "files", Reason: "duplicate file"}
		}
		seen[path] = true
		if file.IsEntry {
			if entry != "" {
				return nil, "", ErrInvalidHeader{SourcePath: path, Field: "files", Reason: "exactly one entry file is required"}
			}
			if !strings.HasSuffix(path, ".tsx") {
				return nil, "", ErrInvalidHeader{SourcePath: path, Field: "files", Reason: "entry file must be .tsx"}
			}
			entry = path
		}
		normalized = append(normalized, ComponentVersionFile{Path: path, Content: file.Content, IsEntry: file.IsEntry})
	}
	if entry == "" {
		return nil, "", ErrInvalidHeader{SourcePath: "files", Field: "files", Reason: "exactly one entry file is required"}
	}
	return normalized, entry, nil
}

// normalizeSourceFileName preserves the entry extension selected by the
// component kind. Renderable assets use .tsx, while hook assets use .ts.
// CreateVersion can infer that existing entry from the component registry, so
// normalizing every fallback to .tsx would make a valid hook impossible to
// republish.
func normalizeSourceFileName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", ErrInvalidHeader{SourcePath: "component source", Field: "fileName", Reason: "required"}
	}
	if filepath.Base(name) != name || strings.Contains(name, "..") || filepath.IsAbs(name) {
		return "", ErrInvalidHeader{SourcePath: name, Field: "fileName", Reason: "must be a single TS or TSX file name"}
	}
	if !strings.HasSuffix(name, ".ts") && !strings.HasSuffix(name, ".tsx") {
		name += ".tsx"
	}
	return name, nil
}

func (s *FSContentStore) UpdateManifest(_ context.Context, c Component, in UpdateComponentManifestInput) error {
	manifestPath := componentManifestPath(c)
	abs, err := s.resolveCreatable(manifestPath)
	if err != nil {
		return err
	}

	// Read-modify-write on the raw JSON object. UpdateManifest owns only a small
	// set of fields (identity, tags, version pointers); every other key on disk —
	// slot, category, entry, fileSlots, designStyles, and any author-added or
	// future field — is preserved verbatim in its original position. A prior
	// struct round-trip silently dropped unknown fields, so designStyles
	// affinities had to be hand-restored after every version cut (bug c71f56c0).
	manifest, order, err := readManifestObject(manifestPath, abs, true)
	if err != nil {
		return err
	}

	setManifestField(manifest, &order, "libraryId", c.LibraryID)
	if entry := strings.TrimSpace(in.Entry); entry != "" {
		if filepath.Base(entry) != entry || (!strings.HasSuffix(entry, ".ts") && !strings.HasSuffix(entry, ".tsx")) {
			return ErrInvalidHeader{SourcePath: manifestPath, Field: "entry", Reason: "must be a single .ts or .tsx filename"}
		}
		setManifestField(manifest, &order, "entry", entry)
	}
	if in.VersionEntries != nil {
		versionEntries := map[string]string{}
		if raw, ok := manifest["versionEntries"]; ok {
			if err := json.Unmarshal(raw, &versionEntries); err != nil {
				return ErrInvalidHeader{SourcePath: manifestPath, Field: "versionEntries", Reason: "must be an object of version-to-entry mappings"}
			}
			if versionEntries == nil {
				return ErrInvalidHeader{SourcePath: manifestPath, Field: "versionEntries", Reason: "must be an object of version-to-entry mappings"}
			}
		}
		for version, entry := range in.VersionEntries {
			if err := validateVersionToken(version); err != nil {
				return ErrInvalidHeader{SourcePath: manifestPath, Field: "versionEntries", Reason: "invalid version key " + version}
			}
			entry = strings.TrimSpace(entry)
			if entry == "" {
				delete(versionEntries, version)
				continue
			}
			if filepath.Base(entry) != entry || (!strings.HasSuffix(entry, ".ts") && !strings.HasSuffix(entry, ".tsx")) {
				return ErrInvalidHeader{SourcePath: manifestPath, Field: "versionEntries", Reason: "values must be single .ts or .tsx filenames"}
			}
			versionEntries[version] = entry
		}
		setManifestField(manifest, &order, "versionEntries", versionEntries)
	}
	displayName := firstNonEmpty(strings.TrimSpace(in.DisplayName), stringField(manifest, "displayName"), c.DisplayName, c.Slug)
	setManifestField(manifest, &order, "displayName", displayName)
	description := firstNonEmpty(strings.TrimSpace(in.Description), stringField(manifest, "description"), c.Description)
	setManifestField(manifest, &order, "description", description)
	if in.Tags != nil {
		setManifestField(manifest, &order, "tags", cleanTags(in.Tags))
	} else if _, ok := manifest["tags"]; !ok {
		setManifestField(manifest, &order, "tags", cleanTags(c.Tags))
	}
	latest := firstNonEmpty(strings.TrimSpace(in.LatestVersion), stringField(manifest, "latest"), c.LatestVersion)
	// An asset created as a draft has no release until that draft is published.
	if latest == "" && strings.TrimSpace(in.DraftVersion) == "" {
		return ErrInvalidHeader{SourcePath: manifestPath, Field: "latest", Reason: "required unless an initial draft is active"}
	}
	retiredMajors := in.RetiredMajorAliases
	if retiredMajors == nil {
		if raw, ok := manifest["retiredMajorAliases"]; ok {
			if err := json.Unmarshal(raw, &retiredMajors); err != nil {
				return ErrInvalidHeader{SourcePath: manifestPath, Field: "retiredMajorAliases", Reason: "must be an array of major strings"}
			}
		}
	}
	for _, major := range retiredMajors {
		if !regexp.MustCompile(`^(0|[1-9][0-9]*)$`).MatchString(major) || major == strings.Split(latest, ".")[0] {
			return ErrInvalidHeader{SourcePath: manifestPath, Field: "retiredMajorAliases", Reason: "must name canonical non-current major strings"}
		}
	}
	if in.RetiredMajorAliases != nil {
		setManifestField(manifest, &order, "retiredMajorAliases", cleanTags(in.RetiredMajorAliases))
	}
	if !in.PreserveVersionPointers {
		setManifestField(manifest, &order, "latest", latest)
		setManifestField(manifest, &order, "draft", strings.TrimSpace(in.DraftVersion))
	}
	if in.DeprecatedVersions != nil {
		setManifestField(manifest, &order, "deprecatedVersions", cleanTags(in.DeprecatedVersions))
	} else if _, ok := manifest["deprecatedVersions"]; !ok {
		setManifestField(manifest, &order, "deprecatedVersions", []string{})
	}
	// A version cannot simultaneously be present in the authored source tree
	// and declared cold-tier. Repair that interrupted-lifecycle state whenever
	// the governed manifest writer already has the asset open. Materialized
	// bytes are authoritative here: archive removes the directory before it
	// records evictedVersions, so overlap can only be stale metadata.
	if in.ReconcileEvictedVersions {
		setManifestField(manifest, &order, "evictedVersions", cleanTags(in.EvictedVersions))
	}
	if rawEvicted, ok := manifest["evictedVersions"]; ok {
		var evicted []string
		if err := json.Unmarshal(rawEvicted, &evicted); err != nil {
			return ErrInvalidHeader{SourcePath: manifestPath, Field: "evictedVersions", Reason: "must be an array of versions"}
		}
		retained := evicted[:0]
		for _, version := range evicted {
			versionDir := filepath.Join(filepath.Dir(abs), "versions", strings.TrimSpace(version))
			if info, statErr := os.Stat(versionDir); statErr == nil && info.IsDir() {
				continue
			}
			retained = append(retained, version)
		}
		setManifestField(manifest, &order, "evictedVersions", cleanTags(retained))
	}
	if catalogID := strings.TrimSpace(in.CatalogID); catalogID != "" {
		setManifestField(manifest, &order, "catalogId", catalogID)
	}
	if in.ClearCatalogID {
		delete(manifest, "catalogId")
	}
	if in.ReplacedBy != nil {
		setManifestField(manifest, &order, "replacedBy", cleanTags(in.ReplacedBy))
	}
	if in.ClearSupplementalJustification {
		delete(manifest, "x-supplementalJustification")
	}
	if _, ok := manifest["designStyles"]; !ok {
		setManifestField(manifest, &order, "designStyles", []sourceDesignAffinity{{
			StyleID: "vrooli-default", Affinity: "native", Reason: "token-native operational-console baseline",
		}})
	}

	return s.writeManifestObject(abs, manifest, order)
}

// ClearMaterializedEvictedMarker drops version from evictedVersions once its
// folder is back on disk, and leaves every other manifest byte as it was.
// Materialization calls it so a restored release re-enters the package export
// map, which skips listed versions. Other listed versions are left alone even
// when their folders exist: a few releases are kept on disk as recovery source
// while deliberately unexported (VoiceInputButton 4.3.1 pins a ControlBase
// release that no longer exists anywhere).
func (s *FSContentStore) ClearMaterializedEvictedMarker(c Component, version string) error {
	manifestPath := componentManifestPath(c)
	abs, err := s.resolveCreatable(manifestPath)
	if err != nil {
		return err
	}
	if info, statErr := os.Stat(filepath.Join(filepath.Dir(abs), "versions", version)); statErr != nil || !info.IsDir() {
		return nil
	}
	manifest, order, err := readManifestObject(manifestPath, abs, false)
	if err != nil {
		return err
	}
	rawEvicted, ok := manifest["evictedVersions"]
	if !ok {
		return nil
	}
	var evicted []string
	if err := json.Unmarshal(rawEvicted, &evicted); err != nil {
		return ErrInvalidHeader{SourcePath: manifestPath, Field: "evictedVersions", Reason: "must be an array of versions"}
	}
	retained := make([]string, 0, len(evicted))
	for _, listed := range evicted {
		if strings.TrimSpace(listed) != version {
			retained = append(retained, listed)
		}
	}
	if len(retained) == len(evicted) {
		return nil
	}
	setManifestField(manifest, &order, "evictedVersions", cleanTags(retained))
	return s.writeManifestObject(abs, manifest, order)
}

func componentManifestPath(c Component) string {
	if c.ManifestPath != "" {
		return c.ManifestPath
	}
	return filepath.ToSlash(filepath.Join("components", c.Slug, "component.json"))
}

// readManifestObject is the shared read path for manifest mutations. Missing
// files are accepted only when the caller is creating the initial manifest;
// an existing manifest that cannot be read must never be replaced by defaults.
func readManifestObject(sourcePath, absolutePath string, allowMissing bool) (map[string]json.RawMessage, []string, error) {
	raw, err := os.ReadFile(absolutePath)
	if err != nil {
		if !allowMissing || !errors.Is(err, os.ErrNotExist) {
			return nil, nil, fmt.Errorf("read component manifest: %w", err)
		}
		raw = nil
	}
	manifest, order, err := decodeOrderedObject(raw)
	if err != nil {
		return nil, nil, ErrInvalidHeader{SourcePath: sourcePath, Field: "component.json", Reason: fmt.Sprintf("not a JSON object: %v", err)}
	}
	return manifest, order, nil
}

func (s *FSContentStore) writeManifestObject(absolutePath string, manifest map[string]json.RawMessage, order []string) error {
	encoded, err := marshalOrderedObject(manifest, order)
	if err != nil {
		return fmt.Errorf("encode component manifest: %w", err)
	}
	if err := s.writeAtomic(absolutePath, encoded, 0o600); err != nil {
		return fmt.Errorf("write component manifest: %w", err)
	}
	return nil
}

// decodeOrderedObject parses a JSON object into its key→value map plus the key
// order as they appear on disk, so a rewrite can preserve field ordering. Empty
// input yields an empty object, not an error (a fresh manifest is seeded by the
// caller).
func decodeOrderedObject(data []byte) (map[string]json.RawMessage, []string, error) {
	manifest := map[string]json.RawMessage{}
	var order []string
	if len(bytes.TrimSpace(data)) == 0 {
		return manifest, order, nil
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	tok, err := dec.Token()
	if err != nil {
		return nil, nil, err
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, nil, fmt.Errorf("expected a JSON object")
	}
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		key, ok := keyTok.(string)
		if !ok {
			return nil, nil, fmt.Errorf("expected string object key")
		}
		order = append(order, key)
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, nil, err
		}
	}
	return manifest, order, nil
}

// setManifestField writes value into manifest under key, appending key to order
// when it is new so existing fields keep their on-disk position.
func setManifestField(manifest map[string]json.RawMessage, order *[]string, key string, value any) {
	if _, ok := manifest[key]; !ok {
		*order = append(*order, key)
	}
	encoded, _ := json.Marshal(value)
	manifest[key] = encoded
}

// stringField returns the string value stored under key, or "" when the key is
// absent or not a JSON string.
func stringField(manifest map[string]json.RawMessage, key string) string {
	raw, ok := manifest[key]
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}

// marshalOrderedObject re-emits the object in the given key order using the same
// two-space indentation json.MarshalIndent produces, so preserved fields render
// identically to the ones this package writes. Keys present in the map but not in
// order (defensive) are appended deterministically.
func marshalOrderedObject(manifest map[string]json.RawMessage, order []string) ([]byte, error) {
	seen := make(map[string]bool, len(order))
	emitted := make([]string, 0, len(manifest))
	for _, key := range order {
		if seen[key] {
			continue
		}
		if _, ok := manifest[key]; ok {
			seen[key] = true
			emitted = append(emitted, key)
		}
	}
	extra := make([]string, 0)
	for key := range manifest {
		if !seen[key] {
			extra = append(extra, key)
		}
	}
	sort.Strings(extra)
	emitted = append(emitted, extra...)

	var buf bytes.Buffer
	buf.WriteString("{\n")
	for i, key := range emitted {
		keyJSON, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		var value bytes.Buffer
		if err := json.Indent(&value, manifest[key], "  ", "  "); err != nil {
			return nil, err
		}
		buf.WriteString("  ")
		buf.Write(keyJSON)
		buf.WriteString(": ")
		buf.Write(value.Bytes())
		if i < len(emitted)-1 {
			buf.WriteByte(',')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("}\n")
	return buf.Bytes(), nil
}

func (s *FSContentStore) resolveCreatable(sourcePath string) (string, error) {
	if sourcePath == "" || filepath.IsAbs(sourcePath) {
		return "", ErrPathEscape{SourcePath: sourcePath, Root: s.root}
	}
	cleaned := filepath.Clean(sourcePath)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", ErrPathEscape{SourcePath: sourcePath, Root: s.root}
	}
	abs := filepath.Join(s.root, cleaned)
	rel, err := filepath.Rel(s.root, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", ErrPathEscape{SourcePath: sourcePath, Root: s.root}
	}
	return abs, nil
}

func (s *FSContentStore) writeJSONFile(abs string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return fmt.Errorf("encode component manifest: %w", err)
	}
	raw = append(raw, '\n')
	if err := s.writeAtomic(abs, raw, 0o600); err != nil {
		return fmt.Errorf("write component manifest: %w", err)
	}
	return nil
}

var (
	slugInvalidRe  = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
	versionTokenRe = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[A-Za-z0-9.-]+)?$`)
)

func normalizeSlug(raw string) string {
	raw = strings.TrimSpace(raw)
	raw = strings.ReplaceAll(raw, ":", "-")
	raw = slugInvalidRe.ReplaceAllString(raw, "-")
	return strings.Trim(raw, "-_")
}

func validateVersionToken(version string) error {
	if strings.TrimSpace(version) == "" {
		return ErrInvalidHeader{SourcePath: "component source", Field: "version", Reason: "required"}
	}
	if !versionTokenRe.MatchString(version) {
		return ErrInvalidHeader{SourcePath: "component source", Field: "version", Reason: "must be semver-like, e.g. 0.1.0 or 0.2.0-beta.1"}
	}
	return nil
}

func cleanTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, tag := range tags {
		t := strings.TrimSpace(tag)
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func defaultComponentSource(libraryID, displayName, description, version string, tags []string) string {
	return fmt.Sprintf(`/**
 * @libraryId %s
 * @displayName %s
 * @description %s
 * @version %s
 * @tags %s
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import * as React from "react";

export default function %s() {
  return (
    <section className="rcl-component">
      <h1>%s</h1>
    </section>
  );
}
`, libraryID, displayName, description, version, tagsJSON(tags), exportedName(displayName), displayName)
}

func ensureHeaderFields(source, libraryID, displayName, description, version string, tags []string) string {
	deps := metadataHeaderFieldValue(source, "deps")
	// A harvested source can contain both a prior catalog header and its source
	// header. Normalize the whole metadata set to one canonical leading block;
	// otherwise a valid @deps line in the later block is invisible to indexing.
	body := componentMetadataHeaderRe.ReplaceAllStringFunc(source, func(block string) string {
		if strings.Contains(block, "@libraryId") {
			return ""
		}
		return block
	})
	return strings.TrimRight(componentHeader(libraryID, displayName, description, version, tags, deps), "\n") + "\n" + strings.TrimLeft(body, "\n")
}

func componentHeader(libraryID, displayName, description, version string, tags []string, deps string) string {
	depsLine := ""
	if deps = strings.TrimSpace(deps); deps != "" {
		depsLine = " * @deps " + deps + "\n"
	}
	return fmt.Sprintf(`/**
 * @libraryId %s
 * @displayName %s
 * @description %s
 * @version %s
 * @tags %s
%s * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
`, libraryID, displayName, description, version, tagsJSON(tags), depsLine)
}

func headerFieldValue(source, field string) string {
	header, ok := extractHeaderBlock(source)
	if !ok {
		return ""
	}
	re := regexp.MustCompile(`(?m)^\s*\*\s*@` + regexp.QuoteMeta(field) + `\s+(.+?)\s*$`)
	match := re.FindStringSubmatch(header)
	if len(match) != 2 {
		return ""
	}
	return strings.TrimSpace(match[1])
}

var componentMetadataHeaderRe = regexp.MustCompile(`(?s)/\*\*.*?\*/`)

func metadataHeaderFieldValue(source, field string) string {
	for _, block := range componentMetadataHeaderRe.FindAllString(source, -1) {
		if !strings.Contains(block, "@libraryId") {
			continue
		}
		if value := headerFieldValue(block, field); value != "" {
			return value
		}
	}
	return ""
}

func tagsJSON(tags []string) string {
	raw, _ := json.Marshal(cleanTags(tags))
	return string(raw)
}

func exportedName(raw string) string {
	name := slugInvalidRe.ReplaceAllString(strings.TrimSpace(raw), " ")
	parts := strings.Fields(name)
	if len(parts) == 0 {
		return "Component"
	}
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(strings.ToUpper(p[:1]))
		if len(p) > 1 {
			b.WriteString(p[1:])
		}
	}
	return b.String()
}

// ArchiveComponentSource withdraws a complete authored asset without changing
// released bytes. The service must validate consumers before invoking it.
func (s *FSContentStore) ArchiveComponentSource(c Component) (string, error) {
	parts := strings.Split(c.ManifestPath, "/")
	if filepath.ToSlash(filepath.Clean(c.ManifestPath)) != c.ManifestPath || strings.Contains(c.ManifestPath, "\\") || len(parts) != 3 || parts[2] != "component.json" || strings.HasPrefix(parts[0], ".") || parts[1] == "" || strings.TrimSpace(c.LibraryID) == "" {
		return "", ErrPathEscape{SourcePath: c.ManifestPath, Root: s.root}
	}
	manifestPath, err := s.resolveCreatable(c.ManifestPath)
	if err != nil {
		return "", err
	}
	// Renaming through a symlinked kind or archive parent could move external
	// data; an asset or manifest symlink would not be a self-contained archive.
	for _, path := range []string{filepath.Join(s.root, parts[0]), filepath.Dir(manifestPath), manifestPath, filepath.Join(s.root, ".retired")} {
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && path == filepath.Join(s.root, ".retired") {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("asset archive refuses symlink path: %s", path)
		}
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return "", err
	}
	var manifest struct {
		LibraryID string `json:"libraryId"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return "", err
	}
	if manifest.LibraryID != c.LibraryID {
		return "", fmt.Errorf("archive identity mismatch: expected %s, found %s", c.LibraryID, manifest.LibraryID)
	}
	key := sha256.Sum256([]byte("asset:" + c.LibraryID))
	archive := filepath.Join(s.root, ".retired", "asset-"+hex.EncodeToString(key[:]))
	if _, err := os.Lstat(archive); err == nil {
		return "", fmt.Errorf("asset archive already exists: %s", archive)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := ensureDirectoryInRoot(s.root, filepath.Dir(archive)); err != nil {
		return "", err
	}
	if err := renameInRoot(s.root, filepath.Dir(manifestPath), archive); err != nil {
		return "", err
	}
	return archive, nil
}

// PersistComponentRetirementSnapshot publishes complete registry evidence before
// any active source is moved. An existing different snapshot is never replaced.
func (s *FSContentStore) PersistComponentRetirementSnapshot(snapshot componentRetirementSnapshot) (publishedPath string, returnErr error) {
	if strings.TrimSpace(snapshot.Component.LibraryID) == "" {
		return "", fmt.Errorf("retirement snapshot requires a library identity")
	}
	data, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		return "", err
	}
	data = append(data, '\n')
	dir := filepath.Join(s.root, ".retired")
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("retirement snapshot refuses symlink archive parent")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := ensureDirectoryInRoot(s.root, dir); err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte("asset:" + snapshot.Component.LibraryID))
	target := filepath.Join(dir, "asset-"+hex.EncodeToString(key[:])+".snapshot.json")
	tmp, tmpRelative, err := createTempFileInRoot(s.root, dir, ".snapshot-", 0o600)
	if err != nil {
		return "", err
	}
	tmpPath := filepath.Join(s.root, filepath.FromSlash(tmpRelative))
	defer func() {
		if cleanupErr := removeInRoot(s.root, tmpPath); cleanupErr != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("remove temporary retirement snapshot: %w", cleanupErr))
			publishedPath = ""
		}
	}()
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		return "", err
	}
	if err = tmp.Close(); err != nil {
		return "", err
	}
	if err = linkInRoot(s.root, tmpPath, target); err != nil {
		if errors.Is(err, os.ErrExist) {
			info, statErr := os.Lstat(target)
			if statErr != nil || !info.Mode().IsRegular() {
				return "", fmt.Errorf("existing retirement snapshot is not a regular file: %s", target)
			}
			existing, readErr := os.ReadFile(target)
			if readErr != nil {
				return "", readErr
			}
			if bytes.Equal(existing, data) {
				return target, nil
			}
		}
		return "", fmt.Errorf("publish retirement snapshot: %w", err)
	}
	parent, err := os.Open(dir)
	if err != nil {
		return "", err
	}
	err = parent.Sync()
	parent.Close()
	if err != nil {
		return "", err
	}
	written, err := os.ReadFile(target)
	if err != nil {
		return "", err
	}
	if !bytes.Equal(written, data) {
		return "", fmt.Errorf("retirement snapshot verification failed")
	}
	return target, nil
}
