package delivery

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path"
	"strings"

	internal "landing-page-business-suite-api/internal/delivery"
)

const linuxUpdateMetadataFile = "linux-update-metadata.json"

// These files belong to the same promoted Linux artifact and app/channel as
// its updater manifest. There is no separate target to promote or download.
func isLinuxProofRequest(filename string) bool {
	return filename == linuxUpdateMetadataFile || strings.HasSuffix(strings.ToLower(filename), ".appimage.asc")
}

func linuxProofResponse(artifact *internal.Artifact, bundle, app, channel, filename string) (string, string, bool) {
	if artifact == nil || artifact.ReleaseID == "" || artifact.BundleKey != bundle || artifact.AppKey != app ||
		artifact.Platform != "linux" || !strings.EqualFold(path.Ext(artifact.OriginalFilename), ".AppImage") ||
		path.Base(artifact.OriginalFilename) != artifact.OriginalFilename {
		return "", "", false
	}
	proof, ok := artifact.Metadata["linux_appimage_proof"].(map[string]any)
	if !ok {
		return "", "", false
	}
	signature, _ := proof["signature_armor"].(string)
	metadata, _ := proof["linux_metadata"].(string)
	digest, _ := proof["signature_digest"].(string)
	signer, _ := proof["signer_ref"].(string)
	if len(signature) == 0 || len(signature) > 128*1024 || len(metadata) == 0 || len(metadata) > 64*1024 ||
		strings.TrimSpace(signer) == "" || len(signer) > 512 {
		return "", "", false
	}
	armor := strings.TrimSpace(signature)
	if !strings.HasPrefix(armor, "-----BEGIN PGP SIGNATURE-----") || !strings.HasSuffix(armor, "-----END PGP SIGNATURE-----") {
		return "", "", false
	}
	shortHash, longHash := sha256.Sum256([]byte(signature)), sha512.Sum512([]byte(signature))
	signatureSHA := hex.EncodeToString(longHash[:])
	if digest != "sha256:"+hex.EncodeToString(shortHash[:]) && digest != "sha512:"+signatureSHA {
		return "", "", false
	}
	var body struct {
		Schema    string `json:"schema_version"`
		Version   string `json:"version"`
		Channel   string `json:"channel"`
		Platform  string `json:"platform"`
		Artifacts []struct {
			Artifact     string `json:"artifact"`
			Signature    string `json:"signature"`
			Platform     string `json:"platform"`
			Architecture string `json:"architecture"`
			SHA512       string `json:"sha512"`
			SignatureSHA string `json:"signature_sha512"`
		} `json:"artifacts"`
	}
	if json.Unmarshal([]byte(metadata), &body) != nil || body.Schema != "vrooli.linux-update-metadata.v1" ||
		body.Version != artifact.ReleaseVersion || body.Channel != channel || body.Platform != "linux" || len(body.Artifacts) != 1 {
		return "", "", false
	}
	target := body.Artifacts[0]
	architecture, _ := artifact.Metadata["architecture"].(string)
	if architecture == "amd64" {
		architecture = "x64"
	}
	if target.Artifact != artifact.OriginalFilename || target.Signature != target.Artifact+".asc" ||
		target.Platform != "linux" || (target.Architecture != "x64" && target.Architecture != "arm64") ||
		(architecture != "" && architecture != target.Architecture) || target.SHA512 != artifact.SHA512 ||
		target.SignatureSHA != signatureSHA {
		return "", "", false
	}
	switch filename {
	case linuxUpdateMetadataFile:
		return metadata, "application/json", true
	case target.Signature:
		return signature, "application/pgp-signature", true
	default:
		return "", "", false
	}
}

func serveLinuxUpdateProof(w http.ResponseWriter, r *http.Request, deps UpdateDependencies, assets UpdateAssetLookup,
	artifacts UpdateArtifactResolver, bundle, app, channel, variant, filename string) {
	asset, err := assets.GetAssetByVariant(bundle, app, "linux", variant)
	if err != nil || asset == nil || asset.ArtifactID == nil {
		deps.WriteError(w, http.StatusNotFound, "Linux release proof not found", "not_found")
		return
	}
	artifact, err := artifacts.GetArtifact(r.Context(), bundle, *asset.ArtifactID)
	body, contentType, ok := linuxProofResponse(artifact, bundle, app, channel, filename)
	if err != nil || !ok {
		deps.WriteError(w, http.StatusNotFound, "Linux release proof not found", "not_found")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}
