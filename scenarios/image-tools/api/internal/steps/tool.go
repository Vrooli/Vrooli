package steps

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"image-tools/internal/access"
)

// ToolName binds a stable external slug and its descriptive metadata to a
// saved tool. Only a server adapter can supply these fields.
type ToolName struct {
	Alias      string          `json:"-"`
	Annotation json.RawMessage `json:"-"`
}

func (e *Engine) Named(ctx context.Context, name string) (Picture, error) {
	var id string
	err := e.DB.QueryRowContext(ctx, `SELECT picture_id FROM step_alias WHERE owner_key=? AND name=? AND archived=0`, access.Owner(ctx), name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Picture{}, ErrNotFound
	}
	if err != nil {
		return Picture{}, err
	}
	return e.Get(ctx, id, "")
}

func (e *Engine) Archive(ctx context.Context, name string) error {
	res, err := e.DB.ExecContext(ctx, `UPDATE step_alias SET archived=1 WHERE owner_key=? AND name=? AND archived=0`, access.Owner(ctx), name)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// Builtin tools are compiled once from shipped declarations. They are copied
// into an ordinary revision on use. No owner rows or placeholder files needed.
func (e *Engine) AddBuiltin(ctx context.Context, id string, input Input) error {
	input.Kind = "tool"
	planned, err := e.plan(ctx, input, nil, Picture{})
	if err != nil {
		return err
	}
	raw, err := json.Marshal(input)
	if err != nil {
		return err
	}
	rev := Version{Revision: digest(raw)}
	p := Picture{Version: rev, ID: "builtin-" + id, Title: input.Title, Kind: "tool", Steps: planned, Asks: input.Asks, Status: "draft", Versions: []Version{rev}, Builtin: true}
	e.builtins = append(e.builtins, p)
	return nil
}
