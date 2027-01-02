package enroll

import (
	"crypto/ed25519"
	"crypto/rand"
	"strings"
	"testing"

	"github.com/vrooli/platform-go/nodestate"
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

func TestFirstBootLetsInOnlyBridge(t *testing.T) {
	key, fingerprint := fixturePublicKey(t)
	script, err := FirstBoot(key+" personal-device-label", fingerprint)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "key='"+key+"'\n") || strings.Contains(script, "personal-device-label") {
		t.Fatalf("script %q", script)
	}
	agent := nodestate.DefaultStateDir("linux", "/root", func(string) string { return "" }) + "/files"
	if !strings.Contains(script, "ln -s '"+agent+"' '/root/Files'\n") {
		t.Fatalf("a person does not find the folder that is copied: %s", script)
	}
	for name, tc := range map[string]struct{ key, fingerprint string }{
		"no fingerprint":      {key, ""},
		"another fingerprint": {key, "SHA256:different"},
		"not a key":           {"ssh-ed25519 AAAATEST", fingerprint},
		"a key with options":  {`command="true" ` + key, fingerprint},
		"two keys":            {key + "\n" + key, fingerprint},
		"a quote":             {key + "'; reboot; '", fingerprint + "x"},
	} {
		if script, err := FirstBoot(tc.key, tc.fingerprint); err == nil || script != "" {
			t.Errorf("%s returned a script", name)
		}
	}
}
