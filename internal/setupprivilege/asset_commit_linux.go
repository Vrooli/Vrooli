//go:build linux

package setupprivilege

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/tuning"
)

const (
	a2StagePrefix       = "vrooli-setup-assets-"
	a2OutputDirectory   = "/var/lib/vm"
	a2ReceiptPath       = "/var/lib/vm/qemu-image-setup-receipt.json"
	a2PlanReference     = "scenarios/compute-manager/.vrooli/setup-assets.json"
	a2ReserveBytes      = uint64(120_000_000_000)
	a2GrowthLimitBytes  = uint64(25_000_000_000)
	a2ImageLimitBytes   = uint64(734_003_200)
	a2MetadataAllowance = uint64(64 * 1024)
)

type a2Image struct {
	name, digest, os, arch, source string
}

var a2Images = []a2Image{
	{"ubuntu-24.04-server-cloudimg-amd64.img", "04e8f2461a16a44e78a370284471f29616cdd9baf1893df25807b71f985b6c94", "ubuntu-24.04", "amd64", "https://cloud-images.ubuntu.com/releases/noble/release-20261017/ubuntu-24.04-server-cloudimg-amd64.img"},
	{"ubuntu-24.04-server-cloudimg-arm64.img", "50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e", "ubuntu-24.04", "arm64", "https://cloud-images.ubuntu.com/releases/noble/release-20261017/ubuntu-24.04-server-cloudimg-arm64.img"},
}

type a2ImageRecord struct {
	Path       string `json:"path"`
	SHA256     string `json:"sha256"`
	OS         string `json:"os"`
	Arch       string `json:"arch"`
	SourceURL  string `json:"source_url"`
	RecordedAt string `json:"recorded_at"`
}

type a2Receipt struct {
	Version                int             `json:"version"`
	Plan                   string          `json:"plan"`
	RecordedAt             string          `json:"recorded_at"`
	ChecksumSignature      string          `json:"checksum_signature"`
	ChecksumURL            string          `json:"checksum_url"`
	ChecksumFileSHA256     string          `json:"checksum_file_sha256"`
	SignatureFileSHA256    string          `json:"signature_file_sha256"`
	Images                 []a2ImageRecord `json:"images"`
	HostTools              []a2HostTool    `json:"host_tools"`
	DestinationFilesystem  string          `json:"destination_filesystem"`
	DestinationDevice      uint64          `json:"destination_device_id"`
	StagingDevice          uint64          `json:"staging_device_id"`
	FreeBytesBefore        uint64          `json:"free_bytes_before"`
	FreeBytesAfterImages   uint64          `json:"free_bytes_after_images_before_receipt"`
	StagingFreeBytesBefore uint64          `json:"staging_free_bytes_before"`
	HostToolGrowthBytes    uint64          `json:"host_tool_growth_bytes"`
	ImageStagingBytes      uint64          `json:"image_staging_bytes"`
	ImageFinalBytes        uint64          `json:"image_final_bytes"`
	PeakGrowthBytes        uint64          `json:"peak_growth_bytes"`
	ReserveBytes           uint64          `json:"reserve_bytes"`
	GrowthLimitBytes       uint64          `json:"growth_limit_bytes"`
}

type a2HostTool struct {
	Name           string   `json:"name"`
	PackageManager string   `json:"package_manager"`
	Package        string   `json:"package"`
	Command        []string `json:"command"`
}

// RunSystemA2AssetCommit is the only root-side A2 asset writer. Its protocol
// accepts a random staging token and measured metadata; paths, image identities,
// commands, and receipt bytes remain fixed or are constructed here.
func RunSystemA2AssetCommit(ctx context.Context, token string, metadata A2AssetReceipt) error {
	if err := validateA2AssetRequest(token, metadata); err != nil {
		return err
	}
	uid, _, ok := hostreqkit.InvokingUserIDs()
	account := hostreqkit.InvokingUser()
	if !ok || uid <= 0 || account == "" {
		return errors.New("cannot resolve authoritative sudo identity for A2 asset commit")
	}
	identity, err := user.Lookup(account)
	if err != nil {
		return fmt.Errorf("resolve invoking setup user for A2 asset commit: %w", err)
	}
	resolvedUID, err := checkedA2InvokingUID(account, uid, identity.Uid)
	if err != nil {
		return errors.New("SUDO_UID does not match the invoking setup user's passwd identity")
	}
	if err := validateA2TmpRoot("/tmp"); err != nil {
		return err
	}
	return runA2AssetCommitAt(ctx, token, metadata, "/tmp", a2OutputDirectory, a2ReceiptPath, resolvedUID)
}

