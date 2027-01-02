//go:build linux

package desktoprelease

import (
	"context"
	"debug/elf"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"regexp"
	"strings"
)

const linuxUpdateMetadataSchema = "vrooli.linux-update-metadata.v1"

type PanEnrollmentSelection struct {
	ReleaseID, Channel, Version, Architecture string
	LinuxAppImage
	MetadataPath string
	Installed    bool
}

// PanEnrollmentReceipt records what was locally verified. It carries no launch
// permission, root install action, or claim that release metadata was signed.
type PanEnrollmentReceipt struct {
	Schema             string `json:"schema"`
	Status             string `json:"status"`
	AppKey             string `json:"app_key"`
	ReleaseID          string `json:"release_id"`
	Version            string `json:"version"`
	Channel            string `json:"channel"`
	Architecture       string `json:"architecture"`
	Artifact           string `json:"artifact"`
	ArtifactSHA512     string `json:"artifact_sha512"`
	Signature          string `json:"signature"`
	SignatureSHA512    string `json:"signature_sha512"`
	SigningFingerprint string `json:"signing_fingerprint"`
}

type linuxUpdateMetadata struct {
	SchemaVersion string                `json:"schema_version"`
	Version       string                `json:"version"`
	Channel       string                `json:"channel"`
	Platform      string                `json:"platform"`
	Artifacts     []linuxUpdateArtifact `json:"artifacts"`
}

type linuxUpdateArtifact struct {
	Artifact        string `json:"artifact"`
	Signature       string `json:"signature"`
	Platform        string `json:"platform"`
	Architecture    string `json:"architecture"`
	SHA512          string `json:"sha512"`
	SignatureSHA512 string `json:"signature_sha512"`
}

var releaseAtom = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,127}$`)

func (s PanEnrollmentSelection) Verify(ctx context.Context) (PanEnrollmentReceipt, error) {
	var receipt PanEnrollmentReceipt
	if !releaseAtom.MatchString(s.ReleaseID) || !releaseAtom.MatchString(s.Version) || !releaseAtom.MatchString(s.Channel) {
		return receipt, errors.New("exact release ID, version and channel are required")
	}
	machine := elf.EM_X86_64
	switch s.Architecture {
	case "x64":
	case "arm64":
		machine = elf.EM_AARCH64
	default:
		return receipt, errors.New("Pan AppImage architecture must be x64 or arm64")
	}
	metadataFile, err := sealReleaseFile(ctx, s.MetadataPath, "linux-update-metadata.json", 64*1024)
	if err != nil {
		return receipt, err
	}
	defer metadataFile.Close()
	var metadata linuxUpdateMetadata
	decoder := json.NewDecoder(metadataFile)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&metadata) != nil || decoder.Decode(new(any)) != io.EOF ||
		metadata.SchemaVersion != linuxUpdateMetadataSchema || metadata.Platform != "linux" ||
		metadata.Version != s.Version || metadata.Channel != s.Channel {
		return receipt, errors.New("Linux metadata does not match the selected release")
	}
	filename := filepath.Base(s.AppImage)
	if !strings.EqualFold(filepath.Ext(filename), ".appimage") {
		return receipt, errors.New("Pan enrollment requires an AppImage")
	}
	matched := linuxUpdateArtifact{}
	for _, artifact := range metadata.Artifacts {
		if artifact.Artifact == filename {
			if matched.Artifact != "" {
				return receipt, errors.New("ambiguous Pan artifact in Linux metadata")
			}
			matched = artifact
		}
	}
	signatureDigest, sigErr := hex.DecodeString(matched.SignatureSHA512)
	if matched.Artifact == "" || matched.Platform != "linux" || matched.Architecture != s.Architecture ||
		matched.Signature != filename+".asc" || filepath.Base(s.Signature) != matched.Signature ||
		!strings.EqualFold(matched.SHA512, s.SHA512) || sigErr != nil || len(signatureDigest) != 64 {
		return receipt, errors.New("Linux metadata does not bind the selected AppImage and detached signature")
	}
	release := s.LinuxAppImage
	release.SignatureSHA512 = matched.SignatureSHA512
	verify := release.OpenVerified
	status := "candidate_verified"
	if s.Installed {
		verify = release.OpenInstalled
		status = "protected_install_verified"
	}
	image, err := verify(ctx)
	if err != nil {
		return receipt, err
	}
	defer image.Close()
	executable, err := elf.NewFile(image)
	if err != nil {
		return receipt, errors.New("verified Pan AppImage lacks a readable ELF image")
	}
	defer executable.Close()
	if executable.Machine != machine || executable.Class != elf.ELFCLASS64 {
		return receipt, errors.New("Pan AppImage ELF architecture does not match the release selection")
	}
	return PanEnrollmentReceipt{
		Schema: "vrooli.pan-enrollment.v1", Status: status, AppKey: "audio-tools",
		ReleaseID: s.ReleaseID, Version: s.Version, Channel: s.Channel, Architecture: s.Architecture,
		Artifact: filename, ArtifactSHA512: strings.ToLower(s.SHA512),
		Signature: matched.Signature, SignatureSHA512: strings.ToLower(matched.SignatureSHA512),
		SigningFingerprint: strings.ToUpper(s.SigningFingerprint),
	}, nil
}
