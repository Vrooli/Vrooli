package modelretention

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	platform "github.com/vrooli/platform-go"
)

// Receipt statuses. An owner appends "evicting" before it deletes and
// "evicted" or "failed" after, so an interrupted eviction still leaves the
// reacquisition command on disk.
const (
	ReceiptEvicting = "evicting"
	ReceiptEvicted  = "evicted"
	ReceiptFailed   = "failed"
)

// Receipt is one line of model-evictions.jsonl.
type Receipt struct {
	OperationID   string    `json:"operation_id,omitempty"`
	ModelRoot     string    `json:"model_root,omitempty"`
	InstalledAt   time.Time `json:"installed_at,omitzero"`
	Resource      string    `json:"resource"`
	Model         string    `json:"model"`
	Digest        string    `json:"digest"`
	Bytes         int64     `json:"bytes"`
	UniqueBytes   int64     `json:"unique_bytes"`
	Status        string    `json:"status"`
	At            time.Time `json:"at"`
	LastRequestAt time.Time `json:"last_request_at,omitempty"`
	// Reacquire is the exact argv that brings the model back.
	Reacquire []string `json:"reacquire"`
	// ReacquireExact is true when reacquisition reproduces the same digest
	// (a digest-pinned pull); false when it re-resolves a registry tag that
	// may have moved since the evicted copy was pulled.
	ReacquireExact bool   `json:"reacquire_exact"`
	Reason         string `json:"reason,omitempty"`
	RequestedBy    string `json:"requested_by,omitempty"`
	Error          string `json:"error,omitempty"`
}

// AppendReceipt appends one receipt durably (fsync) under the file's lock.
func AppendReceipt(ctx context.Context, path string, receipt Receipt) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("model eviction receipts path is not configured")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create model eviction receipts directory: %w", err)
	}
	release, err := platform.AcquireFileLockContext(ctx, path+".lock")
	if err != nil {
		return fmt.Errorf("lock model eviction receipts: %w", err)
	}
	defer release()
	line, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_RDWR, 0o600)
	if err != nil {
		return fmt.Errorf("open model eviction receipts: %w", err)
	}
	if err := appendReceiptLine(file, line); err != nil {
		_ = file.Close()
		return fmt.Errorf("write model eviction receipt: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("sync model eviction receipt: %w", err)
	}
	return file.Close()
}

func appendReceiptLine(file *os.File, line []byte) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	if info.Size() > 0 {
		var last [1]byte
		if _, err := file.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			// A partial write from a dead writer must not consume the next receipt.
			line = append([]byte{'\n'}, line...)
		}
	}
	_, err = file.Write(append(line, '\n'))
	return err
}

// LatestReceipt returns the newest receipt for model, or false when none.
func LatestReceipt(path, model string) (Receipt, bool, error) {
	key := CanonicalName(model)
	return findReceipt(path, func(r Receipt) bool { return CanonicalName(r.Model) == key })
}

// EvictionReceipt returns the latest durable owner record for an operation.
func EvictionReceipt(path, operationID string) (Receipt, bool, error) {
	if operationID == "" {
		return Receipt{}, false, nil
	}
	return findReceipt(path, func(r Receipt) bool { return r.OperationID == operationID })
}

func findReceipt(path string, matches func(Receipt) bool) (Receipt, bool, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	defer file.Close()
	var latest Receipt
	found := false
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 1<<20)
	for scanner.Scan() {
		var r Receipt
		if json.Unmarshal(scanner.Bytes(), &r) != nil {
			continue
		}
		if matches(r) {
			latest, found = r, true
		}
	}
	return latest, found, scanner.Err()
}

// ReplayEviction checks the exact operation identity before returning a
// completed receipt. Call it under the owner's eviction fence.
func ReplayEviction(path, resource string, req EvictionRequest) (EvictResult, bool, error) {
	receipt, found, err := EvictionReceipt(path, req.OperationID)
	if err != nil || !found {
		return EvictResult{}, false, err
	}
	if receipt.Resource != resource || CanonicalName(receipt.Model) != CanonicalName(req.Name) ||
		receipt.Digest != req.Digest || receipt.Bytes != req.Size || !receipt.InstalledAt.Equal(req.InstalledAt) || receipt.ModelRoot != req.ModelRoot {
		return EvictResult{}, false, errors.New("model eviction operation identity conflicts with owner receipt")
	}
	return EvictResult{
		Resource: resource, Model: receipt.Model, Digest: req.Digest,
		Evicted: receipt.Status == ReceiptEvicted, FreedBytes: receipt.UniqueBytes,
		Reacquire: receipt.Reacquire, ReacquireExact: receipt.ReacquireExact, ReceiptsFile: path,
	}, true, nil
}

// CheckEvictionActivity protects requests that finish between selection and
// acquisition of the owner fence.
func CheckEvictionActivity(paths Paths, model string, idleBefore time.Time) (bool, error) {
	if idleBefore.IsZero() {
		return true, nil
	}
	doc, err := ReadUsage(paths.UsageFile)
	if err != nil {
		return false, err
	}
	marker, err := (Fence{Dir: paths.FenceDir}).LastActivity(model)
	if err != nil {
		return false, err
	}
	return !doc.TrackingSince.IsZero() && !doc.LastActivity(model).After(idleBefore) && !marker.After(idleBefore), nil
}

// TimestampValue parses the timestamp flags shared by model owners.
func TimestampValue(target *time.Time) func(string) error {
	return func(raw string) error {
		value, err := time.Parse(time.RFC3339Nano, raw)
		if err == nil {
			*target = value
		}
		return err
	}
}