func checkedA2InvokingUID(account string, sudoUID int, passwdUID string) (uint32, error) {
	resolved, err := strconv.Atoi(passwdUID)
	if err != nil || account == "" || sudoUID <= 0 || resolved != sudoUID {
		return 0, errors.New("SUDO_UID does not match the invoking setup user's passwd identity")
	}
	return uint32(sudoUID), nil
}

func validateA2AssetRequest(token string, metadata A2AssetReceipt) error {
	if !validA2StageToken(token) {
		return errors.New("invalid A2 asset staging token")
	}
	if err := validateA2AssetReceipt(metadata); err != nil {
		return err
	}
	if metadata.ReserveBytes != a2ReserveBytes || metadata.GrowthLimitBytes != a2GrowthLimitBytes {
		return errors.New("A2 asset capacity limits do not match the approved plan")
	}
	return nil
}

func runA2AssetCommitAt(ctx context.Context, token string, metadata A2AssetReceipt, stageRoot, outputDirectory, receiptPath string, ownerUID uint32) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	stage, err := openA2StageDirectory(stageRoot, token, ownerUID)
	if err != nil {
		return err
	}
	defer stage.Close()
	if err := ensureA2OutputDirectory(outputDirectory); err != nil {
		return err
	}
	destinationDevice, err := deviceID(outputDirectory)
	if err != nil {
		return err
	}
	stageDevice, err := deviceIDForFile(stage)
	if err != nil {
		return err
	}
	if destinationDevice != metadata.DestinationDevice || stageDevice != metadata.StagingDevice {
		return errors.New("stop: output or staging filesystem identity changed after review")
	}
	stageFreeBefore, err := freeBytesForFile(stage)
	if err != nil {
		return err
	}
	if stageFreeBefore == 0 {
		return errors.New("stop: staging filesystem has no free capacity")
	}
	stagedFiles, err := openStagedA2Images(stage, ownerUID)
	if err != nil {
		return err
	}
	defer func() {
		for _, file := range stagedFiles {
			_ = file.Close()
		}
	}()
	var stagedBytes uint64
	for _, image := range a2Images {
		file := stagedFiles[image.name]
		if file == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, statErr := file.Stat()
		if statErr != nil {
			return statErr
		}
		stagedBytes += uint64(info.Size())
	}
	freeBeforeCopy, err := freeBytes(outputDirectory)
	if err != nil {
		return err
	}
	copyBytes := stagedBytes + a2MetadataAllowance
	if freeBeforeCopy < copyBytes || freeBeforeCopy-copyBytes < metadata.ReserveBytes {
		return errors.New("stop: destination filesystem would fall below the approved reserve during peak copy")
	}
	peak := metadata.HostToolGrowthBytes + stagedBytes + stagedBytes + a2MetadataAllowance
	if peak > metadata.GrowthLimitBytes {
		return errors.New("stop: A2 peak growth exceeds the approved cap")
	}
	for _, image := range a2Images {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := installA2Image(ctx, stagedFiles[image.name], outputDirectory, image); err != nil {
			return err
		}
	}
	freeAfter, err := freeBytes(outputDirectory)
	if err != nil {
		return err
	}
	if freeAfter < metadata.ReserveBytes {
		return errors.New("stop: output filesystem fell below the approved reserve after image writes")
	}
	actualPeak := positiveDelta(metadata.FreeBytesBefore, freeAfter)
	if metadata.DestinationDevice != metadata.StagingDevice {
		stageFreeAfter, err := freeBytesForFile(stage)
		if err != nil {
			return err
		}
		actualPeak += positiveDelta(metadata.StagingFreeBytes, stageFreeAfter)
	}
	actualPeak += a2MetadataAllowance
	if actualPeak > peak {
		peak = actualPeak
	}
	if peak > metadata.GrowthLimitBytes {
		return errors.New("stop: observed A2 peak growth exceeds the approved cap")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	images := make([]a2ImageRecord, 0, len(a2Images))
	for _, image := range a2Images {
		images = append(images, a2ImageRecord{Path: filepath.Join(outputDirectory, image.name), SHA256: image.digest, OS: image.os, Arch: image.arch, SourceURL: image.source, RecordedAt: now})
	}
	receipt := a2Receipt{
		Version: 1, Plan: a2PlanReference, RecordedAt: now,
		ChecksumSignature:  "gpgv-validsig:" + metadata.ChecksumFingerprint,
		ChecksumURL:        "https://cloud-images.ubuntu.com/releases/noble/release-20261017/SHA256SUMS",
		ChecksumFileSHA256: strings.ToLower(metadata.ChecksumFileSHA256), SignatureFileSHA256: strings.ToLower(metadata.SignatureFileSHA256),
		Images: images, HostTools: []a2HostTool{
			{Name: "qemu", PackageManager: "apt", Package: "qemu-system-x86", Command: []string{"apt-get", "install", "-y", "qemu-system-x86"}},
			{Name: "qemu-arm", PackageManager: "apt", Package: "qemu-system-arm", Command: []string{"apt-get", "install", "-y", "qemu-system-arm"}},
			{Name: "cloud-localds", PackageManager: "apt", Package: "cloud-image-utils", Command: []string{"apt-get", "install", "-y", "cloud-image-utils"}},
		},
		DestinationFilesystem: outputDirectory, DestinationDevice: destinationDevice, StagingDevice: stageDevice,
		FreeBytesBefore: metadata.FreeBytesBefore, FreeBytesAfterImages: freeAfter, StagingFreeBytesBefore: metadata.StagingFreeBytes,
		HostToolGrowthBytes: metadata.HostToolGrowthBytes, ImageStagingBytes: stagedBytes, ImageFinalBytes: stagedBytes,
		PeakGrowthBytes: peak, ReserveBytes: metadata.ReserveBytes, GrowthLimitBytes: metadata.GrowthLimitBytes,
	}
	return writeA2ReceiptAtomic(receiptPath, receipt)
}

