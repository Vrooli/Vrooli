package windowsprior

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

var (
	ErrUnsupportedHost = errors.New("unsupported host")
	ErrLinked          = errors.New("linked or reparse path")
	ErrHardlink        = errors.New("hardlinked file")
	ErrNotRegular      = errors.New("not a regular file")
	ErrNotDirectory    = errors.New("not a directory")
	ErrTooLarge        = errors.New("bounded size exceeded")
	ErrTooMany         = errors.New("bounded entry count exceeded")
	ErrChanged         = errors.New("file changed during verification")
)

// Host is the read-only observation boundary. Implementations must refuse
// links, reparse points and hardlinks and must never mutate the host.
type Host interface {
	Platform() (string, string)
	ReadFile(path string, max int64) ([]byte, error)
	DigestFile(path string, max int64) (FileDigest, error)
	ScanTree(root string, maxFiles int, maxBytes int64) ([]TreeEntry, error)
	Registration(scope, guid string) ([]RegistryObservation, error)
	SafetyBoundaries() (protected, forbidden []string)
}

type FileDigest struct {
	SHA256 string
	SHA512 string
	Bytes  int64
}

type TreeEntry struct {
	Path   string
	IsDir  bool
	Bytes  int64
	SHA256 string
}

type RegistryObservation struct {
	Hive                            string
	View                            string
	InstallKeyPresent               bool
	UninstallKeyPresent             bool
	InstallLocation                 string
	DesktopFileListPresent          bool
	DesktopFileList                 string
	DesktopRemovalPresent           bool
	DesktopRemoval                  string
	UninstallString                 string
	DisplayVersion                  string
	UninstallInstallLocationPresent bool
	UninstallInstallLocation        string
}

type Runtime struct {
	Host Host
	Now  func() time.Time
}

type Request struct {
	Inventory       string
	InventoryDigest string
	Installer       string
	InstallerDigest string
	Root            string
}

// Outcome is the privacy-safe point-in-time preflight report. It contains no
// absolute host paths, user names, host names or raw file names outside the
// approved app tree. It never claims clean-install proof or mutation.
type Outcome struct {
	SchemaVersion     string    `json:"schema_version"`
	Status            string    `json:"status"`
	ExitCode          int32     `json:"exit_code"`
	Authority         string    `json:"authority"`
	ProofAuthority    bool      `json:"proof_authority"`
	CleanInstallProof bool      `json:"clean_install_proof"`
	InPlaceUpdate     bool      `json:"in_place_update_supported"`
	Mutation          bool      `json:"mutation"`
	ObservedAt        time.Time `json:"observed_at"`
	InventoryDigest   string    `json:"inventory_digest,omitempty"`
	GUID              string    `json:"guid,omitempty"`
	Scope             string    `json:"scope,omitempty"`
	Hive              string    `json:"hive,omitempty"`
	RegistryView      string    `json:"registry_view,omitempty"`
	Version           string    `json:"version,omitempty"`
	InstallerSHA256   string    `json:"installer_sha256,omitempty"`
	InstallerSHA512   string    `json:"installer_sha512,omitempty"`
	UninstallerSHA256 string    `json:"uninstaller_sha256,omitempty"`
	UninstallerBytes  int64     `json:"uninstaller_bytes,omitempty"`
	PayloadFiles      int       `json:"payload_files,omitempty"`
	PayloadBytes      int64     `json:"payload_bytes,omitempty"`
	PayloadReceipt    string    `json:"payload_receipt,omitempty"`
	TreeFiles         int       `json:"tree_files,omitempty"`
	TreeDirectories   int       `json:"tree_directories,omitempty"`
	TreeReceipt       string    `json:"tree_receipt,omitempty"`
	Reasons           []string  `json:"reasons,omitempty"`
}

