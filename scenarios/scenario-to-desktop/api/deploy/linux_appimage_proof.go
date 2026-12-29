package deploy

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type AppImageSignatureIdentity struct {
	Digest    string `json:"digest"`
	SignerRef string `json:"signer_ref"`
}

type linuxUpdateArtifact struct {
	Artifact     string `json:"artifact"`
	Signature    string `json:"signature"`
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	SHA512       string `json:"sha512"`
	SignatureSHA string `json:"signature_sha512"`
}

type linuxUpdateMetadata struct {
	Schema    string                `json:"schema_version"`
	Version   string                `json:"version"`
	Channel   string                `json:"channel"`
	Platform  string                `json:"platform"`
	Artifacts []linuxUpdateArtifact `json:"artifacts"`
}

type linuxAppImageProof struct {
	SignatureDigest string `json:"signature_digest"`
	SignerRef       string `json:"signer_ref"`
	Signature       string `json:"signature_armor"`
	Metadata        string `json:"linux_metadata"`
}

func readProofFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, fmt.Errorf("invalid or missing Linux release file %s", filepath.Base(path))
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("could not read bounded Linux release file %s", filepath.Base(path))
	}
	return data, nil
}

func checkedAppImageProof(req *UploadRequest, filename, artifactSHA string) (*linuxAppImageProof, error) {
	expected := req.AppImageSignature
	if expected == nil {
		if req.ReleaseID != "" && req.AppKey == "audio-tools" && strings.EqualFold(filepath.Ext(filename), ".AppImage") {
			return nil, fmt.Errorf("governed Pan AppImage deploy requires the approved detached signature identity")
		}
		return nil, nil
	}
	architecture, ok := strings.CutPrefix(req.Platform, "linux-")
	if architecture == "amd64" {
		architecture = "x64"
	}
	if req.ReleaseID == "" || req.ReleaseVersion == "" || req.Channel == "" ||
		!ok || (architecture != "x64" && architecture != "arm64") ||
		!strings.EqualFold(filepath.Ext(filename), ".AppImage") ||
		strings.TrimSpace(expected.SignerRef) == "" || len(expected.SignerRef) > 512 {
		return nil, fmt.Errorf("Linux signature proof requires a governed exact AppImage release target")
	}
	var signature []byte
	if a := req.Retained; a != nil {
		if a.Ref.SignerRef != expected.SignerRef || a.Ref.SignatureDigest != expected.Digest {
			return nil, fmt.Errorf("retained AppImage signer differs from approval")
		}
		signature = []byte(a.Ref.DetachedSignature)
	} else {
		var err error
		signature, err = readProofFile(req.FilePath+".asc", 128*1024)
		if err != nil {
			return nil, err
		}
	}
	armor := bytes.TrimSpace(signature)
	if !bytes.HasPrefix(armor, []byte("-----BEGIN PGP SIGNATURE-----")) || !bytes.HasSuffix(armor, []byte("-----END PGP SIGNATURE-----")) {
		return nil, fmt.Errorf("Linux release file is not a detached armored GPG signature")
	}
	sha256sum, sha512sum := sha256.Sum256(signature), sha512.Sum512(signature)
	sigSHA512 := hex.EncodeToString(sha512sum[:])
	if expected.Digest != "sha256:"+hex.EncodeToString(sha256sum[:]) && expected.Digest != "sha512:"+sigSHA512 {
		return nil, fmt.Errorf("detached Linux signature does not match the candidate artifact manifest")
	}
	want := linuxUpdateArtifact{Artifact: filename, Signature: filename + ".asc", Platform: "linux", Architecture: architecture, SHA512: artifactSHA, SignatureSHA: sigSHA512}
	// For an immutable retained object, project one update record from the
	// verified artifact and its detached signature already held in custody.
	metadata := linuxUpdateMetadata{Schema: "vrooli.linux-update-metadata.v1", Version: req.ReleaseVersion, Channel: req.Channel, Platform: "linux"}
	if req.Retained == nil {
		sidecar, err := readProofFile(filepath.Join(filepath.Dir(req.FilePath), "linux-update-metadata.json"), 64*1024)
		if err != nil {
			return nil, err
		}

		if err := json.Unmarshal(sidecar, &metadata); err != nil || metadata.Schema != "vrooli.linux-update-metadata.v1" ||
			metadata.Platform != "linux" || metadata.Version != req.ReleaseVersion || metadata.Channel != req.Channel {
			return nil, fmt.Errorf("Linux metadata does not match the approved release version and channel")
		}
		var selected []linuxUpdateArtifact
		for _, record := range metadata.Artifacts {
			if record.Artifact == filename {
				selected = append(selected, record)
			}
		}

		if len(selected) != 1 || selected[0] != want {
			return nil, fmt.Errorf("Linux metadata does not bind the exact approved AppImage and detached signature")
		}

	}
	// Project only the approved record. Other artifacts in a build-directory
	// sidecar do not become part of this target or release's channel metadata.
	metadata.Artifacts = []linuxUpdateArtifact{want}
	projected, err := json.Marshal(metadata)
	if err != nil {
		return nil, err
	}
	return &linuxAppImageProof{SignatureDigest: expected.Digest, SignerRef: expected.SignerRef,
		Signature: string(signature), Metadata: string(projected) + "\n"}, nil
}
