package hostedsearch

import (
	"strings"
)

// BoundRequest names an owner-scoped connection. The authenticated identity
// alone selects the owner. Only the provider adapter chooses the destination.
type BoundRequest struct {
	ID        string `json:"id"`
	Connector string `json:"connector"`
	Query     string `json:"query"`
	Limit     int    `json:"limit"`
}

func (r BoundRequest) Valid() bool {
	_, supported := KeyEnv(r.Connector)
	return supported && r.ID != "" && strings.TrimSpace(r.ID) == r.ID && len(r.ID) <= 256 &&
		strings.TrimSpace(r.Query) != "" && len(r.Query) <= 2048 && r.Limit >= 1 && r.Limit <= 20
}
