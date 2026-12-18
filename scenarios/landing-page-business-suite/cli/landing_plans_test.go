package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type planFixture struct {
	rpc.UnimplementedLandingConfigServiceHandler
	t *testing.T
}

func (f *planFixture) GetLandingConfig(_ context.Context, req *connect.Request[pb.GetLandingConfigRequest]) (*connect.Response[pb.LandingConfigResponse], error) {
	if req.Msg.Route != "/apps/vega" || req.Msg.VariantSlug != "control" {
		f.t.Errorf("unexpected request %v", req.Msg)
	}
	var response pb.LandingConfigResponse
	if err := protojson.Unmarshal([]byte(`{"pricing":{"monthly":[{"plan_name":"Solo"}]}}`), &response); err != nil {
		return nil, err
	}
	return connect.NewResponse(&response), nil
}

func TestPlansUsesProductLandingConfig(t *testing.T) {
	mux := http.NewServeMux()
	mux.Handle(rpc.NewLandingConfigServiceHandler(&planFixture{t: t}))
	server := httptest.NewServer(mux)
	defer server.Close()
	withAPIBase(t, server.URL)
	app, err := NewApp()
	if err != nil {
		t.Fatal(err)
	}
	if err := app.Run([]string{"plans", "--route", "/apps/vega", "--variant", "control", "--json"}); err != nil {
		t.Fatal(err)
	}
}
