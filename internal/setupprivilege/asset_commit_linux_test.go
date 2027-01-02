//go:build linux

package setupprivilege

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateA2AssetRequestPinsTokenAndCapacity(t *testing.T) {
	valid := A2AssetReceipt{
		ChecksumFingerprint: "0123456789012345678901234567890123456789",
		ChecksumFileSHA256:  strings.Repeat("a", 64),
		SignatureFileSHA256: strings.Repeat("b", 64),
		DestinationDevice:   1,
		StagingDevice:       2,
		FreeBytesBefore:     a2ReserveBytes,
		StagingFreeBytes:    1,
		ReserveBytes:        a2ReserveBytes,
		GrowthLimitBytes:    a2GrowthLimitBytes,
	}
	if err := validateA2AssetRequest(strings.Repeat("a", 32), valid); err != nil {
		t.Fatalf("valid A2 commit metadata rejected: %v", err)
	}
	for _, tc := range []struct {
		name   string
		token  string
		change func(*A2AssetReceipt)
	}{
		{name: "path-like token", token: "../../etc/passwd"},
		{name: "wrong growth limit", token: strings.Repeat("a", 32), change: func(r *A2AssetReceipt) { r.GrowthLimitBytes++ }},
		{name: "malformed checksum", token: strings.Repeat("a", 32), change: func(r *A2AssetReceipt) { r.ChecksumFileSHA256 = "arbitrary" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := valid
			if tc.change != nil {
				tc.change(&candidate)
			}
			if err := validateA2AssetRequest(tc.token, candidate); err == nil {
				t.Fatal("invalid A2 asset commit metadata accepted")
			}
		})
	}
}

func TestA2StagingRejectsWrongOwnerAndSymlinks(t *testing.T) {
	root := t.TempDir()
	token := strings.Repeat("a", 32)
	directory := filepath.Join(root, a2StagePrefix+token)
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Getuid())
	if _, err := openA2StageDirectory(root, token, uid+1); err == nil {
		t.Fatal("staging directory with the wrong owner was accepted")
	}
	linkRoot := t.TempDir()
	if err := os.Symlink(directory, filepath.Join(linkRoot, a2StagePrefix+token)); err != nil {
		t.Fatal(err)
	}
	if _, err := openA2StageDirectory(linkRoot, token, uid); err == nil {
		t.Fatal("symlink staging directory was accepted")
	}
	if err := os.Symlink(filepath.Join(root, "not-an-image"), filepath.Join(directory, a2Images[0].name)); err != nil {
		t.Fatal(err)
	}
	stage, err := openA2StageDirectory(root, token, uid)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	if _, err := openStagedA2Images(stage, uid); err == nil {
		t.Fatal("symlink staged image was accepted")
	}
}

func TestA2DigestMismatchDoesNotWriteDestination(t *testing.T) {
	output := t.TempDir()
	content := []byte("tampered staged image")
	path := filepath.Join(t.TempDir(), "staged.img")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	input, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	want := sha256.Sum256([]byte("approved image"))
	image := a2Image{name: "fixture.img", digest: hex.EncodeToString(want[:])}
	if err := installA2Image(context.Background(), input, output, image); err == nil {
		t.Fatal("mismatched staged digest was accepted")
	}
	if _, err := os.Lstat(filepath.Join(output, image.name)); !os.IsNotExist(err) {
		t.Fatalf("destination after digest mismatch: %v", err)
	}
}

func TestA2CommitRerunVerifiesAlreadyInstalledImagesWithoutStaging(t *testing.T) {
	stageRoot, output := t.TempDir(), t.TempDir()
	token := strings.Repeat("a", 32)
	stagePath := filepath.Join(stageRoot, a2StagePrefix+token)
	if err := os.Mkdir(stagePath, 0o700); err != nil {
		t.Fatal(err)
	}
	stage, err := openA2StageDirectory(stageRoot, token, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	staged, err := openStagedA2Images(stage, uint32(os.Getuid()))
	if err != nil {
		t.Fatal(err)
	}
	if len(staged) != 0 {
		t.Fatalf("empty retry stage returned %d files, want none", len(staged))
	}

	content := []byte("already installed pinned image")
	digest := sha256.Sum256(content)
	image := a2Image{name: "fixture.img", digest: hex.EncodeToString(digest[:])}
	destination := filepath.Join(output, image.name)
	if err := os.WriteFile(destination, content, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := installA2Image(context.Background(), staged[image.name], output, image); err != nil {
		t.Fatalf("verify existing pinned image on empty stage: %v", err)
	}

	if err := os.Chmod(destination, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("changed after prior setup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := installA2Image(context.Background(), staged[image.name], output, image); err == nil {
		t.Fatal("empty-stage retry accepted a destination with a non-pinned digest")
	}
}

func TestA2InvokingUIDMustMatchSudoIdentity(t *testing.T) {
	if _, err := checkedA2InvokingUID("operator", 1000, "1000"); err != nil {
		t.Fatalf("matching sudo identity rejected: %v", err)
	}
	for _, tc := range []struct {
		name     string
		account  string
		sudoUID  int
		passwdID string
	}{
		{name: "mismatch", account: "operator", sudoUID: 1000, passwdID: "1001"},
		{name: "root", account: "root", sudoUID: 0, passwdID: "0"},
		{name: "no name", account: "", sudoUID: 1000, passwdID: "1000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := checkedA2InvokingUID(tc.account, tc.sudoUID, tc.passwdID); err == nil {
				t.Fatal("invalid sudo identity accepted")
			}
		})
	}
}
