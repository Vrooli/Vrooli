package pins

import (
	"context"
	"time"
)

// Repository hides Portal's SQL engine from the pin service.
type Repository interface {
	List(context.Context, string) ([]string, error)
	Set(context.Context, string, string, bool, time.Time) error
}
