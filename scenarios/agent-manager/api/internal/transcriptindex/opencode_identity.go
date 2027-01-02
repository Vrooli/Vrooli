package transcriptindex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"agent-manager/internal/adapters/runner/opencodearchive"
)

// OpenCode materializes each session by atomic rename. Inodes are reused
// immediately, including across sessions whose cache paths both still exist.
func OpenCodeArchiveKey(path string) string { return RootOpenCodeArchive + ":" + filepath.Clean(path) }

func sourceKey(root Root, path string, info os.FileInfo) string {
	if root.Kind == RootOpenCodeArchive {
		return OpenCodeArchiveKey(path)
	}
	return fileKey(path, info)
}

// OpenCodeArchiveSession checks the first native record against the name
// assigned by the SQLite adapter. A large first prompt must not make the
// generic header reader fall back to the hash as if it were a session ID.
func OpenCodeArchiveSession(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	var record struct{ Info struct{ SessionID string } }
	if err := json.NewDecoder(io.LimitReader(file, maxTranscriptDocumentBytes)).Decode(&record); err != nil {
		return "", err
	}
	sid := record.Info.SessionID
	if sid == "" || filepath.Base(path) != opencodearchive.SessionFilename(sid) {
		return "", fmt.Errorf("OpenCode archive header does not match its session path")
	}
	return sid, nil
}

// A failed adoption has no lineage to replace. Retain its diagnostic but
// never let an obsolete inode claim a new archive.
func obsoleteArchiveFailure(row *FileRow) bool {
	return row.RootKind == RootOpenCodeArchive && row.Key != OpenCodeArchiveKey(row.Path) &&
		row.Owner == OwnerIndexer && row.RunID == "" && row.Status == StatusUnreadable &&
		row.Offset == 0 && row.HeadHash == "" && row.UsageReports == 0 && row.IndexedAt == nil
}

func (ix *Indexer) bindArchive(ctx context.Context) error {
	root := ix.cfg.Roots.OpenCodeArchiveRoot
	if ix.archiveBound || root == "" {
		return nil
	}
	if owner, ok := ix.store.(interface {
		BindOpenCodeArchive(context.Context, string) error
	}); ok {
		if err := owner.BindOpenCodeArchive(ctx, root); err != nil {
			return err
		}
	}
	ix.archiveBound = true
	return nil
}
