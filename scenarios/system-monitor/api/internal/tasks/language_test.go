package tasks_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"connectrpc.com/connect"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/tasks"
)

// namer names its one offer after the language it was asked in.
type namer struct {
	rentalconnect.UnimplementedRentalServiceHandler
}

func (namer) ListOffers(_ context.Context, r *connect.Request[rentalv1.ListOffersRequest]) (*connect.Response[rentalv1.ListOffersResponse], error) {
	return connect.NewResponse(&rentalv1.ListOffersResponse{Offers: []*rentalv1.Offer{{Id: "one", Name: "asked in " + r.Header().Get("Accept-Language")}}}), nil
}

// What can be rented is named in the language of the person who looks.
func TestOffersAreNamedForTheReader(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(rentalconnect.NewRentalServiceHandler(namer{}))
	server := httptest.NewServer(mux)
	defer server.Close()
	w := newWorld(t)
	w.with(&tasks.ComputeManager{
		Resolve: func(context.Context, string) (string, error) { return server.URL, nil },
		Session: func(context.Context) (string, error) { return "Bearer stored", nil },
	})
	for _, language := range []string{"ja-JP-u-nu-latn", "ar-EG-u-nu-arab"} {
		asked := httptest.NewRequest(http.MethodPost, "/", http.NoBody)
		asked.Header.Set("Accept-Language", language)
		reader := tasks.Caller{Who: someone.Who, Request: asked}
		found, err := w.service.Places(context.Background(), reader, &tasksv1.FindPlacesRequest{Spec: command(now()), IncludeOffers: true})
		if err != nil {
			t.Fatal(err)
		}
		offered := slices.IndexFunc(found, func(p *tasksv1.Placement) bool { return p.GetOffer() != nil })
		if offered < 0 {
			t.Fatalf("nothing to rent among %v", found)
		}
		if name := found[offered].GetComputerName(); name != "asked in "+language {
			t.Errorf("a reader of %s sees %q", language, name)
		}
	}
}