func openStagedA2Images(stage *os.File, ownerUID uint32) (map[string]*os.File, error) {
	opened := make(map[string]*os.File, len(a2Images))
	for _, image := range a2Images {
		fd, err := syscall.Openat(int(stage.Fd()), image.name, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
		if errors.Is(err, syscall.ENOENT) {
			continue
		}
		if err != nil {
			closeA2Files(opened)
			return nil, fmt.Errorf("open staged A2 image %s safely: %w", image.name, err)
		}
		file := os.NewFile(uintptr(fd), image.name)
		info, statErr := file.Stat()
		if statErr != nil || !info.Mode().IsRegular() || info.Size() <= 0 || uint64(info.Size()) > a2ImageLimitBytes || !ownedBy(info, ownerUID) {
			_ = file.Close()
			closeA2Files(opened)
			return nil, fmt.Errorf("staged A2 image %s is not a bounded regular file owned by the invoking user", image.name)
		}
		opened[image.name] = file
	}
	return opened, nil
}

func openA2StageDirectory(stageRoot, token string, ownerUID uint32) (*os.File, error) {
	if !validA2StageToken(token) {
		return nil, errors.New("invalid A2 asset staging token")
	}
	path := filepath.Join(stageRoot, a2StagePrefix+token)
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_DIRECTORY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open A2 staging directory safely: %w", err)
	}
	stage := os.NewFile(uintptr(fd), path)
	info, err := stage.Stat()
	if err != nil {
		_ = stage.Close()
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&tuning.PermGroupAndOtherMask != 0 || !ownedBy(info, ownerUID) {
		_ = stage.Close()
		return nil, errors.New("A2 staging directory must be a private directory owned by the invoking user")
	}
	return stage, nil
}

func validateA2TmpRoot(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect fixed A2 temporary root: %w", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || stat.Uid != 0 || info.Mode().Perm() != os.ModePerm || info.Mode()&os.ModeSticky == 0 {
		return errors.New("fixed A2 temporary root must be a root-owned sticky directory")
	}
	return nil
}

