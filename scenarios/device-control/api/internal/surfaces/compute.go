package surfaces

import (
	"context"
	"net/http"
	"time"

	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
)

const computeManager = "compute-manager"

// Compute Manager owns renting and showing computers. Studio only needs its
// address, which is omitted when it isn't running.
func (s *service) computeLink(_ http.ResponseWriter, q request) (any, error) {
	if q.ContentLength != 0 || q.token != "" || q.URL.RawQuery != "" {
		return nil, errInvalid
	}
	var out struct {
		ManagerURL string `json:"manager_url,omitempty"`
	}
	ctx, cancel := context.WithTimeout(q.Context(), 3*time.Second)
	defer cancel()
	if s.scenarioPort == nil || coredb.IsTestMode(ctx) {
		return out, nil
	}
	if port, err := s.scenarioPort(ctx, computeManager, discovery.UIPortKey); err == nil && port > 0 {
		out.ManagerURL = discovery.BrowserURLForHost(discovery.ExternalHost(q.Request), computeManager, port)
	}
	return out, nil
}
