package generation

import (
	"scenario-to-desktop-api/signing/types"
	"strings"
	"testing"
)

func TestWindowsCandidateOnlyUsesExplicitStoreSettings(t *testing.T) {
	w := &types.WindowsSigningConfig{CertificateSource: types.CertSourceStore, CertificateThumbprint: strings.Repeat("B", 40), TimestampServer: "https://timestamp.invalid", SignAlgorithm: "sha256"}
	expected := "authenticode:" + w.CertificateThumbprint
	cfg, err := WindowsCandidateSettings(w, expected)
	if err != nil {
		t.Fatal(err)
	}
	opts := cfg["signtoolOptions"].(map[string]any)
	if cfg["forceCodeSigning"] != true || cfg["signExecutable"] != true || cfg["signAndEditExecutable"] != true || cfg["signDlls"] != nil || opts["certificateSha1"] != w.CertificateThumbprint || opts["rfc3161TimeStampServer"] != w.TimestampServer || opts["certificateFile"] != nil || opts["certificatePassword"] != nil {
		t.Fatal(cfg)
	}
	if _, err := WindowsCandidateSettings(w, "authenticode:"+strings.Repeat("C", 40)); err == nil {
		t.Fatal("accepted changed signer")
	}
	w.CertificateFile = "publisher.pfx"
	if _, err := WindowsCandidateSettings(w, expected); err == nil {
		t.Fatal("accepted mixed credential sources")
	}
}
