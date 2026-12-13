package buildrepair

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	platform "github.com/vrooli/platform-go"
)

func appendVerifiedChecksumLines(path string, current []byte, additions []string) (bool, error) {
	if info, err := os.Lstat(path); err == nil && !info.Mode().IsRegular() {
		return false, fmt.Errorf("refusing checksum write through non-regular go.sum path %s", path)
	} else if err != nil && !os.IsNotExist(err) {
		return false, err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o644)
	if err != nil {
		return false, err
	}
	openedInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return false, err
	}
	if currentPath, statErr := os.Stat(path); statErr != nil || !os.SameFile(openedInfo, currentPath) {
		file.Close()
		return false, errors.Join(errors.New("go.sum was replaced while opening for append"), statErr)
	}
	reader, err := os.Open(path)
	if err != nil {
		file.Close()
		return false, err
	}
	readInfo, err := reader.Stat()
	if err != nil || !os.SameFile(openedInfo, readInfo) {
		reader.Close()
		file.Close()
		return false, errors.Join(errors.New("go.sum changed identity while reading before append"), err)
	}
	actual, err := io.ReadAll(reader)
	reader.Close()
	if err != nil {
		file.Close()
		return false, err
	}
	if !bytes.HasPrefix(actual, current) {
		file.Close()
		return false, errors.New("go.sum bytes changed while checksum recovery was staging")
	}
	missing := make([]string, 0, len(additions))
	currentLines := checksumLines(actual)
	for _, line := range additions {
		if !currentLines[line] {
			missing = append(missing, line)
		}
	}
	if len(missing) == 0 {
		file.Close()
		return false, nil
	}
	var payload bytes.Buffer
	if len(actual) > 0 {
		// A leading newline remains a separator even if a noncooperating
		// writer appends after our read but before this O_APPEND write.
		payload.WriteByte('\n')
	}
	for _, line := range missing {
		payload.WriteString(line)
		payload.WriteByte('\n')
	}
	start := openedInfo.Size()
	written, writeErr := writeChecksumAppend(file, payload.Bytes())
	invalidCount := written < 0 || written > payload.Len()
	if invalidCount {
		writeErr = errors.New("checksum append writer returned an invalid byte count")
		written = 0
	}
	if writeErr == nil && written != payload.Len() {
		writeErr = io.ErrShortWrite
	}
	if writeErr != nil {
		rolledBack := written > 0 && rollbackChecksumAppend(path, file, openedInfo, start, payload.Bytes()[:written])
		file.Close()
		return invalidCount || written > 0 && !rolledBack, writeErr
	}
	if err := file.Sync(); err != nil {
		rolledBack := rollbackChecksumAppend(path, file, openedInfo, start, payload.Bytes()[:written])
		file.Close()
		return !rolledBack, err
	}
	if currentPath, statErr := os.Stat(path); statErr != nil || !os.SameFile(openedInfo, currentPath) {
		file.Close()
		return true, errors.Join(errors.New("go.sum was replaced during checksum append"), statErr)
	}
	if err := file.Close(); err != nil {
		return true, err
	}
	return true, nil
}

func rollbackChecksumAppend(path string, file *os.File, openedInfo os.FileInfo, start int64, suffix []byte) bool {
	currentPath, err := os.Stat(path)
	if err != nil || !os.SameFile(openedInfo, currentPath) {
		return false
	}
	info, err := file.Stat()
	if err != nil || info.Size() != start+int64(len(suffix)) {
		return false
	}
	reader, err := os.Open(path)
	if err != nil {
		return false
	}
	defer reader.Close()
	readInfo, err := reader.Stat()
	if err != nil || !os.SameFile(openedInfo, readInfo) {
		return false
	}
	actual := make([]byte, len(suffix))
	if _, err := reader.ReadAt(actual, start); err != nil || !bytes.Equal(actual, suffix) {
		return false
	}
	if err := file.Truncate(start); err != nil {
		return false
	}
	return file.Sync() == nil
}

func checksumLineCounts(data []byte) map[string]int {
	lines := map[string]int{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(strings.Fields(line)) != 3 {
			lines[line] = -1
			continue
		}
		lines[line]++
	}
	return lines
}

func readOptionalFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return data, err
}

func setEnvironment(env []string, key, value string) []string {
	prefix := key + "="
	result := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			result = append(result, entry)
		}
	}
	return append(result, prefix+value)
}

func scratchSumHas(data []byte, line string) bool { return checksumLines(data)[line] }

func acquireChecksumLock(ctx context.Context, sumPath string) (func(), error) {
	abs, err := filepath.Abs(sumPath)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(filepath.Clean(abs)))
	lockPath := filepath.Join(os.TempDir(), fmt.Sprintf("vrooli-checksum-%x.lock", digest[:]))
	file, err := platform.OpenLockFile(lockPath, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open checksum repair lock: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return nil, err
	}
	release, err := platform.LockFileContext(ctx, file)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("lock checksum repair: %w", err)
	}
	if err := platform.VerifyLockFile(file, lockPath); err != nil {
		release()
		file.Close()
		return nil, err
	}
	return func() { release(); file.Close() }, nil
}
