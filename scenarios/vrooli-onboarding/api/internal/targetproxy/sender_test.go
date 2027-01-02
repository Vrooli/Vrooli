package targetproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	houseconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house/housev1connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"google.golang.org/protobuf/proto"
)

// silentHouse forgets to say which computer it is.
type silentHouse struct {
	houseconnect.UnimplementedHouseServiceHandler
}

func (silentHouse) GetHouse(_ context.Context, _ *connect.Request[housev1.GetHouseRequest]) (*connect.Response[housev1.GetHouseResponse], error) {
	return connect.NewResponse(&housev1.GetHouseResponse{Target: "local", ProductName: "Here"}), nil
}

func houseClient(t *testing.T, reacher Reacher) houseconnect.HouseServiceClient {
	t.Helper()
	here := func() *libraryv1.Computer { return &libraryv1.Computer{Target: "local", Name: "desk", Id: "node-0"} }
	_, handler := houseconnect.NewHouseServiceHandler(silentHouse{}, connect.WithInterceptors(Interceptor(reacher, here)))
	server := httptest.NewServer(testutil.AsPerson(handler))
	t.Cleanup(server.Close)
	return houseconnect.NewHouseServiceClient(http.DefaultClient, server.URL)
}

func TestAnAnswerFromAnotherComputerIsRefused(t *testing.T) {
	for name, one := range map[string]struct {
		sender *libraryv1.Computer
		says   string
	}{
		"the right one":    {&libraryv1.Computer{Target: "local", Name: "attic", Id: "node-1"}, ""},
		"another one":      {&libraryv1.Computer{Target: "local", Name: "attic", Id: "node-2"}, "another computer"},
		"this computer":    {&libraryv1.Computer{Target: "local", Name: "desk", Id: "node-0"}, "another computer"},
		"passed on":        {&libraryv1.Computer{Target: "node-7", Name: "attic", Id: "node-1"}, "another computer"},
		"does not say who": {&libraryv1.Computer{Target: "local", Name: "attic"}, "too old"},
		"says nothing":     {nil, "too old"},
	} {
		t.Run(name, func(t *testing.T) {
			body, err := proto.Marshal(&housev1.GetHouseResponse{Target: "local", ProductName: "There", Computer: one.sender})
			if err != nil {
				t.Fatal(err)
			}
			answer, err := houseClient(t, &fakeReacher{result: body}).GetHouse(t.Context(), connect.NewRequest(&housev1.GetHouseRequest{Target: "node-1"}))
			if one.says != "" {
				if err == nil || !strings.Contains(err.Error(), one.says) {
					t.Fatalf("got %v, %v", answer, err)
				}
				return
			}
			if err != nil || answer.Msg.GetComputer().GetTarget() != "node-1" || answer.Msg.GetProductName() != "There" {
				t.Fatalf("got %v, %v", answer, err)
			}
		})
	}
}

func TestEveryAnswerHereSaysWhichComputerItIs(t *testing.T) {
	answer, err := houseClient(t, nil).GetHouse(t.Context(), connect.NewRequest(&housev1.GetHouseRequest{}))
	if err != nil || answer.Msg.GetComputer().GetId() != "node-0" || answer.Msg.GetComputer().GetTarget() != "local" {
		t.Fatalf("got %v, %v", answer, err)
	}
}
