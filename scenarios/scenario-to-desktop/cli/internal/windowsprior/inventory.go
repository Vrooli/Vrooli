// Package windowsprior validates an older, pre-desktop-files.v1 Windows
// installation against an independently approved inventory and registered
// identity. It is strictly read-only: it never runs an installer, uninstaller,
// shell, recorder, elevation prompt or registry mutation.
package windowsprior

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/vrooli/api-core/windowsevidence"
)

const (
	// ReportSchema identifies the privacy-safe preflight report.
	ReportSchema = "windows-prior-preflight/v1"
	// Authority states that this is a read-only observation, not proof of a
	// clean install, removal, release or update.
	Authority = "read_only_prior_preflight"

	MaxInventoryBytes int64 = 4 << 20
	MaxInstallerBytes int64 = 8 << 30
	MaxTreeBytes      int64 = 8 << 30
	MaxTreeFiles            = 100000
	MaxTreeDepth            = 64
)

// Inventory is the exact private .6 prior-installation schema. It deliberately
// has no schema_version field: the approved digest binds these exact bytes.
type Inventory struct {
	GUID         string                 `json:"guid"`
	Installer    Installer              `json:"installer"`
	Payload      map[string]PayloadFile `json:"payload"`
	PayloadBytes int64                  `json:"payload_bytes"`
	Scope        string                 `json:"scope"`
	Uninstaller  Uninstaller            `json:"uninstaller"`
	Version      string                 `json:"version"`
}

type Installer struct {
	Architecture         string `json:"architecture"`
	Bytes                int64  `json:"bytes"`
	CertificateTableSize int64  `json:"certificate_table_size"`
	Name                 string `json:"name"`
	SHA256               string `json:"sha256"`
	SHA512               string `json:"sha512"`
}

