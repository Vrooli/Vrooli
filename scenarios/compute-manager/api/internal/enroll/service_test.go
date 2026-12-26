package enroll

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func fixturePublicKey(t *testing.T) (string, string) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), ssh.FingerprintSHA256(key)
}

func TestRenderFirstBootCarriesPublicKeyAndExpiryOnly(t *testing.T) { // [REQ:COMPUTEM-P0-005] [REQ:COMPUTEM-P0-004]
	key, fingerprint := fixturePublicKey(t)
	deadline := time.Date(2026, 9, 3, 22, 0, 0, 0, time.UTC)
	config, err := RenderFirstBoot(key+" personal-device-label", fingerprint, deadline)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(config, key) || !strings.Contains(config, "2026-09-03 22:00:00 UTC") || !strings.Contains(config, "ExecStart=/sbin/shutdown -h now") || strings.Contains(config, "personal-device-label") {
		t.Fatal("invalid first boot configuration")
	}
	for _, tc := range []struct {
		key, fp  string
		deadline time.Time
	}{
		{key, "", deadline}, {key, "SHA256:different", deadline}, {key, fingerprint, time.Time{}},
		{"ssh-ed25519 AAAATEST", fingerprint, deadline}, {"command=\"true\" " + key, fingerprint, deadline},
		{key + "\n" + key, fingerprint, deadline},
	} {
		if script, err := RenderFirstBoot(tc.key, tc.fp, tc.deadline); err == nil || script != "" {
			t.Error("invalid authorization returned a script")
		}
	}
}
