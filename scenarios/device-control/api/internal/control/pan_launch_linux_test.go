//go:build linux

package control

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/targetmodel"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktophelper"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/desktoprelease"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/testutil"
	"golang.org/x/sys/unix"
)

func TestVerifiedPanLaunchUsesExactSignedBytesAndPrivateProcessChannel(t *testing.T) {
	for _, tool := range []string{"cc", "gpg", "gpgconf", "gpgv"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " unavailable")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	stage := testutil.SocketDir(t)
	gnupg := filepath.Join(stage, "gnupg")
	require.NoError(t, os.Mkdir(gnupg, 0o700))
	t.Cleanup(func() { _ = exec.Command("/usr/bin/gpgconf", "--homedir", gnupg, "--kill", "gpg-agent").Run() })
	gpg := func(args ...string) []byte {
		t.Helper()
		args = append([]string{"--homedir", gnupg, "--batch"}, args...)
		output, err := exec.CommandContext(ctx, "/usr/bin/gpg", args...).CombinedOutput()
		require.NoError(t, err, string(output))
		return output
	}
	gpg("--pinentry-mode", "loopback", "--passphrase", "", "--quick-generate-key", "Pan fixture", "ed25519", "sign", "1d")
	fingerprint := ""
	for _, line := range strings.Split(string(gpg("--with-colons", "--list-keys")), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) > 9 && fields[0] == "fpr" {
			fingerprint = fields[9]
			break
		}
	}
	require.Len(t, fingerprint, 40)
	keyring := filepath.Join(stage, "trusted.gpg")
	gpg("--output", keyring, "--export", fingerprint)
	source := filepath.Join(stage, "app.c")
	// A test executable stands in for the AppImage app runtime. The native
	// package fixture separately exercises an actual AppImage and Electron.
	require.NoError(t, os.WriteFile(source, []byte(`
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
int main(int argc, char **argv) {
  if (argc != 2 || strcmp(argv[1], "--vrooli-pan-insertion-fd=3")) return 10;
  if (getenv("NODE_OPTIONS") || getenv("LD_PRELOAD")) return 11;
  const char *select = "{\"id\":1,\"op\":\"select\"}\n";
  if (write(3, select, strlen(select)) != strlen(select)) return 12;
  char reply[2048] = {0};
  if (read(3, reply, sizeof(reply)-1) <= 0 || !strstr(reply, "\"ok\":true")) return 13;
  if (!strstr(reply, "12345678-1234-4234-8234-123456789abc")) return 14;
  const char *insert = "{\"id\":2,\"op\":\"insert\",\"selectionId\":\"12345678-1234-4234-8234-123456789abc\",\"text\":\"approved fixture bytes\"}\n";
  if (write(3, insert, strlen(insert)) != strlen(insert)) return 15;
  memset(reply, 0, sizeof(reply));
  if (read(3, reply, sizeof(reply)-1) <= 0 || !strstr(reply, "\"inserted\"")) return 16;
  return 0;
}
`), 0o600))
	image := filepath.Join(stage, "Pan.AppImage")
	output, err := exec.CommandContext(ctx, "cc", "-o", image, source).CombinedOutput()
	require.NoError(t, err, string(output))
	body, err := os.ReadFile(image)
	require.NoError(t, err)
	copy(body[8:11], []byte("AI\x02"))
	require.NoError(t, os.WriteFile(image, body, 0o700))
	signature := image + ".asc"
	gpg("--local-user", fingerprint, "--armor", "--detach-sign", "--output", signature, image)
	checksum := sha512.Sum512(body)
	pin := desktoprelease.LinuxAppImage{AppImage: image, Signature: signature, TrustedKeyring: keyring, SigningFingerprint: fingerprint, SHA512: hex.EncodeToString(checksum[:])}

	signatureBody, err := os.ReadFile(signature)
	require.NoError(t, err)
	signatureDigest := sha512.Sum512(signatureBody)
	row := map[string]string{
		"artifact": filepath.Base(image), "signature": filepath.Base(signature), "platform": "linux",
		"architecture": "x64", "sha512": pin.SHA512, "signature_sha512": hex.EncodeToString(signatureDigest[:]),
	}
	metadataPath := filepath.Join(stage, "linux-update-metadata.json")
	writeMetadata := func(rows ...map[string]string) {
		t.Helper()
		data, err := json.Marshal(map[string]any{
			"schema_version": "vrooli.linux-update-metadata.v1", "platform": "linux",
			"version": "0.0.1", "channel": "stable", "artifacts": rows,
		})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(metadataPath, data, 0o600))
	}
	writeMetadata(row)
	selection := desktoprelease.PanEnrollmentSelection{
		ReleaseID: "fixture-release", Version: "0.0.1", Architecture: "x64", Channel: "stable",
		LinuxAppImage: pin, MetadataPath: metadataPath,
	}
	receipt, err := selection.Verify(ctx)
	require.NoError(t, err)
	require.Equal(t, "candidate_verified", receipt.Status)
	selection.Installed = true
	_, err = selection.Verify(ctx)
	require.ErrorContains(t, err, "not protected by the system installer")
	selection.Installed = false
	writeMetadata(row, row)
	_, err = selection.Verify(ctx)
	require.ErrorContains(t, err, "ambiguous")
	row["signature_sha512"] = strings.Repeat("0", 128)
	writeMetadata(row)
	_, err = selection.Verify(ctx)
	require.ErrorContains(t, err, "detached signature does not match")
	row["signature_sha512"] = hex.EncodeToString(signatureDigest[:])
	row["architecture"], selection.Architecture = "arm64", "arm64"
	writeMetadata(row)
	_, err = selection.Verify(ctx)
	require.ErrorContains(t, err, "ELF architecture does not match")
	row["architecture"], selection.Architecture, selection.Channel = "x64", "x64", "beta"
	writeMetadata(row)
	_, err = selection.Verify(ctx)
	require.ErrorContains(t, err, "does not match the selected release")

	wrong := pin
	wrong.SigningFingerprint = strings.Repeat("1", 40)
	_, err = wrong.OpenVerified(ctx)
	require.ErrorContains(t, err, "signature refused")
	wrong.SHA512 = strings.Repeat("0", 128)
	_, err = wrong.OpenVerified(ctx)
	require.ErrorContains(t, err, "release digest")

	sealed, err := pin.OpenVerified(ctx)
	require.NoError(t, err)
	_, err = sealed.WriteAt([]byte("tamper"), 32)
	require.ErrorIs(t, err, unix.EPERM)
	defer sealed.Close()
	_, err = pin.OpenInstalled(ctx)
	require.ErrorContains(t, err, "not protected by the system installer")

	svc, _ := testService(t)
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	surface := targetmodel.SurfaceRef{Target: targetmodel.TargetRef{OwnerScenario: "vrooli-bridge", ResourceID: "host", HostNodeID: "host"}, OwnerScenario: "device-control", SurfaceID: "desktop"}
	owner, err := NewLocalDesktopAdmission(svc, key, "fake", surface, func(context.Context) (desktophelper.Registration, error) {
		return desktophelper.Registration{Surface: surface, HelperID: "helper", SessionID: "x11", Epoch: 1}, nil
	})
	require.NoError(t, err)
	helper := &fixturePanHelper{id: "12345678-1234-4234-8234-123456789abc"}
	rpc := &desktopOwnerRPC{owner: owner, helper: helper, refresh: make(chan chan error)}
	go func() {
		for {
			select {
			case reply := <-rpc.refresh:
				reply <- nil
			case <-ctx.Done():
				return
			}
		}
	}()
	t.Setenv("NODE_OPTIONS", "--eval=fixture-forbidden")
	require.NoError(t, rpc.launchPanImage(ctx, sealed, panLaunchSession{Home: stage}))
	require.Equal(t, []string{"approved fixture bytes"}, helper.inserted)
	require.Equal(t, 1, helper.stops)
	require.Empty(t, svc.ListLiveSessions())
}