// Run performs the complete read-only preflight. It never writes files,
// registry values, processes or evidence; every observation is made fresh.
func Run(ctx context.Context, rt Runtime, req Request) Outcome {
	now := time.Now
	if rt.Now != nil {
		now = rt.Now
	}
	out := Outcome{
		SchemaVersion: ReportSchema, Status: "refused", ExitCode: 1, Authority: Authority,
		ProofAuthority: false, CleanInstallProof: false, InPlaceUpdate: false, Mutation: false,
		ObservedAt: now().UTC().Truncate(time.Second),
	}
	refuse := func(reason string) Outcome {
		out.Reasons = append(out.Reasons, reason)
		return out
	}
	if rt.Host == nil {
		return refuse("unsupported_host")
	}
	hostOS, hostArch := rt.Host.Platform()
	if hostOS != "windows" || hostArch != "amd64" {
		return refuse("unsupported_host")
	}
	if err := ctx.Err(); err != nil {
		return refuse("cancelled")
	}

	inventoryPath, err := normalizeWindowsPath(req.Inventory, false)
	if err != nil {
		return refuse("invalid_argument:inventory")
	}
	installerPath, err := normalizeWindowsPath(req.Installer, false)
	if err != nil {
		return refuse("invalid_argument:installer")
	}
	root, err := normalizeWindowsPath(req.Root, false)
	if err != nil {
		return refuse("invalid_argument:root")
	}
	inventoryDigest, ok := parseSHA256Digest(req.InventoryDigest)
	if !ok {
		return refuse("invalid_argument:inventory-digest")
	}
	installerDigest, ok := parseSHA256Digest(req.InstallerDigest)
	if !ok {
		return refuse("invalid_argument:installer-digest")
	}

	raw, err := rt.Host.ReadFile(inventoryPath, MaxInventoryBytes)
	if err != nil {
		return refuse(fileReason(err, "inventory"))
	}
	sum := sha256.Sum256(raw)
	observedInventoryDigest := "sha256:" + hex.EncodeToString(sum[:])
	if observedInventoryDigest != "sha256:"+inventoryDigest {
		return refuse("inventory_digest_mismatch")
	}
	out.InventoryDigest = observedInventoryDigest

	inv, err := DecodeInventory(raw)
	if err != nil {
		return refuse("inventory_invalid")
	}
	hive, switchName, _ := scopeIdentity(inv.Scope)
	normalizedScope := "machine"
	if hive == "HKCU" {
		normalizedScope = "current_user"
	}
	payloadReceipt, payloadBytes, err := inv.PayloadReceipt()
	if err != nil {
		return refuse("inventory_invalid")
	}
	out.GUID = inv.GUID
	out.Scope = normalizedScope
	out.Hive = hive
	out.Version = inv.Version
	out.InstallerSHA256 = "sha256:" + inv.Installer.SHA256
	out.InstallerSHA512 = "sha512:" + inv.Installer.SHA512
	out.UninstallerSHA256 = "sha256:" + inv.Uninstaller.SHA256
	out.UninstallerBytes = inv.Uninstaller.Bytes
	out.PayloadFiles = len(inv.Payload)
	out.PayloadBytes = payloadBytes
	out.PayloadReceipt = payloadReceipt
	if inv.Installer.SHA256 != installerDigest {
		out.Reasons = append(out.Reasons, "installer_digest_not_approved")
	}

	// The inventory and installer must not live inside the tree being verified.
	if pathWithin(root, inventoryPath) {
		out.Reasons = append(out.Reasons, "inventory_inside_root")
	}
	if pathWithin(root, installerPath) {
		out.Reasons = append(out.Reasons, "installer_inside_root")
	}
	if !strings.EqualFold(windowsBase(installerPath), inv.Installer.Name) {
		out.Reasons = append(out.Reasons, "installer_name_mismatch")
	}
	observedInstaller, err := rt.Host.DigestFile(installerPath, MaxInstallerBytes)
	if err != nil {
		out.Reasons = append(out.Reasons, fileReason(err, "installer"))
	} else {
		if observedInstaller.Bytes != inv.Installer.Bytes {
			out.Reasons = append(out.Reasons, "installer_size_mismatch")
		}
		if observedInstaller.SHA256 != inv.Installer.SHA256 || observedInstaller.SHA256 != installerDigest {
			out.Reasons = append(out.Reasons, "installer_sha256_mismatch")
		}
		if observedInstaller.SHA512 != inv.Installer.SHA512 {
			out.Reasons = append(out.Reasons, "installer_sha512_mismatch")
		}
	}

	protected, forbidden := rt.Host.SafetyBoundaries()
	if rootUnsafe(root, protected, forbidden) {
		out.Reasons = append(out.Reasons, "root_unsafe")
	}

	tree, err := rt.Host.ScanTree(root, MaxTreeFiles, MaxTreeBytes)
	if err != nil {
		out.Reasons = append(out.Reasons, treeReason(err))
	} else {
		verifyTree(&out, inv, tree)
	}

	observations, err := rt.Host.Registration(normalizedScope, inv.GUID)
	if err != nil {
		out.Reasons = append(out.Reasons, "registration_unreadable")
	} else {
		verifyRegistration(&out, inv, root, hive, switchName, observations)
	}

	out.Reasons = dedupeReasons(out.Reasons)
	if len(out.Reasons) == 0 {
		out.Status = "passed"
		out.ExitCode = 0
	}
	return out
}

func dedupeReasons(reasons []string) []string {
	if len(reasons) < 2 {
		return reasons
	}
	seen := make(map[string]bool, len(reasons))
	result := make([]string, 0, len(reasons))
	for _, reason := range reasons {
		if seen[reason] {
			continue
		}
		seen[reason] = true
		result = append(result, reason)
	}
	return result
}

