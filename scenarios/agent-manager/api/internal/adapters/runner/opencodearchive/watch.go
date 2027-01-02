package opencodearchive

import (
	"context"
	"database/sql"
	"os"
	"strings"
)

// Watch belongs to one background index loop. SQLite data_version is comparable
// only on the same connection. No transaction remains open between ticks.
type Watch struct {
	db        *sql.DB
	conn      *sql.Conn
	source    os.FileInfo
	version   int64
	snapshots map[string]os.FileInfo
}

func (w *Watch) Close() {
	if w.conn != nil {
		w.conn.Close()
	}
	if w.db != nil {
		w.db.Close()
	}
	*w = Watch{}
}

func (w *Watch) dataVersion(ctx context.Context, path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	if w.source == nil || !os.SameFile(w.source, info) {
		w.Close()
		w.db, err = sql.Open("sqlite", openCodeReadOnlyDSN(path))
		if err != nil {
			return 0, err
		}
		w.conn, err = w.db.Conn(ctx)
		if err != nil {
			return 0, err
		}
		w.source = info
	}
	var version int64
	err = w.conn.QueryRowContext(ctx, "PRAGMA data_version").Scan(&version)
	return version, err
}

func snapshots(root string) map[string]os.FileInfo {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	files := make(map[string]os.FileInfo, len(entries))
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			return nil
		}
		files[e.Name()] = info
	}
	return files
}

func (w *Watch) intact(root string) bool {
	if w.snapshots == nil {
		return false
	}
	files := snapshots(root)
	if files == nil || len(files) != len(w.snapshots) {
		return false
	}
	for name, prev := range w.snapshots {
		now := files[name]
		if now == nil || !os.SameFile(prev, now) || prev.Size() != now.Size() || !prev.ModTime().Equal(now.ModTime()) {
			return false
		}
	}
	return true
}

// Refresh skips projection only after a successful, stable scan. A concurrent
// commit invalidates the baseline even if it arrived mid-projection.
func (w *Watch) Refresh(ctx context.Context, path, root string) (int, error) {
	if path == "" || root == "" {
		return 0, nil
	}
	before, err := w.dataVersion(ctx, path)
	if err != nil {
		w.Close()
		return Refresh(ctx, path, root)
	}
	if before == w.version && w.intact(root) {
		return len(w.snapshots), nil
	}
	w.snapshots = nil
	n, err := Refresh(ctx, path, root)
	if err != nil {
		return n, err
	}
	source := w.source
	after, err := w.dataVersion(ctx, path)
	if err != nil {
		w.Close()
	} else if before == after && source == w.source {
		if files := snapshots(root); len(files) == n {
			w.snapshots = files
			w.version = after
		}
	}
	return n, nil
}
