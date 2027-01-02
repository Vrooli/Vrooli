package assets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/tuning"
)

func remoteSize(ctx context.Context, source string) (uint64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", "bytes=0-0")
	client := secureClient()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent {
		return 0, fmt.Errorf("range probe returned HTTP %d", resp.StatusCode)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 2))
	parts := strings.Split(resp.Header.Get("Content-Range"), "/")
	if len(parts) != 2 {
		return 0, fmt.Errorf("range probe returned no total content length")
	}
	return strconv.ParseUint(parts[1], 10, 64)
}

func secureClient() *http.Client {
	return &http.Client{Timeout: 20 * time.Minute, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" || req.URL.Host != "cloud-images.ubuntu.com" {
			return fmt.Errorf("refusing off-origin redirect to %s", req.URL)
		}
		if len(via) >= 4 {
			return fmt.Errorf("too many redirects")
		}
		return nil
	}}
}

func fetchAndVerifySums(ctx context.Context, plan Plan) (verifiedChecksumMetadata, error) {
	tmp, err := os.MkdirTemp("", "vrooli-setup-assets-metadata-")
	if err != nil {
		return verifiedChecksumMetadata{}, err
	}
	defer os.RemoveAll(tmp)
	sumsPath, sigPath := filepath.Join(tmp, "SHA256SUMS"), filepath.Join(tmp, "SHA256SUMS.gpg")
	if err := downloadBounded(ctx, plan.ChecksumURL, sumsPath, 1<<20); err != nil {
		return verifiedChecksumMetadata{}, err
	}
	if err := downloadBounded(ctx, plan.SignatureURL, sigPath, 64<<10); err != nil {
		return verifiedChecksumMetadata{}, err
	}
	out, err := exec.CommandContext(ctx, "gpgv", "--status-fd=1", "--keyring", plan.KeyringPath, sigPath, sumsPath).CombinedOutput()
	if err != nil {
		return verifiedChecksumMetadata{}, fmt.Errorf("gpgv: %s: %w", strings.TrimSpace(string(out)), err)
	}
	fingerprint := ""
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "[GNUPG:]" && fields[1] == "VALIDSIG" {
			fingerprint = strings.ToUpper(fields[2])
			break
		}
	}
	if fingerprint == "" {
		return verifiedChecksumMetadata{}, fmt.Errorf("gpgv returned success without a VALIDSIG fingerprint")
	}
	data, err := os.ReadFile(sumsPath)
	if err != nil {
		return verifiedChecksumMetadata{}, err
	}
	signatureData, err := os.ReadFile(sigPath)
	if err != nil {
		return verifiedChecksumMetadata{}, err
	}
	sumDigest := sha256.Sum256(data)
	sigDigest := sha256.Sum256(signatureData)
	checksums := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		checksums[filepath.Base(name)] = strings.ToLower(fields[0])
	}
	return verifiedChecksumMetadata{
		checksums: checksums, fingerprint: fingerprint,
		checksumSHA256: hex.EncodeToString(sumDigest[:]), signatureSHA256: hex.EncodeToString(sigDigest[:]),
	}, nil
}

func downloadBounded(ctx context.Context, source, destination string, max uint64) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return err
	}
	resp, err := secureClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s returned HTTP %d", source, resp.StatusCode)
	}
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, tuning.PermSecret)
	if err != nil {
		return err
	}
	written, copyErr := io.Copy(file, io.LimitReader(resp.Body, int64(max)+1))
	closeErr := file.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if uint64(written) > max {
		return fmt.Errorf("download exceeded %d-byte limit", max)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func validSHA256(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

func validFingerprint(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}
