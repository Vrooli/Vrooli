package commitments

import (
	"context"
	"log"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"

	c "personal-planner/internal/commitments"
	"personal-planner/internal/module"
	"personal-planner/internal/portfolioread"
)

// NewService is the promise service; the Inbox answers Portfolio changes
// through it too.
func NewService(db *database.RoutedDB, clock schedule.Clock) c.Service {
	return c.NewService(c.NewSQLiteRepository(db, clock), workItemReader{db: db}, portfolioread.NewStore(db))
}

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	service := NewService(db, clock)
	path, handler := v.NewCommitmentsServiceHandler(NewConnectHandler(Deps{Service: service, Logger: logger}))
	return module.Module{Name: "commitments", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

// workItemReader checks that linked Work exists in this routed workspace.
type workItemReader struct{ db database.SQLExecutor }

func (r workItemReader) ExistingWorkItemIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	existing := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return existing, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
		existing[id] = false
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id FROM work_items WHERE id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args...)
	if err != nil {
		return nil, c.ErrWorkItemLookupUnavailable{Cause: err}
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, c.ErrWorkItemLookupUnavailable{Cause: err}
		}
		existing[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, c.ErrWorkItemLookupUnavailable{Cause: err}
	}
	return existing, nil
}

func Schema() string { return c.Schema() }
