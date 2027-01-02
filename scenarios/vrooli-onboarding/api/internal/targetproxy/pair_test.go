package targetproxy

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/nodereach"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

type namedHouse struct {
	houseconnect.UnimplementedHouseServiceHandler
	name string
}

func (h namedHouse) GetHouse(context.Context, *connect.Request[housev1.GetHouseRequest]) (*connect.Response[housev1.GetHouseResponse], error) {
	return connect.NewResponse(&housev1.GetHouseResponse{Target: thisComputer, ProductName: h.name}), nil
}

// road leads each id to the address of a real server, as Vrooli Bridge does.
type road map[string]string

func (r road) CallScenario(ctx context.Context, asked nodereach.ScenarioRequest) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, r[asked.NodeID]+asked.Procedure, bytes.NewReader(asked.Body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/proto")
	answer, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the other computer says %s", answer.Status)
	}
	return io.ReadAll(answer.Body)
}

// Two computers that are both right by themselves, and a road that mixes them up.
func TestTwoSwappedComputersAreBothRefused(t *testing.T) {
	address := func(id, name string) string {
		who := func() *libraryv1.Computer { return &libraryv1.Computer{Target: thisComputer, Name: name, Id: id} }
		_, handler := houseconnect.NewHouseServiceHandler(namedHouse{name: name}, connect.WithInterceptors(Interceptor(nil, who)))
		server := httptest.NewServer(handler)
		t.Cleanup(server.Close)
		return server.URL
	}
	attic, cellar := address("node-1", "attic"), address("node-2", "cellar")
	ask := func(way road, target string) (string, error) {
		answer, err := houseClient(t, way).GetHouse(t.Context(), connect.NewRequest(&housev1.GetHouseRequest{Target: target}))
		if err != nil {
			return "", err
		}
		return answer.Msg.GetProductName(), nil
	}
	straight, swapped := road{"node-1": attic, "node-2": cellar}, road{"node-1": cellar, "node-2": attic}
	for target, name := range map[string]string{"node-1": "attic", "node-2": "cellar"} {
		if got, err := ask(straight, target); err != nil || got != name {
			t.Errorf("%s answers as %q, %v", target, got, err)
		}
		if got, err := ask(swapped, target); err == nil {
			t.Errorf("asked %s, and %q was believed", target, got)
		}
		// Work that is done without a screen takes the same road.
		answer := &housev1.GetHouseResponse{}
		if err := Call(t.Context(), swapped, target, houseconnect.HouseServiceGetHouseProcedure, &housev1.GetHouseRequest{}, answer); err == nil {
			t.Errorf("a call to %s believed %q", target, answer.GetProductName())
		}
	}
}