type Uninstaller struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type PayloadFile struct {
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// DecodeInventory strictly decodes the exact approved inventory bytes. Unknown,
// duplicate, case-ambiguous and trailing fields are refused by the shared
// strict JSON owner.
func DecodeInventory(raw []byte) (Inventory, error) {
	var inventory Inventory
	if err := windowsevidence.DecodeStrictJSONLimit(raw, int(MaxInventoryBytes), &inventory); err != nil {
		return Inventory{}, fmt.Errorf("decode prior inventory: %w", err)
	}
	if err := ValidateInventory(inventory); err != nil {
		return Inventory{}, err
	}
	return inventory, nil
}

// ValidateInventory checks every static field before any host observation is
// trusted. It never fills defaults from the host or a user profile.
func ValidateInventory(inv Inventory) error {
	if !validGUID(inv.GUID) {
		return errors.New("guid must be one canonical lowercase UUID")
	}
	if strings.Trim(inv.GUID, "0-") == "" {
		return errors.New("guid must not be the nil UUID")
	}
	if _, _, err := scopeIdentity(inv.Scope); err != nil {
		return err
	}
	if !validVersion(inv.Version) {
		return errors.New("version must be a safe non-empty label")
	}
	if err := validateInstaller(inv.Installer); err != nil {
		return err
	}
	if err := validateUninstaller(inv.Uninstaller, inv.Installer); err != nil {
		return err
	}
	if len(inv.Payload) == 0 || len(inv.Payload) > MaxTreeFiles {
		return errors.New("payload must contain a bounded non-empty file set")
	}
	seen := make(map[string]bool, len(inv.Payload))
	var total int64
	for name, file := range inv.Payload {
		if !validPayloadName(name) {
			return errors.New("payload contains an invalid or ambiguous relative name")
		}
		key := strings.ToLower(name)
		if seen[key] {
			return errors.New("payload contains case-ambiguous duplicate names")
		}
		seen[key] = true
		if file.Bytes < 0 || file.Bytes > MaxTreeBytes-total {
			return errors.New("payload file size is invalid or exceeds the bound")
		}
		if !validSHA256(file.SHA256) {
			return errors.New("payload file sha256 must be 64 lowercase hex characters")
		}
		total += file.Bytes
	}
	if total <= 0 || inv.PayloadBytes != total {
		return errors.New("payload_bytes must equal the sum of payload file sizes")
	}
	rootExecutables := make([]string, 0, 1)
	for name := range inv.Payload {
		if !strings.Contains(name, "/") && strings.EqualFold(path.Ext(name), ".exe") {
			rootExecutables = append(rootExecutables, name)
		}
	}
	if len(rootExecutables) != 1 {
		return errors.New("payload must contain exactly one root-level .exe application")
	}
	uninstallerName := "Uninstall " + rootExecutables[0]
	if !validPayloadName(uninstallerName) || strings.Contains(uninstallerName, "/") {
		return errors.New("derived uninstaller name is invalid")
	}
	if seen[strings.ToLower(uninstallerName)] {
		return errors.New("payload must not contain the separately verified uninstaller")
	}
	if inv.Uninstaller.Bytes <= 0 || inv.Uninstaller.Bytes > MaxInstallerBytes {
		return errors.New("uninstaller size is invalid")
	}
	if inv.Uninstaller.SHA256 == inv.Installer.SHA256 {
		return errors.New("uninstaller and installer must have distinct digests")
	}
	return nil
}

// AppExecutable returns the unique root-level application executable derived
// from the approved payload, never from a hardcoded product name.
func (inv Inventory) AppExecutable() string {
	for name := range inv.Payload {
		if !strings.Contains(name, "/") && strings.EqualFold(path.Ext(name), ".exe") {
			return name
		}
	}
	return ""
}

// UninstallerName returns the NSIS uninstaller filename derived from the
// approved application executable.
func (inv Inventory) UninstallerName() string {
	return "Uninstall " + inv.AppExecutable()
}

// PayloadReceipt computes the canonical receipt shared with the Windows
// installer payload contract: sorted exact UTF-8 names, raw lowercase sha256,
// tab, decimal bytes, tab, name and LF. It is report metadata only; the
// inventory schema itself carries no payload digest field.
func (inv Inventory) PayloadReceipt() (string, int64, error) {
	return payloadReceipt(inv.Payload)
}

func payloadReceipt(files map[string]PayloadFile) (string, int64, error) {
	var total int64
	h := sha256.New()
	seen := make(map[string]bool, len(files))
	for _, name := range slices.Sorted(maps.Keys(files)) {
		file := files[name]
		key := strings.ToLower(name)
		if !validPayloadName(name) || seen[key] || file.Bytes < 0 || file.Bytes > MaxTreeBytes-total || !validSHA256(file.SHA256) {
			return "", 0, errors.New("invalid, duplicate or oversized Windows payload")
		}
		seen[key] = true
		fmt.Fprintf(h, "%s\t%d\t%s\n", file.SHA256, file.Bytes, name)
		total += file.Bytes
	}
	if total == 0 {
		return "", 0, errors.New("empty Windows payload")
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), total, nil
}

func validateInstaller(installer Installer) error {
	if !validPayloadName(installer.Name) || strings.Contains(installer.Name, "/") || !strings.EqualFold(path.Ext(installer.Name), ".exe") {
		return errors.New("installer name must be one safe .exe filename")
	}
	switch installer.Architecture {
	case "x86", "x64", "amd64", "arm64":
	default:
		return errors.New("installer architecture is not supported")
	}
	if installer.Bytes <= 0 || installer.Bytes > MaxInstallerBytes {
		return errors.New("installer size is invalid")
	}
	if installer.CertificateTableSize < 0 || installer.CertificateTableSize > 8<<20 {
		return errors.New("installer certificate_table_size is invalid")
	}
	if !validSHA256(installer.SHA256) || !validSHA512(installer.SHA512) {
		return errors.New("installer sha256 and sha512 must be lowercase hex digests")
	}
	return nil
}

func validateUninstaller(uninstaller Uninstaller, installer Installer) error {
	if uninstaller.Bytes <= 0 || uninstaller.Bytes > MaxInstallerBytes {
		return errors.New("uninstaller size is invalid")
	}
	if !validSHA256(uninstaller.SHA256) {
		return errors.New("uninstaller sha256 must be 64 lowercase hex characters")
	}
	if uninstaller.SHA256 == installer.SHA256 {
		return errors.New("uninstaller and installer must have distinct digests")
	}
	return nil
}

func scopeIdentity(scope string) (hive, switchName string, err error) {
	switch scope {
	case "machine":
		return "HKLM", "allusers", nil
	case "user", "current_user":
		return "HKCU", "currentuser", nil
	default:
		return "", "", errors.New("scope must be machine, user or current_user")
	}
}

func validGUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
				return false
			}
		}
	}
	return true
}

func validVersion(value string) bool {
	if len(value) == 0 || len(value) > 80 || value != strings.TrimSpace(value) {
		return false
	}
	for _, c := range value {
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return true
}

func validSHA256(value string) bool {
	return len(value) == 64 && strings.Trim(value, "0123456789abcdef") == ""
}

func validSHA512(value string) bool {
	return len(value) == 128 && strings.Trim(value, "0123456789abcdef") == ""
}

// validPayloadName mirrors the shared windowsinstaller.ValidName contract:
// relative slash-separated names with no traversal, ADS, device names,
// trailing dots/spaces, control characters or Windows-forbidden characters.
func validPayloadName(name string) bool {
	if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\"<>|?*") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return false
	}
	for component := range strings.SplitSeq(name, "/") {
		if strings.HasSuffix(component, ".") || strings.HasSuffix(component, " ") {
			return false
		}
		device, _, _ := strings.Cut(strings.ToUpper(component), ".")
		switch device {
		case "AUX", "CON", "NUL", "PRN":
			return false
		}
		if len(device) == 4 && (device[:3] == "COM" || device[:3] == "LPT") && device[3] >= '1' && device[3] <= '9' {
			return false
		}
	}
	return true
}
