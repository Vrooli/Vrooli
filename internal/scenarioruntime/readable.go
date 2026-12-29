package scenarioruntime

import (
	"context"
	"errors"
	"os"
)

// CheckReadable says why this program can't read the registry of a home. A home
// without one has nothing unreadable. It changes nothing.
func CheckReadable(ctx context.Context, home string) error {
	path, err := DefaultDBPath(home)
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	store, err := NewSQLiteStore(ctx, Config{DBPath: path, ReadOnly: true})
	if err != nil {
		return err
	}
	var apps int
	err = store.db.QueryRowContext(ctx, `SELECT count(DISTINCT scenario) FROM runtime_instances`).Scan(&apps)
	return errors.Join(err, store.Close())
}
