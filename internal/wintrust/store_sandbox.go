package wintrust

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// StoreSandboxObservationSchema is the fixed serialization contract emitted by
// the native Store package inspection helper. The helper is a fixed,
// noninteractive System32 PowerShell process; this parser rejects every field
// or shape it does not explicitly own.
const StoreSandboxObservationSchema = "vrooli-windows-store-sandbox/v1"

// StorePackageIdentity is the public Microsoft package identity accepted for
// the Windows Sandbox Store CLI. The OS Package object is the identity source;
// package XML is never used to establish identity.
type StorePackageIdentity struct {
	Name        string
	FamilyName  string
	Publisher   string
	PublisherID string
}

// WindowsSandboxStoreIdentity is the exact public identity confirmed by the
// Windows owner report (ACK 10). Do not pin a specific package version or file
// hash in source for all users.
var WindowsSandboxStoreIdentity = StorePackageIdentity{
	Name:        "MicrosoftWindows.WindowsSandbox",
	FamilyName:  "MicrosoftWindows.WindowsSandbox_cw5n1h2txyewy",
	Publisher:   "CN=Microsoft Windows, O=Microsoft Corporation, L=Redmond, S=Washington, C=US",
	PublisherID: "cw5n1h2txyewy",
}

const (
	storeBlockMapSHA256HashMethod = "http://www.w3.org/2001/04/xmlenc#sha256"
	storeSandboxBlockSize         = int64(65536)
	maxStoreSandboxFileSize       = int64(256 << 20)
	maxStoreSandboxBlocks         = 4096
)

type StoreSandboxBlock struct {
	Hash       string `json:"hash"`
	StoredSize int64  `json:"size"` // Optional compressed byte count, zero when absent.
}

type StoreSandboxPackage struct {
	IDName                  string              `json:"id_name"`
	IDFamilyName            string              `json:"id_family_name"`
	IDFullName              string              `json:"id_full_name"`
	IDPublisher             string              `json:"id_publisher"`
	IDPublisherID           string              `json:"id_publisher_id"`
	Version                 string              `json:"version"`
	SignatureKind           string              `json:"signature_kind"`
	SignatureKindID         int                 `json:"signature_kind_id"`
	StatusOK                bool                `json:"status_ok"`
	IsDevelopmentMode       bool                `json:"is_development_mode"`
	InstalledLocation       string              `json:"installed_location"`
	ContentIntegrityChecked bool                `json:"content_integrity_checked"`
	ContentIntegrity        bool                `json:"content_integrity"`
	ContentMetadataRead     bool                `json:"content_metadata_read"`
	BlockMapMember          bool                `json:"block_map_member"`
	BlockMapHashMethod      string              `json:"block_map_hash_method"`
	BlockMapSize            int64               `json:"block_map_size"`
	BlockMapBlocks          []StoreSandboxBlock `json:"block_map_blocks"`
	ManifestExecutable      bool                `json:"manifest_executable"`
	ManifestAlias           bool                `json:"manifest_alias"`
}

type StoreSandboxObservation struct {
	Schema   string                `json:"schema"`
	OK       bool                  `json:"ok"`
	Failure  string                `json:"failure"`
	Packages []StoreSandboxPackage `json:"packages"`
}

// ParseStoreSandboxObservation parses the helper serialization strictly. An
// unknown field, trailing value, or wrong schema is an error; callers must not
// discard partial or malformed output.
func ParseStoreSandboxObservation(data []byte) (StoreSandboxObservation, error) {
	var observation StoreSandboxObservation
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&observation); err != nil {
		return StoreSandboxObservation{}, fmt.Errorf("decode Store package observation: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return StoreSandboxObservation{}, errors.New("Store package observation has trailing data")
		}
		return StoreSandboxObservation{}, fmt.Errorf("decode Store package observation trailing data: %w", err)
	}
	if observation.Schema != StoreSandboxObservationSchema {
		return StoreSandboxObservation{}, errors.New("Store package observation schema is not recognized")
	}
	if !observation.OK {
		switch observation.Failure {
		case "assembly", "identity", "async-binding", "package-query", "package-status", "block-map", "manifest", "metadata", "serialization":
			return StoreSandboxObservation{}, fmt.Errorf("Microsoft Store inspection stopped at %s", observation.Failure)
		default:
			return StoreSandboxObservation{}, errors.New("Store package inspection failed without a recognized stage")
		}
	}
	if observation.Failure != "" {
		return StoreSandboxObservation{}, errors.New("Store package inspection returned a failure marker with success")
	}
	return observation, nil
}