func parseSHA256Digest(value string) (string, bool) {
	hexPart, ok := strings.CutPrefix(value, "sha256:")
	if !ok || !validSHA256(hexPart) {
		return "", false
	}
	return hexPart, true
}

func fileReason(err error, prefix string) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return prefix + "_missing"
	case errors.Is(err, ErrLinked):
		return prefix + "_link_or_reparse"
	case errors.Is(err, ErrHardlink):
		return prefix + "_hardlink"
	case errors.Is(err, ErrTooLarge):
		return prefix + "_too_large"
	case errors.Is(err, ErrNotRegular):
		return prefix + "_not_regular"
	case errors.Is(err, ErrChanged):
		return prefix + "_changed"
	default:
		return prefix + "_unreadable"
	}
}

func treeReason(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "root_missing"
	case errors.Is(err, ErrLinked):
		return "tree_link_or_reparse"
	case errors.Is(err, ErrHardlink):
		return "tree_hardlink"
	case errors.Is(err, ErrNotDirectory), errors.Is(err, ErrNotRegular):
		return "root_not_directory"
	case errors.Is(err, ErrTooLarge):
		return "tree_too_large"
	case errors.Is(err, ErrTooMany):
		return "tree_too_many_entries"
	case errors.Is(err, ErrChanged):
		return "tree_changed"
	default:
		return "tree_unreadable"
	}
}

func rootUnsafe(root string, protected, forbidden []string) bool {
	for _, raw := range protected {
		boundary, err := normalizeWindowsPath(raw, true)
		if err != nil {
			continue
		}
		if pathWithin(root, boundary) {
			return true
		}
	}
	for _, raw := range forbidden {
		boundary, err := normalizeWindowsPath(raw, true)
		if err != nil {
			continue
		}
		if pathWithin(boundary, root) {
			return true
		}
	}
	return false
}

type expectedFile struct {
	name        string
	bytes       int64
	sha256      string
	uninstaller bool
}

