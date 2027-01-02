package transport

import (
	"context"

	"connectrpc.com/connect"
	approvalsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/approvals/approvalsv1connect"
	deploymentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/deployments/deploymentsv1connect"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/lpbs/lpbsv1connect"
	migrationconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/migration/migrationv1connect"
	releasesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases/releasesv1connect"
	"google.golang.org/protobuf/types/known/structpb"
)

func Routes(h *Handler) []Route {
	deploymentsPath, deploymentsHandler := deploymentsconnect.NewDeploymentsServiceHandler(h)
	migrationPath, migrationHandler := migrationconnect.NewMigrationServiceHandler(migrationService{h})
	approvalsPath, approvalsHandler := approvalsconnect.NewApprovalsServiceHandler(approvalsService{h})
	lpbsPath, lpbsHandler := lpbsconnect.NewLPBSServiceHandler(lpbsService{h})
	releasesPath, releasesHandler := releasesconnect.NewReleasesServiceHandler(releasesService{h})
	return []Route{
		{Path: deploymentsPath, Handler: deploymentsHandler},
		{Path: migrationPath, Handler: migrationHandler},
		{Path: approvalsPath, Handler: approvalsHandler},
		{Path: lpbsPath, Handler: lpbsHandler},
		{Path: releasesPath, Handler: releasesHandler},
	}
}

type migrationService struct{ *Handler }

func (s migrationService) Report(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.ReportMigration(ctx, req)
}

func (s migrationService) Status(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.StatusMigration(ctx, req)
}

type approvalsService struct{ *Handler }

func (s approvalsService) List(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.ListApprovals(ctx, req)
}

func (s approvalsService) Get(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.GetApproval(ctx, req)
}

func (s approvalsService) Create(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.CreateApproval(ctx, req)
}

func (s approvalsService) Decide(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.DecideApproval(ctx, req)
}

func (s approvalsService) CheckReleaseGate(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.Handler.CheckReleaseGate(ctx, req)
}

func (s approvalsService) SetRequiredPlatforms(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.Handler.SetRequiredPlatforms(ctx, req)
}

func (s approvalsService) GetRequiredPlatforms(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.Handler.GetRequiredPlatforms(ctx, req)
}

type lpbsService struct{ *Handler }

func (s lpbsService) GetConfig(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.GetLPBSConfig(ctx, req)
}

func (s lpbsService) SaveConfig(ctx context.Context, req *connect.Request[structpb.Value]) (*connect.Response[structpb.Value], error) {
	return s.SaveLPBSConfig(ctx, req)
}
