package database

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"agent-manager/internal/transcriptindex"
)

// BindOpenCodeArchive upgrades legacy inode checkpoints before discovery.
// A cache rebuild could rotate inode identities across still-existing paths.
// The native archive path, stored prefix and run are the witnesses; labels,
// timestamps and the old session ID alone are never evidence of ownership.
func (r *TranscriptIndexRepository) BindOpenCodeArchive(ctx context.Context, root string) error {
	if root == "" {
		return nil
	}
	type link struct {
		ID      string `db:"id"`
		Path    string `db:"transcript_path"`
		Session string `db:"session_id"`
		Source  string `db:"import_source_session_id"`
		Key     string `db:"file_key"`
		Offset  int64  `db:"read_offset"`
		Head    string `db:"head_hash"`
		native  string
	}
	var rows []link
	err := r.db.SelectContext(ctx, &rows, `SELECT r.id,r.transcript_path,r.session_id,r.import_source_session_id,
 COALESCE(f.file_key,'') file_key,COALESCE(f.read_offset,0) read_offset,COALESCE(f.head_hash,'') head_hash
 FROM runs r LEFT JOIN transcript_files f ON f.run_id=r.id
 WHERE r.import_source_harness='opencode' AND r.execution_mode='imported' AND r.tag='agent-manager-imported'
 AND r.parent_run_id IS NULL`)
	if err != nil {
		return err
	}
	var work []link
	seen := map[string]bool{}
	for _, v := range rows {
		if filepath.Dir(v.Path) != root || v.Key == transcriptindex.OpenCodeArchiveKey(v.Path) {
			continue
		}
		if seen[v.Path] {
			return fmt.Errorf("ambiguous OpenCode archive run at %s", v.Path)
		}
		seen[v.Path] = true
		sid, err := transcriptindex.OpenCodeArchiveSession(v.Path)
		if err != nil {
			return fmt.Errorf("verify archive for %s: %w", v.ID, err)
		}
		if v.Key == "" && v.Session == sid && v.Source == sid {
			continue
		}
		if v.Session == "" || strings.SplitN(v.Source, "#", 2)[0] != v.Session {
			return fmt.Errorf("inconsistent legacy session for %s", v.ID)
		}
		if v.Key != "" {
			head, err := transcriptindex.HeadHash(v.Path, v.Offset)
			if err != nil || v.Offset <= 0 || head != v.Head {
				return fmt.Errorf("cannot verify OpenCode checkpoint for %s", v.ID)
			}
		}
		v.native = sid
		work = append(work, v)
	}
	if len(work) == 0 {
		return nil
	}
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Move old provenance out of the unique index together. Some sessions
	// exchanged inodes in a cycle. No intermediate identities are visible.
	for _, v := range work {
		if v.Key == "" {
			var used bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM run_events WHERE run_id=?) OR EXISTS(SELECT 1 FROM transcript_usage WHERE run_id=?) OR EXISTS(SELECT 1 FROM transcript_files WHERE run_id=?)`, v.ID, v.ID, v.ID).Scan(&used); err != nil {
				return err
			}
			if used {
				return fmt.Errorf("unlinked OpenCode run %s has evidence", v.ID)
			}
		} else {
			f, err := r.transcriptFileTx(ctx, tx, v.Key)
			if err != nil {
				return err
			}
			if f == nil || f.RootKind != transcriptindex.RootOpenCodeArchive || f.Harness != "opencode" || f.Owner != transcriptindex.OwnerIndexer || f.RunID != v.ID || f.Path != v.Path || f.SessionID != v.Session || f.HeaderSessionID != v.Session || f.HeadHash != v.Head || f.Offset != v.Offset || f.Error != "" || f.Status != transcriptindex.StatusIndexed {
				return fmt.Errorf("OpenCode checkpoint changed or requires review for %s", v.ID)
			}
			key := transcriptindex.OpenCodeArchiveKey(v.Path)
			for _, q := range []string{
				"UPDATE transcript_usage SET file_key=? WHERE file_key=?",
				"UPDATE transcript_files SET parent_file_key=? WHERE parent_file_key=?",
				"UPDATE transcript_legacy_cleanup SET file_key=? WHERE file_key=?",
			} {
				if _, err := tx.ExecContext(ctx, q, key, v.Key); err != nil {
					return err
				}
			}
			if _, err := tx.ExecContext(ctx, "UPDATE transcript_files SET file_key=?,session_id=?,header_session_id=? WHERE file_key=?", key, v.native, v.native, v.Key); err != nil {
				return err
			}
		}
		result, err := tx.ExecContext(ctx, `UPDATE runs SET import_source_session_id='' WHERE id=? AND session_id=? AND import_source_session_id=? AND transcript_path=? AND execution_mode='imported' AND import_source_harness='opencode' AND tag='agent-manager-imported' AND parent_run_id IS NULL`, v.ID, v.Session, v.Source, v.Path)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return fmt.Errorf("OpenCode run changed during binding: %s", v.ID)
		}
	}
	for _, v := range work {
		if _, err := tx.ExecContext(ctx, `UPDATE runs SET session_id=?,import_source_session_id=? WHERE id=?`, v.native, v.native, v.ID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
