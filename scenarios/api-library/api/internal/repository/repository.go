// Package repository owns SQL for API Library domain reads and writes.
package repository

import (
	"github.com/vrooli/api-core/database"
)

type Repository struct{ db database.SQLExecutor }

func New(db database.SQLExecutor) Repository { return Repository{db: db} }
