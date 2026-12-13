package commitments

import (
	"context"
	"errors"
	"log"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	v "github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/commitments/commitments_v1connect"

	c "personal-planner/internal/commitments"
	"personal-planner/internal/module"
	w "personal-planner/internal/work"
)

func Module(db *database.RoutedDB, clock schedule.Clock, logger *log.Logger) module.Module {
	workService := w.NewService(w.NewSQLiteRepository(db, clock))
	reader := workItemReader{service: workService}
	path, handler := v.NewCommitmentsServiceHandler(NewConnectHandler(Deps{Service: c.NewService(c.NewSQLiteRepository(db, clock), reader), Logger: logger}))
	return module.Module{Name: "commitments", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

type workItemReader struct{ service w.Service }

func (r workItemReader) ExistingWorkItemIDs(ctx context.Context, ids []string) (map[string]bool, error) {
	existing := make(map[string]bool, len(ids))
	for _, id := range ids {
		if _, err := r.service.Get(ctx, id); err != nil {
			var missing w.ErrWorkItemNotFound
			if errors.As(err, &missing) {
				existing[id] = false
				continue
			}
			return nil, c.ErrWorkItemLookupUnavailable{Cause: err}
		}
		existing[id] = true
	}
	return existing, nil
}

func Schema() string { return c.Schema() }
