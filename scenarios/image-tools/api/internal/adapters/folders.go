package adapters

import (
	"context"

	"image-tools/internal/access"
)

type Folders struct{ DB SQLExecutor }

func (f Folders) List(ctx context.Context) (map[string]string, error) {
	rows, err := f.DB.QueryContext(ctx, `SELECT adapter_id,folder FROM adapter_folder WHERE owner_key=?`, access.Owner(ctx))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[string]string{}
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		result[id] = name
	}
	return result, rows.Err()
}

func (f Folders) Move(ctx context.Context, id, name string) error {
	if name == "" {
		_, err := f.DB.ExecContext(ctx, `DELETE FROM adapter_folder WHERE owner_key=? AND adapter_id=?`, access.Owner(ctx), id)
		return err
	}
	_, err := f.DB.ExecContext(ctx, `INSERT INTO adapter_folder(owner_key,adapter_id,folder) VALUES (?,?,?)
 ON CONFLICT(owner_key,adapter_id) DO UPDATE SET folder=excluded.folder`, access.Owner(ctx), id, name)
	return err
}
