package surfaces

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/substrate"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

type homeFleet struct{}

func (homeFleet) Nodes(context.Context) ([]substrate.Node, error) { return nil, nil }
func (homeFleet) ControlPlaneID(context.Context) (string, error)  { return "home", nil }

func TestLocalComputerWithoutAnEnrolledScreenOffersNoPage(t *testing.T) {
	native, err := control.NewWithDBAndAttachedAndFleet(strategyregistry.New(), nil, nil, homeFleet{})
	require.NoError(t, err)
	s := &service{native: native}
	out, err := s.localComputer(nil, request{Request: httptest.NewRequest(http.MethodGet, "/desktop/local", nil)})
	require.NoError(t, err)
	payload, err := json.Marshal(out)
	require.NoError(t, err)
	require.JSONEq(t, `{"node_id":"home"}`, string(payload))
}