func closeA2Files(files map[string]*os.File) {
	for _, file := range files {
		_ = file.Close()
	}
}

func installA2Image(ctx context.Context, input *os.File, outputDirectory string, image a2Image) error {
	destination := filepath.Join(outputDirectory, image.name)
	if input == nil {
		return verifyA2Destination(destination, image)
	}
	temporary, err := os.CreateTemp(outputDirectory, ".vrooli-a2-image-*.tmp")
	if err != nil {
		return fmt.Errorf("create root-owned A2 image staging file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	hasher := sha256.New()
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		_ = temporary.Close()
		return err
	}
	written, copyErr := io.Copy(io.MultiWriter(temporary, hasher), io.LimitReader(contextReader{ctx: ctx, reader: input}, int64(a2ImageLimitBytes)+1))
	if copyErr != nil {
		_ = temporary.Close()
		return copyErr
	}
	if written <= 0 || uint64(written) > a2ImageLimitBytes || hex.EncodeToString(hasher.Sum(nil)) != image.digest {
		_ = temporary.Close()
		return fmt.Errorf("staged image %s failed its pinned SHA-256 check", image.name)
	}
	if err := ctx.Err(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(tuning.PermReadOnlyFile); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Link(temporaryPath, destination); err != nil {
		if errors.Is(err, os.ErrExist) {
			return verifyA2Destination(destination, image)
		}
		return fmt.Errorf("install pinned image %s without replacement: %w", image.name, err)
	}
	return nil
}

func verifyA2Destination(path string, image a2Image) error {
	info, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("inspect pinned image destination %s: %w", path, err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() < 0 || uint64(info.Size()) > a2ImageLimitBytes {
		return fmt.Errorf("pinned image destination %s is not a regular file", path)
	}
	digest, err := hashFileNoFollow(path)
	if err != nil || digest != image.digest {
		return fmt.Errorf("destination exists with a non-pinned digest; refusing to replace %s", path)
	}
	return nil
}

func hashFileNoFollow(path string) (string, error) {
	fd, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_CLOEXEC|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

func ensureA2OutputDirectory(path string) error {
	for _, component := range []string{"/var", "/var/lib", path} {
		info, err := os.Lstat(component)
		if errors.Is(err, os.ErrNotExist) && component == path {
			if err := os.Mkdir(component, tuning.PermDir); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			info, err = os.Lstat(component)
		}
		if err != nil {
			return fmt.Errorf("inspect fixed A2 output directory %s: %w", component, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || !ownedBy(info, 0) || info.Mode().Perm()&tuning.PermGroupAndOtherWriteMask != 0 {
			return fmt.Errorf("fixed A2 output directory component %s is not a real directory", component)
		}
	}
	return nil
}

func deviceID(path string) (uint64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, errors.New("filesystem identity is unavailable")
	}
	return uint64(stat.Dev), nil
}

func deviceIDForFile(file *os.File) (uint64, error) {
	var stat syscall.Stat_t
	if err := syscall.Fstat(int(file.Fd()), &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Dev), nil
}

func freeBytes(path string) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(path, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func freeBytesForFile(file *os.File) (uint64, error) {
	var stat syscall.Statfs_t
	if err := syscall.Fstatfs(int(file.Fd()), &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * uint64(stat.Bsize), nil
}

func ownedBy(info os.FileInfo, uid uint32) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uid
}

func positiveDelta(before, after uint64) uint64 {
	if before > after {
		return before - after
	}
	return 0
}

func writeA2ReceiptAtomic(path string, receipt a2Receipt) error {
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return err
	}
	directory := filepath.Dir(path)
	if err := ensureA2OutputDirectory(directory); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(directory, ".qemu-image-receipt-*.tmp")
	if err != nil {
		return err
	}
	tmp := temporary.Name()
	defer os.Remove(tmp)
	if _, err := temporary.Write(append(data, '\n')); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(tuning.PermReadOnlyFile); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular()) {
		return errors.New("existing A2 receipt path is not a regular file")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(tmp, path)
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}