// EvaluateStoreSandboxObservation validates that the single package returned
// for the current user is the exact Microsoft Store Windows Sandbox package,
// healthy and non-development, content-integrity verified, installed directly
// under the protected WindowsApps root, and owns the exact candidate file as
// a signed block-map member with supported SHA256 blocks (and, when declared,
// a manifest executable/alias). Callers must still verify the actual locked
// handle bytes against the validated block map.
func EvaluateStoreSandboxObservation(observation StoreSandboxObservation, candidatePath, protectedRoot string, expected StorePackageIdentity) error {
	if observation.Schema != StoreSandboxObservationSchema || !observation.OK || observation.Failure != "" {
		return errors.New("Store package observation is not a successful recognized result")
	}
	if expected.Name == "" || expected.FamilyName == "" || expected.Publisher == "" || expected.PublisherID == "" {
		return errors.New("Store package expected identity is incomplete")
	}
	if len(observation.Packages) != 1 {
		if len(observation.Packages) == 0 {
			return errors.New("no matching Microsoft Store Windows Sandbox package is installed for the current user")
		}
		return errors.New("multiple matching Microsoft Store Windows Sandbox packages are installed for the current user")
	}
	candidate, err := canonicalWindowsPath(candidatePath)
	if err != nil {
		return fmt.Errorf("candidate Windows Sandbox path is not canonical: %w", err)
	}
	root, err := canonicalWindowsPath(protectedRoot)
	if err != nil {
		return fmt.Errorf("protected packaged-app root is not canonical: %w", err)
	}
	pkg := observation.Packages[0]
	if pkg.IDName != expected.Name || pkg.IDFamilyName != expected.FamilyName ||
		pkg.IDPublisher != expected.Publisher || pkg.IDPublisherID != expected.PublisherID {
		return errors.New("installed package public identity does not match Microsoft Windows Sandbox")
	}
	if err := validateStorePackageVersionAndFullName(pkg, expected); err != nil {
		return err
	}
	if pkg.SignatureKind != "Store" || pkg.SignatureKindID != 3 {
		return errors.New("Windows validated package signature kind is not Store")
	}
	if !pkg.StatusOK {
		return errors.New("Windows package status is not healthy")
	}
	if pkg.IsDevelopmentMode {
		return errors.New("development-mode packages are not accepted")
	}
	if !pkg.ContentIntegrityChecked || !pkg.ContentIntegrity {
		return errors.New("Windows package content integrity was not verified")
	}
	if !pkg.ContentMetadataRead || !pkg.BlockMapMember || (!pkg.ManifestExecutable && !pkg.ManifestAlias) {
		return errors.New("candidate executable is not a validated package block-map member and declared manifest executable or alias")
	}
	if pkg.BlockMapHashMethod != storeBlockMapSHA256HashMethod {
		return errors.New("package block map uses an unsupported digest method")
	}
	if _, err := storeSandboxBlockSizes(pkg.BlockMapSize, pkg.BlockMapBlocks); err != nil {
		return err
	}
	installed, err := canonicalWindowsPath(pkg.InstalledLocation)
	if err != nil {
		return fmt.Errorf("package installed location is not canonical: %w", err)
	}
	parent := windowsParent(installed)
	if parent == "" || !strings.EqualFold(parent, root) {
		return errors.New("package installed location is not directly under the protected WindowsApps root")
	}
	if !strings.EqualFold(windowsBase(candidate), "wsb.exe") {
		return errors.New("candidate path is not wsb.exe")
	}
	if !strings.EqualFold(candidate, installed+`\wsb.exe`) {
		return errors.New("candidate path is not the exact executable owned by the verified package")
	}
	return nil
}

func validateStorePackageVersionAndFullName(pkg StoreSandboxPackage, expected StorePackageIdentity) error {
	if pkg.Version == "" || len(pkg.Version) > 64 {
		return errors.New("installed package version is empty or not canonical")
	}
	parts := strings.Split(pkg.Version, ".")
	if len(parts) != 4 {
		return errors.New("installed package version is not dotted four-part numeric")
	}
	for _, part := range parts {
		if part == "" || len(part) > 5 {
			return errors.New("installed package version component is not bounded")
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return errors.New("installed package version component is not numeric")
			}
		}
		value, err := strconv.Atoi(part)
		if err != nil || value < 0 || value > 65535 {
			return errors.New("installed package version component is out of range")
		}
	}
	if len(pkg.IDFullName) == 0 || len(pkg.IDFullName) > 512 {
		return errors.New("installed package full name is empty or not bounded")
	}
	prefix := expected.Name + "_" + pkg.Version + "_"
	suffix := "__" + expected.PublisherID
	if !strings.HasPrefix(pkg.IDFullName, prefix) || !strings.HasSuffix(pkg.IDFullName, suffix) ||
		len(pkg.IDFullName) <= len(prefix)+len(suffix) {
		return errors.New("installed package full name does not match confirmed identity and version")
	}
	architecture := pkg.IDFullName[len(prefix) : len(pkg.IDFullName)-len(suffix)]
	if architecture == "" || strings.ContainsAny(architecture, `_\/`) {
		return errors.New("installed package full name has an invalid architecture segment")
	}
	return nil
}

