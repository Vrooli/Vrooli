package resources

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func init() { registerManagedDataCheck("postgres", finishedPostgresCluster) }

// finishedPostgresCluster refuses a data folder whose first setup never ended.
// The marker (PG_VERSION) is written early, so a setup that was cut off before
// Vrooli set up data beside its place could leave it behind. initdb makes
// global/pg_control while it builds the system catalogues, and template0 (folder
// base/4 from version 15) after it has set the password. Nothing is moved or
// removed: there is no mark of ours to prove the folder was never used.
func finishedPostgresCluster(marker string) error {
	data := filepath.Dir(marker)
	raw, err := os.ReadFile(marker)
	if err != nil {
		return fmt.Errorf("cannot read the PostgreSQL version in %s: %w", data, err)
	}
	major, _, _ := strings.Cut(strings.TrimSpace(string(raw)), ".")
	version, err := strconv.Atoi(major)
	if err != nil || version < 1 {
		return fmt.Errorf("PostgreSQL did not start. PG_VERSION in %s is invalid and nothing was changed", data)
	}
	check := func(name string, directory bool) error {
		info, err := os.Stat(filepath.Join(data, filepath.FromSlash(name)))
		if err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("cannot inspect the PostgreSQL data in %s: %w", data, err)
		}
		if err != nil || info.IsDir() != directory || (!directory && (!info.Mode().IsRegular() || info.Size() == 0)) {
			return fmt.Errorf("PostgreSQL did not start. %s is missing or incomplete in %s and nothing was changed. Check the data or restore a backup before trying again", name, data)
		}
		return nil
	}
	if err := check("global/pg_control", false); err != nil {
		return err
	}
	if version >= 15 {
		return check("base/4", true)
	}
	return nil
}
