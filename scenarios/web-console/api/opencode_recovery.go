package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"

	"web-console/internal/sessionstore"
)

// OpenCode 2 creates a new conversation for an unknown --session ID.
// Check the installed native store, never a stale search snapshot or the
// existence of the shared database file. Read only session keys and paths.
func openCodeHistory(ctx context.Context, rows []sessionstore.Metadata) map[string]int {
	pending := make(map[string][]sessionstore.Metadata)
	var ids []string
	for _, row := range rows {
		if row.AgentType != sessionstore.AgentOpenCode || row.AgentSessionID == "" {
			continue
		}
		if _, seen := pending[row.AgentSessionID]; !seen {
			ids = append(ids, row.AgentSessionID)
		}
		pending[row.AgentSessionID] = append(pending[row.AgentSessionID], row)
	}
	if len(ids) == 0 {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	path := NativeArchiveRootsFromHome(home).FirstPath(openCodeDatabaseRoot)
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	db, err := sql.Open("sqlite", openCodeReadOnlyURI(path))
	if err != nil {
		return nil
	}
	defer db.Close()
	found := make(map[string]int)
	// Both generations may be installed and share a database. Do not
	// substitute a V1 row for an explicitly V2 launch or vice versa.
	for _, schema := range []struct {
		major              int
		sessions, messages string
	}{{2, "session_v2", "session_message"}, {1, "session", "message"}} {
		for start := 0; start < len(ids); start += 500 {
			if ctx.Err() != nil {
				return nil
			}
			chunk := ids[start:min(start+500, len(ids))]
			args := make([]any, len(chunk))
			for i, id := range chunk {
				args[i] = id
			}
			query := "SELECT s.id,s.directory FROM " + schema.sessions + " s WHERE s.parent_id IS NULL AND s.id IN (" + strings.Repeat("?,", len(chunk)-1) + "?) AND EXISTS (SELECT 1 FROM " + schema.messages + " m WHERE m.session_id=s.id)"
			result, err := db.QueryContext(ctx, query, args...)
			if err != nil {
				break
			}
			for result.Next() {
				var id, dir string
				if err := result.Scan(&id, &dir); err != nil {
					continue
				}
				for _, row := range pending[id] {
					if major := providerMajor(row.ProviderVersion); major != 0 && major != schema.major {
						continue
					}
					if row.CWD == "" || filepath.Clean(dir) == filepath.Clean(row.CWD) {
						// A legacy row matching both stores has no safe default.
						if previous, seen := found[row.ID]; seen && previous != schema.major {
							found[row.ID] = 0
						} else {
							found[row.ID] = schema.major
						}
					}
				}
			}
			result.Close()
			if result.Err() != nil {
				return nil
			}
		}
	}
	return found
}
