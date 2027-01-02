package artifactcustody

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"github.com/vrooli/vrooli/packages/delivery-ramp-go/windowsinstaller"
)

// WindowsBinary records a publisher and timestamp verified by the platform
// owner, along with both the file digest and the embedded certificate table.
// The relative path is inside the installer, never a machine-local path.
type WindowsBinary struct {
	Bytes             int64  `json:"bytes"`
	Name              string `json:"name"`
	SHA256            string `json:"sha256"`
	SignatureDigest   string `json:"signature_digest"`
	SignerRef         string `json:"signer_ref"`
	TimestampVerified bool   `json:"timestamp_verified"`
}

type WindowsPayload = windowsinstaller.Payload
type PayloadFile = windowsinstaller.PayloadFile

type WindowsInventory struct {
	Installer   WindowsBinary   `json:"installer"`
	Uninstaller WindowsBinary   `json:"uninstaller"`
	Executable  string          `json:"executable"`
	Payload     WindowsPayload  `json:"payload"`
	Signed      []WindowsBinary `json:"signed"`
}

func (b WindowsBinary) valid(signer string) bool {
	signature, ok := strings.CutPrefix(b.SignatureDigest, "sha512:")
	return b.SignerRef == signer && b.TimestampVerified && validDigest(b.SHA256) && b.Bytes > 0 &&
		ok && len(signature) == 128 && strings.Trim(signature, "0123456789abcdef") == "" && windowsinstaller.ValidName(b.Name)
}

// BuildInputs commits the complete installed tree and its OS verification
// receipts to the immutable candidate. Names remain in private custody.
func (w *WindowsInventory) BuildInputs(digest, signer string) (map[string]string, error) {
	if w == nil || !w.Installer.valid(signer) || !w.Uninstaller.valid(signer) || w.Installer.SHA256 != digest || w.Uninstaller.SHA256 == digest ||
		!strings.HasSuffix(w.Installer.Name, ".exe") || strings.Contains(w.Installer.Name, "/") ||
		!strings.HasSuffix(w.Executable, ".exe") || strings.Contains(w.Executable, "/") || w.Uninstaller.Name != "Uninstall "+w.Executable {
		return nil, errors.New("installer and uninstaller require matching publisher and timestamp verification")
	}
	payload, total, err := w.Payload.Receipt()
	if err != nil {
		return nil, err
	}
	previous := ""
	checked := make(map[string]bool, len(w.Signed))
	for _, entry := range w.Signed {
		name := strings.ToLower(entry.Name)
		file, ok := w.Payload[entry.Name]
		if !entry.valid(signer) || name <= previous || !ok || file.Bytes != entry.Bytes || "sha256:"+file.SHA256 != entry.SHA256 {
			return nil, errors.New("invalid, duplicate or unmatched signed Windows content")
		}
		checked[entry.Name] = true
		previous = name
	}
	if !checked[w.Executable] {
		return nil, errors.New("missing signed Windows application")
	}
	for name := range w.Payload {
		if windowsinstaller.RequiresSignature(name) && !checked[name] {
			return nil, errors.New("missing Windows executable signature")
		}
	}
	data, err := json.Marshal(w)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"windows.inventory_sha256":   fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
		"windows.signed_binaries":    strconv.Itoa(len(w.Signed) + 2),
		"windows.signature_digest":   w.Installer.SignatureDigest,
		"windows.payload_sha256":     payload,
		"windows.payload_bytes":      strconv.FormatInt(total, 10),
		"windows.payload_files":      strconv.Itoa(len(w.Payload)),
		"windows.uninstaller_sha256": w.Uninstaller.SHA256,
		"windows.executable_sha256":  "sha256:" + w.Payload[w.Executable].SHA256,
	}, nil
}

func (p *PrebuildIdentity) SignerRef() string {
	if p.ExpectedSignerRef != "" {
		return p.ExpectedSignerRef
	}
	return p.ExpectedLinuxSignerRef
}

// Candidate metadata is visible to callers. Do not let a caller mutate the
// durable intent, signing receipt or scope set through an aliased slice or map.
func (r ArtifactRef) clone() ArtifactRef {
	if r.Prebuild == nil {
		return r
	}
	p := *r.Prebuild
	p.Targets = slices.Clone(p.Targets)
	p.InstallationScopes = slices.Clone(p.InstallationScopes)
	p.SourceBuildIdentity.BuildInputs = maps.Clone(p.SourceBuildIdentity.BuildInputs)
	if p.Windows != nil {
		w := *p.Windows
		w.Payload = maps.Clone(w.Payload)
		w.Signed = slices.Clone(w.Signed)
		p.Windows = &w
	}
	if p.CapabilityDeclaration != nil {
		c := *p.CapabilityDeclaration
		p.CapabilityDeclaration = &c
	}
	r.Prebuild = &p
	return r
}

// signatureDigest binds custody to the final installer and prevents a detached
// signature from being substituted for an embedded Windows publisher.
func (p *PrebuildIdentity) signatureDigest(digest, target, signer, detached string) (string, error) {
	if (p.ExpectedSignerRef == "") == (p.ExpectedLinuxSignerRef == "") || signer != p.SignerRef() ||
		len(p.Targets) != 1 || p.Targets[0].ID != target {
		return "", errors.New("prebuild requires one exact target and signer")
	}
	identity := deliveryramp.DesktopReleaseTarget(p.Targets[0])
	inputs := p.SourceBuildIdentity.BuildInputs
	if p.ExpectedSignerRef != "" {
		if err := identity.ValidateSigner(signer); err != nil {
			return "", err
		}
		scopes, err := deliveryramp.CanonicalInstallationScopes(identity.OS, p.InstallationScopes)
		if err != nil || !slices.Equal(scopes, p.InstallationScopes) || inputs["linux_signer_ref"] != "" {
			return "", errors.New("inconsistent prebuild installer policy")
		}
		for k, v := range identity.BuildInputs(signer, scopes) {
			if inputs[k] != v {
				return "", fmt.Errorf("prebuild input %q differs from its intent", k)
			}
		}
	} else if identity.OS != "linux" || inputs["linux_signer_ref"] != signer || len(p.InstallationScopes) != 0 || inputs["signer_ref"] != "" {
		return "", errors.New("invalid legacy Linux prebuild identity")
	}
	if identity.OS == "windows" {
		if detached != "" {
			return "", errors.New("Windows requires an embedded publisher signature")
		}
		owner, err := p.Windows.BuildInputs(digest, signer)
		if err != nil {
			return "", err
		}
		for k, v := range owner {
			if inputs[k] != v {
				return "", fmt.Errorf("missing or different verified Windows input %q", k)
			}
		}
		return p.Windows.Installer.SignatureDigest, nil
	}
	if p.Windows != nil || detached == "" || len(detached) > 64<<10 {
		return "", errors.New("a detached Linux signature is required")
	}
	return fmt.Sprintf("sha512:%x", sha512.Sum512([]byte(detached))), nil
}

func (r ArtifactRef) SignatureMatches() bool {
	if r.Prebuild == nil || (r.Prebuild.Windows != nil && r.Prebuild.Windows.Installer.Bytes != r.Size) {
		return false
	}
	computed, err := r.Prebuild.signatureDigest(r.SHA256, r.Target, r.SignerRef, r.DetachedSignature)
	return err == nil && computed == r.SignatureDigest
}
