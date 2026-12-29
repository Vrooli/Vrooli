package generation

import (
	"errors"
	"strings"

	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"scenario-to-desktop-api/signing/types"
)

// WindowsCandidateSettings projects the selected certificate store entry into
// electron-builder's WindowsConfiguration and WindowsSigntoolConfiguration.
// Do not copy certificate files, passwords or automatic selection into a build.
func WindowsCandidateSettings(cfg *types.WindowsSigningConfig, expected string) (map[string]any, error) {
	if cfg == nil || cfg.CertificateFile != "" || cfg.CertificatePasswordEnv != "" {
		return nil, errors.New("a Windows candidate requires a certificate store identity")
	}
	ref, err := deliveryramp.WindowsStoreSigner(cfg.CertificateSource, cfg.CertificateThumbprint, cfg.SignAlgorithm, cfg.TimestampServer, cfg.DualSign)
	if err != nil {
		return nil, err
	}
	if ref != expected {
		return nil, errors.New("the Windows signer differs from the reviewed profile")
	}
	settings := generateWindowsConfig(cfg, nil)
	return map[string]any{
		"signExecutable":            true,
		"signAndEditExecutable":     true,
		"forceCodeSigning":          true,
		"verifyUpdateCodeSignature": true,
		"signExts":                  []string{".dll", ".node"},
		"signtoolOptions": map[string]any{
			"certificateSha1":        strings.TrimPrefix(ref, "authenticode:"),
			"signingHashAlgorithms":  settings.SigningHashAlgorithms,
			"rfc3161TimeStampServer": settings.Rfc3161TimeStampServer,
		},
	}, nil
}
