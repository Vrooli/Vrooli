// Package desktopupdate defines the bounded installer identity shared by the
// desktop custodian, release owner and website. A receipt describes bytes.
// A release decision and an authenticated publisher remain separate.
package desktopupdate

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

const (
	WindowsMetadata = "windows_package"
	WindowsDigest   = "windows_package_digest"
	limit           = 8 << 30
)

// WindowsPackage is a projection of a signed NSIS candidate. Only Inventory
// leaves the release owners. The signature and private object coordinates are
// compared against Deployment Manager's own copy when the channel advances.
type WindowsPackage struct {
	Distribution    Distribution `json:"distribution"`
	TargetID        string       `json:"target_id"`
	SourceCommit    string       `json:"source_commit"`
	Version         string       `json:"version"`
	ObjectID        string       `json:"object_id"`
	SignerRef       string       `json:"signer_ref"`
	SignatureDigest string       `json:"signature_digest"`
	InventoryDigest string       `json:"inventory_digest"`
	Installer       string       `json:"installer"`
	InstallerBytes  int64        `json:"installer_bytes"`
	Executable      string       `json:"executable"`
	Uninstaller     string       `json:"uninstaller"`
	Payload         string       `json:"payload"`
	Files           int64        `json:"files"`
	Bytes           int64        `json:"bytes"`
}

// BindWindows combines the reviewed artifact and observations made by the
// packaging owner. Both the stager and the approver derive this independently.
func BindWindows(p WindowsPackage, inputs map[string]string) (WindowsPackage, error) {
	if inputs["delivery.target_id"] != p.TargetID || inputs["delivery.format"] != "nsis" || inputs["delivery.platform"] != "windows" || inputs["delivery.architecture"] != "x64" ||
		inputs["desktop.version"] != p.Version || inputs["source.commit"] != p.SourceCommit ||
		inputs["windows.signature_digest"] != p.SignatureDigest || inputs["signer_ref"] != p.SignerRef {
		return WindowsPackage{}, errors.New("Windows package version, source or signer differs from reviewed inputs")
	}
	distribution, err := PinnedDistribution(inputs["desktop.monetization"])
	if err != nil {
		return WindowsPackage{}, err
	}
	p.Distribution = distribution
	decimal := func(key string) int64 {
		raw := inputs[key]
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || raw != strconv.FormatInt(n, 10) {
			return 0
		}
		return n
	}
	p.InventoryDigest = inputs["windows.inventory_sha256"]
	p.Payload = inputs["windows.payload_sha256"]
	p.Executable = inputs["windows.executable_sha256"]
	p.Uninstaller = inputs["windows.uninstaller_sha256"]
	p.Files = decimal("windows.payload_files")
	p.Bytes = decimal("windows.payload_bytes")
	if err := p.Validate(); err != nil {
		return WindowsPackage{}, err
	}
	return p, nil
}

func digest(s, prefix string, n int) bool {
	hex, ok := strings.CutPrefix(s, prefix)
	return ok && len(hex) == n && strings.Trim(hex, "0123456789abcdef") == ""
}

func (p WindowsPackage) Validate() error {
	if !slices.Contains([]string{"win-x64", "windows-x64", "windows-amd64"}, p.TargetID) ||
		!digest(p.SourceCommit, "", 40) || !ValidVersion(p.Version) || !p.Distribution.valid() || p.ObjectID == "" ||
		strings.ContainsAny(p.Version+p.ObjectID, "/\\?# \t\r\n") || len(p.ObjectID) > 128 {
		return errors.New("expected one retained Windows x64 release with its pinned source")
	}
	key, ok := strings.CutPrefix(p.SignerRef, "authenticode:")
	if !ok || len(key) != 40 || strings.Trim(key, "0123456789ABCDEF") != "" || !digest(p.SignatureDigest, "sha512:", 128) {
		return errors.New("missing Windows publisher identity")
	}
	seen := map[string]bool{}
	for _, value := range []string{p.Installer, p.Executable, p.Uninstaller, p.Payload, p.InventoryDigest} {
		if !digest(value, "sha256:", 64) || seen[value] {
			return errors.New("missing or conflated Windows package digests")
		}
		seen[value] = true
	}
	if p.Files <= 0 || p.Files > p.Bytes || p.Bytes > limit || p.InstallerBytes <= 0 || p.InstallerBytes > limit {
		return errors.New("invalid Windows package counts")
	}
	return nil
}

// Digest binds the complete installed contents, outer installer and signer.
// The hash is recomputed over a fixed typed projection after storage readback.
func (p WindowsPackage) Digest() (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(data)), nil
}

// WindowsInventory is the public portion of the measured Windows package.
// The updater reads these exact fields from the feed and reports them after
// measuring the download and installation. Authority and paths stay private.
type WindowsInventory struct {
	Installer      string `json:"installer" yaml:"installer"`
	Download       string `json:"download" yaml:"download"`
	InstallerBytes int64  `json:"installerBytes" yaml:"installerBytes"`
	Executable     string `json:"executable" yaml:"executable"`
	Uninstaller    string `json:"uninstaller" yaml:"uninstaller"`
	Payload        string `json:"payload" yaml:"payload"`
	Files          int64  `json:"files" yaml:"files"`
	Bytes          int64  `json:"bytes" yaml:"bytes"`
}

func (p WindowsPackage) Inventory(download string) (WindowsInventory, error) {
	if err := p.Validate(); err != nil {
		return WindowsInventory{}, err
	}
	b64, err := ElectronSHA512(download)
	if err != nil {
		return WindowsInventory{}, err
	}
	return WindowsInventory{
		Installer: p.Installer, InstallerBytes: p.InstallerBytes, Download: "sha512:" + b64,
		Executable: p.Executable, Uninstaller: p.Uninstaller, Payload: p.Payload, Files: p.Files, Bytes: p.Bytes,
	}, nil
}

// ElectronSHA512 canonicalizes a SHA-512 upload digest for electron-updater.
// Hexadecimal digests also parse as base64 with the wrong decoded length.
func ElectronSHA512(value string) (string, error) {
	value = strings.TrimPrefix(value, "sha512:")
	var raw []byte
	var err error
	switch len(value) {
	case 2 * sha512.Size:
		raw, err = hex.DecodeString(value)
	case base64.StdEncoding.EncodedLen(sha512.Size):
		raw, err = base64.StdEncoding.Strict().DecodeString(value)
	case base64.RawStdEncoding.EncodedLen(sha512.Size):
		raw, err = base64.RawStdEncoding.Strict().DecodeString(value)
	default:
		return "", errors.New("invalid SHA-512 length")
	}
	if err != nil || len(raw) != sha512.Size {
		return "", errors.New("invalid SHA-512 digest")
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}
