//go:build linux

package desktoprelease

import (
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

const maxPanAppImageBytes = 1536 * 1024 * 1024

// LinuxAppImage is supplied by protected installer policy. Release
// adjuncts can travel beside the image; the signer and expected image digest
// must come from the trusted release selection, outside that directory.
type LinuxAppImage struct {
	AppImage, Signature, TrustedKeyring string
	SignatureSHA512                     string
	SigningFingerprint, SHA512          string
}

type contextArtifactReader struct {
	ctx context.Context
	io.Reader
}

func (r contextArtifactReader) Read(dst []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(dst)
}

func sealReleaseFile(ctx context.Context, path, name string, limit int64) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, errors.New("release path must be absolute")
	}
	sourceFD, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	source := os.NewFile(uintptr(sourceFD), name)
	defer source.Close()
	info, err := source.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > limit {
		return nil, errors.New("invalid release file")
	}
	fd, err := unix.MemfdCreate(name, unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return nil, err
	}
	snapshot := os.NewFile(uintptr(fd), name)
	ok := false
	defer func() {
		if !ok {
			_ = snapshot.Close()
		}
	}()
	size, err := io.Copy(snapshot, io.LimitReader(contextArtifactReader{ctx, source}, limit+1))
	if err != nil || size != info.Size() || size > limit {
		return nil, errors.New("release bytes changed or could not be copied")
	}
	if err := snapshot.Chmod(0o500); err != nil {
		return nil, err
	}
	if _, err := unix.FcntlInt(snapshot.Fd(), unix.F_ADD_SEALS, unix.F_SEAL_SEAL|unix.F_SEAL_WRITE|unix.F_SEAL_GROW|unix.F_SEAL_SHRINK); err != nil {
		return nil, err
	}
	if _, err := snapshot.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	ok = true
	return snapshot, nil
}

// OpenVerified verifies the exact sealed bytes that the kernel will execute.
// Only type-2 AppImages are accepted. The source path cannot be substituted
// between hashing, detached signature verification, and launch.
func (r LinuxAppImage) OpenVerified(ctx context.Context) (*os.File, error) {
	image, err := sealReleaseFile(ctx, r.AppImage, "pan.AppImage", maxPanAppImageBytes)
	if err != nil {
		return nil, err
	}
	if err := r.verify(ctx, image); err != nil {
		_ = image.Close()
		return nil, err
	}
	return image, nil
}

// OpenInstalled verifies a root-owned package below an entirely root-owned
// directory chain. Type-2 AppImage runtimes need an ordinary stable name to
// mount their embedded filesystem. No unprivileged writer can swap a path
// component or bytes between verification and that mount.
func (r LinuxAppImage) OpenInstalled(ctx context.Context) (*os.File, error) {
	if err := protectedInstalledAppImage(r.AppImage); err != nil {
		return nil, err
	}
	fd, err := unix.Open(r.AppImage, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	image := os.NewFile(uintptr(fd), r.AppImage)
	if err := r.verify(ctx, image); err != nil {
		_ = image.Close()
		return nil, err
	}
	opened, err := image.Stat()
	current, currentErr := os.Lstat(r.AppImage)
	if err != nil || currentErr != nil || !os.SameFile(opened, current) {
		_ = image.Close()
		return nil, errors.New("installed Pan image changed during verification")
	}
	return image, nil
}

func protectedInstalledAppImage(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("installed Pan image path must be absolute")
	}
	for name := path; ; name = filepath.Dir(name) {
		var stat unix.Stat_t
		if err := unix.Lstat(name, &stat); err != nil {
			return err
		}
		kind := stat.Mode & unix.S_IFMT
		if stat.Uid != 0 || stat.Mode&0o022 != 0 ||
			(name == path && (kind != unix.S_IFREG || stat.Mode&0o111 == 0 || stat.Mode&0o6222 != 0)) ||
			(name != path && kind != unix.S_IFDIR) {
			return errors.New("installed Pan image path is not protected by the system installer")
		}
		if name == "/" {
			return nil
		}
	}
}

func (r LinuxAppImage) verify(ctx context.Context, image *os.File) error {
	info, err := image.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxPanAppImageBytes {
		return errors.New("invalid release image")
	}
	digest, err := hex.DecodeString(r.SHA512)
	fingerprint := strings.ToUpper(r.SigningFingerprint)
	key, keyErr := hex.DecodeString(fingerprint)
	if err != nil || len(digest) != sha512.Size || keyErr != nil || (len(key) != 20 && len(key) != 32) {
		return errors.New("invalid protected Pan release pin")
	}
	var header [11]byte
	if _, err := image.ReadAt(header[:], 0); err != nil || string(header[:4]) != "\x7fELF" || string(header[8:]) != "AI\x02" {
		return errors.New("invalid Pan AppImage")
	}
	hash := sha512.New()
	if _, err := io.Copy(hash, contextArtifactReader{ctx, image}); err != nil || !bytes.Equal(hash.Sum(nil), digest) {
		return errors.New("Pan installed image does not match the release digest")
	}
	if _, err := image.Seek(0, io.SeekStart); err != nil {
		return err
	}
	signature, err := sealReleaseFile(ctx, r.Signature, "pan.AppImage.asc", 128*1024)
	if err != nil {
		return err
	}
	defer signature.Close()
	if r.SignatureSHA512 != "" {
		expected, err := hex.DecodeString(r.SignatureSHA512)
		hash := sha512.New()
		if err != nil || len(expected) != sha512.Size {
			return errors.New("invalid detached signature digest")
		}
		if _, err := io.Copy(hash, contextArtifactReader{ctx, signature}); err != nil || !bytes.Equal(hash.Sum(nil), expected) {
			return errors.New("detached signature does not match release metadata")
		}
		if _, err = signature.Seek(0, io.SeekStart); err != nil {
			return err
		}
	}
	keyring, err := sealReleaseFile(ctx, r.TrustedKeyring, "pan-release.gpg", 2*1024*1024)
	if err != nil {
		return err
	}
	defer keyring.Close()
	command := exec.CommandContext(ctx, "/usr/bin/gpgv", "--status-fd", "1", "--keyring", "/proc/self/fd/5", "/proc/self/fd/4", "/proc/self/fd/3")
	command.Env = []string{"LANG=C", "HOME=/nonexistent", "PATH=/usr/bin:/bin"}
	command.ExtraFiles = []*os.File{image, signature, keyring}
	status, err := command.Output()
	if err != nil || !panSignerMatches(string(status), fingerprint) {
		return fmt.Errorf("Pan AppImage signature refused by pinned release authority")
	}
	return nil
}

func panSignerMatches(status, fingerprint string) bool {
	for _, line := range strings.Split(status, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 12 && fields[0] == "[GNUPG:]" && fields[1] == "VALIDSIG" &&
			(fields[2] == fingerprint || fields[len(fields)-1] == fingerprint) {
			return true
		}
	}
	return false
}
