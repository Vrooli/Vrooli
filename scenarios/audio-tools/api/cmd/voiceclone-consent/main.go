// Command voiceclone-consent is the offline authority surface for the
// consent-gated clone route. It initialises the local authority key, issues a
// signed consent record bound to an exact source WAV digest, verifies a record
// against a sample, and appends signed revocations. It is deliberately not an
// HTTP endpoint: the API can verify consent but cannot mint it.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/vrooli/api-core/cloneconsent"
	"github.com/vrooli/api-core/voicepcm"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "init-key":
		err = initKey(os.Args[2:])
	case "issue":
		err = issue(os.Args[2:])
	case "revoke":
		err = revoke(os.Args[2:])
	case "verify":
		err = verify(os.Args[2:])
	case "help", "-h", "--help":
		usage()
		return
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "voiceclone-consent:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: voiceclone-consent <command> [flags]
  init-key --key-file PATH
  issue --key-file PATH --revocation-file PATH --source-wav PATH --rights-holder TEXT
        --speaker-label TEXT --source-origin TEXT --attestation TEXT [--source-text TEXT]
        [--consent-id ID] --expires-hours N [--out PATH]
  verify --key-file PATH --revocation-file PATH --consent-file PATH --source-wav PATH
  revoke --key-file PATH --revocation-file PATH --consent-id ID --reason TEXT`)
}

func writeJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func initKey(args []string) error {
	fs := flag.NewFlagSet("init-key", flag.ExitOnError)
	keyFile := fs.String("key-file", "", "path to write the hex authority key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*keyFile) == "" {
		return errors.New("--key-file is required")
	}
	if _, err := os.Stat(*keyFile); err == nil {
		return fmt.Errorf("key file already exists: %s", *keyFile)
	}
	key, err := cloneconsent.GenerateKey()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*keyFile), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(*keyFile, key, 0o600); err != nil {
		return err
	}
	return writeJSON(map[string]any{"ok": true, "key_file": *keyFile, "bytes": len(key)})
}

func issue(args []string) error {
	fs := flag.NewFlagSet("issue", flag.ExitOnError)
	keyFile := fs.String("key-file", "", "authority key file")
	revFile := fs.String("revocation-file", "", "revocation log path")
	sourceWav := fs.String("source-wav", "", "consented source WAV")
	rightsHolder := fs.String("rights-holder", "", "person or entity granting consent")
	speakerLabel := fs.String("speaker-label", "", "label for the consented voice")
	sourceOrigin := fs.String("source-origin", "", "e.g. human-recording or synthetic-local-tts")
	attestation := fs.String("attestation", "", "recorded consent statement")
	sourceText := fs.String("source-text", "", "transcript of the source clip (optional)")
	consentID := fs.String("consent-id", "", "stable consent id (optional)")
	expiresHours := fs.Float64("expires-hours", 24, "validity in hours")
	outPath := fs.String("out", "", "write record here (default stdout)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *sourceWav == "" || *rightsHolder == "" || *attestation == "" || *outPath == "" {
		return errors.New("--source-wav, --rights-holder, --attestation and --out are required")
	}
	wav, err := os.ReadFile(*sourceWav)
	if err != nil {
		return err
	}
	stats, err := voicepcm.ValidateSourceWAV(wav)
	if err != nil {
		return fmt.Errorf("source sample rejected: %w", err)
	}
	auth, err := cloneconsent.LoadAuthority(*keyFile, *revFile)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	id := strings.TrimSpace(*consentID)
	if id == "" {
		buf := make([]byte, 12)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		id = "vc-" + hex.EncodeToString(buf)
	}
	rec, err := auth.Issue(cloneconsent.ConsentRecord{
		ConsentID: id, RightsHolder: *rightsHolder, SpeakerLabel: *speakerLabel,
		SourceOrigin: *sourceOrigin, Purpose: cloneconsent.ConsentPurpose,
		Scopes:   []string{cloneconsent.ScopeLocalClone, cloneconsent.ScopeScript},
		Audience: cloneconsent.ConsentAudience, SourceSHA256: cloneconsent.SHA256Hex(wav),
		SourceDurationMs: stats.DurationMs, SourceText: *sourceText,
		Attestation: *attestation, ExpiresAt: now.Add(time.Duration(*expiresHours * float64(time.Hour))).Format(time.RFC3339),
	}, now)
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(*outPath), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return writeJSON(map[string]any{
		"ok": true, "consent_file": *outPath, "consent_id": rec.ConsentID,
		"source_sha256": rec.SourceSHA256, "source_duration_ms": stats.DurationMs,
		"expires_at": rec.ExpiresAt,
	})
}

func verify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ExitOnError)
	keyFile := fs.String("key-file", "", "authority key file")
	revFile := fs.String("revocation-file", "", "revocation log path")
	consentFile := fs.String("consent-file", "", "consent record JSON")
	sourceWav := fs.String("source-wav", "", "source WAV")
	if err := fs.Parse(args); err != nil {
		return err
	}
	raw, err := os.ReadFile(*consentFile)
	if err != nil {
		return err
	}
	var rec cloneconsent.ConsentRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		return err
	}
	wav, err := os.ReadFile(*sourceWav)
	if err != nil {
		return err
	}
	auth, err := cloneconsent.LoadAuthority(*keyFile, *revFile)
	if err != nil {
		return err
	}
	if err := auth.Verify(rec, cloneconsent.SHA256Hex(wav), time.Now().UTC()); err != nil {
		return err
	}
	return writeJSON(map[string]any{"ok": true, "consent_id": rec.ConsentID, "source_sha256": rec.SourceSHA256})
}

func revoke(args []string) error {
	fs := flag.NewFlagSet("revoke", flag.ExitOnError)
	keyFile := fs.String("key-file", "", "authority key file")
	revFile := fs.String("revocation-file", "", "revocation log path")
	consentID := fs.String("consent-id", "", "consent id to revoke")
	reason := fs.String("reason", "", "reason code")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *keyFile == "" || *revFile == "" || *consentID == "" {
		return errors.New("--key-file, --revocation-file and --consent-id are required")
	}
	auth, err := cloneconsent.LoadAuthority(*keyFile, *revFile)
	if err != nil {
		return err
	}
	if err := auth.Revoke(*consentID, *reason, time.Now().UTC()); err != nil {
		return err
	}
	return writeJSON(map[string]any{"ok": true, "consent_id": *consentID, "revoked": true})
}
