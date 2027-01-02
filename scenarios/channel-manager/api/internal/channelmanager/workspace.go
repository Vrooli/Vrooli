package channelmanager

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// Workspace stores the operator's campaign independently of the machine-facing
// release ledger. A missing workspace opens onboarding at revision zero.
type Workspace struct {
	Revision int64           `json:"revision"`
	State    json.RawMessage `json:"state"`
}

const workspaceSchema = `
CREATE TABLE IF NOT EXISTS channel_manager_workspace (
 id INTEGER PRIMARY KEY CHECK(id=1),
 revision INTEGER NOT NULL CHECK(revision>0),
 state_json TEXT NOT NULL CHECK(json_valid(state_json))
);`

var ErrWorkspaceConflict = errors.New("Another session saved changes. Reload to see the latest workspace.")

func (s Store) LoadWorkspace(ctx context.Context) (Workspace, error) {
	var ws Workspace
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT revision,state_json FROM channel_manager_workspace WHERE id=1").Scan(&ws.Revision, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return Workspace{}, nil
	}
	ws.State = json.RawMessage(raw)
	return ws, err
}

// A conditional write guards both the first save and subsequent edits even
// when validation involves an out-of-process lookup or another API process.
func (s Store) SaveWorkspace(ctx context.Context, ws Workspace) (Workspace, error) {
	var result sql.Result
	var err error
	if ws.Revision == 0 {
		result, err = s.db.ExecContext(ctx, "INSERT INTO channel_manager_workspace(id,revision,state_json) VALUES (1,1,?) ON CONFLICT(id) DO NOTHING", string(ws.State))
	} else {
		result, err = s.db.ExecContext(ctx, "UPDATE channel_manager_workspace SET revision=revision+1,state_json=? WHERE id=1 AND revision=?", string(ws.State), ws.Revision)
	}
	if err != nil {
		return Workspace{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return Workspace{}, err
	}
	if n != 1 {
		return Workspace{}, ErrWorkspaceConflict
	}
	ws.Revision++
	return ws, nil
}