func storeSandboxBlockSizes(size int64, blocks []StoreSandboxBlock) ([]int64, error) {
	if size <= 0 || size > maxStoreSandboxFileSize {
		return nil, errors.New("package block map file size is missing or out of bounds")
	}
	if len(blocks) == 0 || len(blocks) > maxStoreSandboxBlocks {
		return nil, errors.New("package block map block count is missing or out of bounds")
	}
	// AppxBlockMap hashes the uncompressed file in fixed 64 KiB chunks.
	// Block/@Size describes the package's compressed storage. It cannot
	// determine offsets or lengths in the installed executable.
	if int64(len(blocks)) != (size+storeSandboxBlockSize-1)/storeSandboxBlockSize {
		return nil, errors.New("package block count does not cover the file exactly")
	}
	sizes := make([]int64, 0, len(blocks))
	remaining := size
	for _, block := range blocks {
		if block.StoredSize < 0 || block.StoredSize > 1<<32-1 {
			return nil, errors.New("invalid stored package block size")
		}
		expected := min(remaining, storeSandboxBlockSize)
		if len(block.Hash) != 44 {
			return nil, errors.New("package block map SHA256 hash is not canonical base64")
		}
		decoded, err := base64.StdEncoding.Strict().DecodeString(block.Hash)
		if err != nil || len(decoded) != sha256.Size {
			return nil, errors.New("package block map SHA256 hash is malformed")
		}
		remaining -= expected
		sizes = append(sizes, expected)
	}
	return sizes, nil
}

func verifyStoreSandboxBlockMapContent(ctx context.Context, pkg StoreSandboxPackage, read func(offset int64, buf []byte) error) error {
	sizes, err := storeSandboxBlockSizes(pkg.BlockMapSize, pkg.BlockMapBlocks)
	if err != nil {
		return err
	}
	offset := int64(0)
	for index, size := range sizes {
		if err := ctx.Err(); err != nil {
			return err
		}
		buffer := make([]byte, size)
		if err := read(offset, buffer); err != nil {
			return fmt.Errorf("read candidate block %d: %w", index, err)
		}
		expected, err := base64.StdEncoding.Strict().DecodeString(pkg.BlockMapBlocks[index].Hash)
		if err != nil || len(expected) != sha256.Size {
			return errors.New("package block map SHA256 hash is malformed")
		}
		actual := sha256.Sum256(buffer)
		if !bytes.Equal(actual[:], expected) {
			return fmt.Errorf("candidate file block %d SHA256 does not match the validated package block map", index)
		}
		offset += size
	}
	return nil
}

func canonicalWindowsPath(path string) (string, error) {
	if path == "" || len(path) > 32767 {
		return "", errors.New("path is empty or too long")
	}
	if strings.ContainsRune(path, 0) || strings.Contains(path, "/") {
		return "", errors.New("path contains a forbidden separator or terminator")
	}
	if len(path) < 4 || !isASCIIAlpha(path[0]) || path[1] != ':' || path[2] != '\\' || strings.HasSuffix(path, `\`) {
		return "", errors.New("path must be an absolute drive path without a trailing separator")
	}
	for _, part := range strings.Split(path[3:], `\`) {
		if part == "" || part == "." || part == ".." {
			return "", errors.New("path contains an empty or relative component")
		}
		if strings.ContainsAny(part, `<>:"|?*`) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return "", errors.New("path contains a noncanonical component")
		}
	}
	return path, nil
}

func windowsParent(path string) string {
	index := strings.LastIndex(path, `\`)
	if index <= 2 {
		return ""
	}
	return path[:index]
}

func windowsBase(path string) string {
	index := strings.LastIndex(path, `\`)
	if index < 0 {
		return path
	}
	return path[index+1:]
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

type sandboxOrigin int

const (
	unknownOrigin sandboxOrigin = iota
	systemOrigin
	storeOrigin
)

// Validate the input before touching the filesystem. Prove the physical
// location separately using the locked handle. Traversing ancestors with
// EvalSymlinks can require broader access than opening the package itself.
func sandboxOriginAt(path, system, apps string) (sandboxOrigin, error) {
	if _, err := canonicalWindowsPath(path); err != nil {
		return unknownOrigin, fmt.Errorf("Windows Sandbox location: %w", err)
	}
	if !strings.EqualFold(windowsBase(path), "wsb.exe") {
		return unknownOrigin, errors.New("Windows Sandbox location: expected the wsb.exe launcher")
	}
	parent := windowsParent(path)
	if system != "" && strings.EqualFold(parent, system) {
		return systemOrigin, nil
	}
	if apps != "" && strings.EqualFold(windowsParent(parent), apps) {
		return storeOrigin, nil
	}
	return unknownOrigin, errors.New("Windows Sandbox location: expected System32 or a directly installed WindowsApps package")
}
