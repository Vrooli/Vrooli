package modelinventory

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"

	"github.com/vrooli/vrooli/packages/capacity/modelretention"
)

const (
	receiptLimit     = 20
	receiptTailBytes = 1 << 20
)

func resourceReceipts(owner string, receiptPath func(string) (string, error)) ([]Receipt, ReceiptSource) {
	source := ReceiptSource{Owner: owner, Status: "observed"}
	path, err := receiptPath(owner)
	if err != nil {
		source.Status, source.Evidence = "unknown", err.Error()
		return nil, source
	}
	rows, partial, err := readReceiptTail(path, owner)
	switch {
	case err != nil:
		source.Status, source.Evidence = "unknown", err.Error()
	case partial:
		source.Status, source.Evidence = "partial", "The recent owner receipt window contains an unreadable or incomplete record."
	}
	return rows, source
}

func modelReceiptPath(owner string) (string, error) {
	paths, err := modelretention.StorePaths(owner)
	return paths.ReceiptsFile, err
}

func readReceiptTail(path, owner string) ([]Receipt, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() {
		return nil, false, errors.New("owner receipt ledger is not a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	offset := max(0, info.Size()-receiptTailBytes)
	data, err := io.ReadAll(io.NewSectionReader(file, offset, receiptTailBytes))
	if err != nil {
		return nil, false, err
	}
	if offset > 0 {
		// The bounded tail may start inside a record. Leave that record out.
		firstBreak := bytes.IndexByte(data, '\n')
		if firstBreak == -1 {
			return nil, true, nil
		}
		data = data[firstBreak+1:]
	}
	var out []Receipt
	partial := false
	for len(bytes.TrimSpace(data)) != 0 && len(out) < receiptLimit {
		data = bytes.TrimRight(data, "\r\n")
		lineStart := bytes.LastIndexByte(data, '\n') + 1
		line := data[lineStart:]
		if lineStart == 0 {
			data = nil
		} else {
			data = data[:lineStart-1]
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row modelretention.Receipt
		if json.Unmarshal(line, &row) != nil || row.Model == "" || row.At.IsZero() || row.Status == "" || row.Resource != owner || row.UniqueBytes < 0 {
			partial = true
			continue
		}
		out = append(out, Receipt{
			ID: row.OperationID, Owner: owner, Model: row.Model, At: row.At.UTC().Format(time.RFC3339Nano), Outcome: row.Status,
			Bytes: uint64(row.UniqueBytes), BytesBasis: "owner_unique_file_estimate", Digest: row.Digest,
			Reason: row.Reason, Error: row.Error, Reacquire: row.Reacquire, ReacquireExact: &row.ReacquireExact,
		})
	}
	return out, partial || offset > 0 && len(out) < receiptLimit, nil
}

func (o imageObservation) receipts() ([]Receipt, ReceiptSource) {
	source := ReceiptSource{Owner: imageToolsOwner, Status: "observed"}
	if o.reportErr != nil {
		source.Status, source.Evidence = "unknown", o.reportErr.Error()
		return nil, source
	}
	var out []Receipt
	for _, row := range o.ownerReport.GetReceipts() {
		out = append(out, Receipt{
			ID: row.GetId(), Owner: imageToolsOwner, Model: row.GetModelId(), At: row.GetCreatedAt(), Outcome: row.GetOutcome(),
			Bytes: row.GetBytes(), BytesBasis: "owner_reported", Digest: row.GetChecksum(), Reason: row.GetReason(), Error: row.GetError(),
		})
	}
	return out, source
}