func verifyTree(out *Outcome, inv Inventory, tree []TreeEntry) {
	expectedFiles := make(map[string]expectedFile, len(inv.Payload)+1)
	expectedDirs := make(map[string]string)
	for name, file := range inv.Payload {
		key := strings.ToLower(name)
		expectedFiles[key] = expectedFile{name: name, bytes: file.Bytes, sha256: file.SHA256}
		addExpectedDirs(expectedDirs, name)
	}
	uninstallerName := inv.UninstallerName()
	uninstallerKey := strings.ToLower(uninstallerName)
	expectedFiles[uninstallerKey] = expectedFile{
		name: uninstallerName, bytes: inv.Uninstaller.Bytes, sha256: inv.Uninstaller.SHA256, uninstaller: true,
	}

	seenFiles := make(map[string]bool)
	seenDirs := make(map[string]bool)
	wrongType := make(map[string]bool)
	seenEntries := make(map[string]bool)
	observedFiles := make([]TreeEntry, 0)
	unexpectedFiles := 0
	unexpectedDirs := 0
	dirCount := 0

	for _, entry := range tree {
		relative := strings.TrimPrefix(strings.ReplaceAll(entry.Path, `\`, "/"), "/")
		if relative == "" || relative == "." || strings.HasPrefix(relative, "../") || strings.Contains(relative, "/../") || strings.HasSuffix(relative, "/..") {
			out.Reasons = append(out.Reasons, "tree_invalid_entry")
			continue
		}
		key := strings.ToLower(relative)
		if seenEntries[key] {
			out.Reasons = append(out.Reasons, "tree_duplicate_entry")
			continue
		}
		seenEntries[key] = true
		if entry.IsDir {
			dirCount++
			if original, ok := expectedDirs[key]; ok {
				_ = original
				seenDirs[key] = true
			} else if _, ok := expectedFiles[key]; ok {
				wrongType[key] = true
				out.Reasons = append(out.Reasons, "wrong_type:"+expectedFiles[key].name)
			} else {
				unexpectedDirs++
			}
			continue
		}
		observedFiles = append(observedFiles, TreeEntry{Path: relative, Bytes: entry.Bytes, SHA256: entry.SHA256})
		if expected, ok := expectedFiles[key]; ok {
			seenFiles[key] = true
			if expected.uninstaller {
				if entry.Bytes != expected.bytes {
					out.Reasons = append(out.Reasons, "uninstaller_size_mismatch")
				}
				if entry.SHA256 != expected.sha256 {
					out.Reasons = append(out.Reasons, "uninstaller_digest_mismatch")
				}
				continue
			}
			if entry.Bytes != expected.bytes || entry.SHA256 != expected.sha256 {
				out.Reasons = append(out.Reasons, "changed_file:"+expected.name)
			}
			continue
		}
		if original, ok := expectedDirs[key]; ok {
			wrongType[key] = true
			out.Reasons = append(out.Reasons, "wrong_type:"+original)
			continue
		}
		unexpectedFiles++
	}

	expectedFileKeys := make([]string, 0, len(expectedFiles))
	for key := range expectedFiles {
		expectedFileKeys = append(expectedFileKeys, key)
	}
	sort.Strings(expectedFileKeys)
	for _, key := range expectedFileKeys {
		if seenFiles[key] || wrongType[key] {
			continue
		}
		expected := expectedFiles[key]
		if expected.uninstaller {
			out.Reasons = append(out.Reasons, "missing_uninstaller")
		} else {
			out.Reasons = append(out.Reasons, "missing_file:"+expected.name)
		}
	}
	expectedDirKeys := make([]string, 0, len(expectedDirs))
	for key := range expectedDirs {
		expectedDirKeys = append(expectedDirKeys, key)
	}
	sort.Strings(expectedDirKeys)
	missingDirs := 0
	for _, key := range expectedDirKeys {
		if !seenDirs[key] && !wrongType[key] {
			missingDirs++
		}
	}
	if missingDirs > 0 {
		out.Reasons = append(out.Reasons, fmt.Sprintf("missing_directory_count:%d", missingDirs))
	}
	if unexpectedFiles > 0 {
		out.Reasons = append(out.Reasons, fmt.Sprintf("unexpected_file_count:%d", unexpectedFiles))
	}
	if unexpectedDirs > 0 {
		out.Reasons = append(out.Reasons, fmt.Sprintf("unexpected_directory_count:%d", unexpectedDirs))
	}

	sort.Slice(observedFiles, func(i, j int) bool { return observedFiles[i].Path < observedFiles[j].Path })
	receipt := sha256.New()
	var total int64
	for _, file := range observedFiles {
		fmt.Fprintf(receipt, "%s\t%d\t%s\n", file.SHA256, file.Bytes, file.Path)
		total += file.Bytes
	}
	_ = total
	out.TreeFiles = len(observedFiles)
	out.TreeDirectories = dirCount
	out.TreeReceipt = "sha256:" + hex.EncodeToString(receipt.Sum(nil))
}

func addExpectedDirs(dirs map[string]string, name string) {
	for dir := path.Dir(name); dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
		dirs[strings.ToLower(dir)] = dir
	}
}

func verifyRegistration(out *Outcome, inv Inventory, root, expectedHive, switchName string, observations []RegistryObservation) {
	expected := make([]RegistryObservation, 0, 1)
	for _, observation := range observations {
		present := observation.InstallKeyPresent || observation.UninstallKeyPresent
		if strings.EqualFold(observation.Hive, expectedHive) && present {
			expected = append(expected, observation)
			continue
		}
		if present {
			out.Reasons = append(out.Reasons, "registration_conflict")
		}
	}
	if len(expected) == 0 {
		out.Reasons = append(out.Reasons, "registration_missing")
		return
	}
	if len(expected) > 1 {
		out.Reasons = append(out.Reasons, "registration_ambiguous")
		return
	}
	observation := expected[0]
	out.Hive = observation.Hive
	out.RegistryView = observation.View
	if !observation.InstallKeyPresent || !observation.UninstallKeyPresent {
		out.Reasons = append(out.Reasons, "registration_incomplete")
	}
	if observation.InstallKeyPresent {
		if !sameWindowsPath(observation.InstallLocation, root) {
			out.Reasons = append(out.Reasons, "registration_root_mismatch")
		}
		if observation.DesktopFileListPresent || observation.DesktopRemovalPresent {
			out.Reasons = append(out.Reasons, "registration_unexpected_ownership_marker")
		}
	}
	if observation.UninstallKeyPresent {
		if !uninstallStringMatches(observation.UninstallString, root, inv.AppExecutable(), switchName) {
			out.Reasons = append(out.Reasons, "registration_uninstall_mismatch")
		}
		if observation.DisplayVersion != inv.Version {
			out.Reasons = append(out.Reasons, "registration_version_mismatch")
		}
		if observation.UninstallInstallLocationPresent && !sameWindowsPath(observation.UninstallInstallLocation, root) {
			out.Reasons = append(out.Reasons, "registration_uninstall_root_mismatch")
		}
	}
}

func uninstallStringMatches(actual, root, appExecutable, switchName string) bool {
	suffix := `" /` + switchName
	if !strings.HasPrefix(actual, `"`) || !strings.HasSuffix(actual, suffix) {
		return false
	}
	inner := actual[1 : len(actual)-len(suffix)]
	expected := windowsJoin(root, "Uninstall "+appExecutable)
	return sameWindowsPath(inner, expected)
}
