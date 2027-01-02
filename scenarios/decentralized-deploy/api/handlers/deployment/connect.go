package deployment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	core "decentralized-deploy/internal/deployment"

	"connectrpc.com/connect"
	"decentralized-deploy/internal/module"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	deploymentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment"
	deploymentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment/deployment_v1connect"
)

var deploymentIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$`)

type Records interface {
	Get(context.Context, string) (core.Record, error)
}

func ConnectModule(service *core.Service, records Records, artifactRoot string) module.Module {
	connectPath, connectHandler := deploymentconnect.NewDeploymentServiceHandler(NewConnectHandler(service, records, artifactRoot))
	return module.Module{
		Name: "deployment",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
		},
		Endpoints: ConnectEndpoints,
	}
}

type ConnectHandler struct {
	deploymentconnect.UnimplementedDeploymentServiceHandler
	service      *core.Service
	records      Records
	artifactRoot string
}

func NewConnectHandler(service *core.Service, records Records, artifactRoot string) *ConnectHandler {
	return &ConnectHandler{service: service, records: records, artifactRoot: artifactRoot}
}

func (h *ConnectHandler) Deploy(ctx context.Context, req *connect.Request[deploymentv1.DeployRequest]) (*connect.Response[deploymentv1.DeployResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment storage router is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) || req.Msg.Name == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id and name are required"))
	}
	entryPath, err := deploymentEntryPath(req.Msg.EntryPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := h.service.DeployWithComputeReference(ctx, req.Msg.Id, core.Artifact{
		Path: h.artifactRoot, Name: "reference", StorageProvider: req.Msg.StorageProvider, EntryPath: entryPath,
	}, req.Msg.Name, req.Msg.ComputeReference)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.DeployResponse{Deployment: toProto(record)}), nil
}

func (h *ConnectHandler) Update(ctx context.Context, req *connect.Request[deploymentv1.UpdateRequest]) (*connect.Response[deploymentv1.UpdateResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment update service is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) || !deploymentIDPattern.MatchString(req.Msg.UpdateId) || strings.TrimSpace(req.Msg.ExpectedContentId) == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id, update id, and expected content id are required"))
	}
	if len(req.Msg.ArtifactCar) == 0 || len(req.Msg.ArtifactCar) > 64*1024*1024 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("update CAR must be between 1 byte and 64 MiB"))
	}
	entryPath, err := deploymentEntryPath(req.Msg.EntryPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	tempDir, err := os.MkdirTemp("", "decentralized-deploy-update-")
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("stage update request: %w", err))
	}
	defer os.RemoveAll(tempDir)
	carPath := filepath.Join(tempDir, "update.car")
	if err := os.WriteFile(carPath, req.Msg.ArtifactCar, 0o600); err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("write update CAR: %w", err))
	}
	record, err := h.service.Update(ctx, req.Msg.Id, req.Msg.UpdateId, req.Msg.ExpectedContentId, core.Artifact{
		Path: carPath, Name: "reference", StorageProvider: "kubo", EntryPath: entryPath,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.UpdateResponse{Deployment: toProto(record)}), nil
}

func (h *ConnectHandler) Export(ctx context.Context, req *connect.Request[deploymentv1.ExportRequest]) (*connect.Response[deploymentv1.ExportResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment export service is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id is required"))
	}
	portable, err := h.service.ExportPortable(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.ExportResponse{Portable: toProtoPortable(portable)}), nil
}

func (h *ConnectHandler) Restore(ctx context.Context, req *connect.Request[deploymentv1.RestoreRequest]) (*connect.Response[deploymentv1.RestoreResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment restore service is unavailable"))
	}
	if req.Msg == nil || req.Msg.Portable == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("portable deployment is required"))
	}
	if len(req.Msg.Portable.GetArtifactCar()) == 0 || len(req.Msg.Portable.GetArtifactCar()) > 64*1024*1024 || len(req.Msg.Portable.GetNameAuthorities()) == 0 || len(req.Msg.Portable.GetNameAuthorities()) > 16 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("portable package has invalid CAR or name-authority count"))
	}
	for _, authority := range req.Msg.Portable.GetNameAuthorities() {
		if authority == nil || len(authority.GetAuthorityBytes()) == 0 || len(authority.GetAuthorityBytes()) > 64*1024 {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("portable name authority must be between 1 byte and 64 KiB"))
		}
	}
	portable, err := fromProtoPortable(req.Msg.Portable)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	record, err := h.service.RestorePortable(ctx, portable)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.RestoreResponse{Deployment: toProto(record)}), nil
}

func toProtoPortable(portable core.PortableDeployment) *deploymentv1.PortableDeployment {
	result := &deploymentv1.PortableDeployment{
		SchemaVersion:     portable.SchemaVersion,
		Deployment:        toProto(portable.Deployment),
		ArtifactCar:       append([]byte(nil), portable.ArtifactCAR...),
		ArtifactCarSha256: portable.ArtifactCARSHA256,
		NameAuthorities:   make([]*deploymentv1.PortableNameAuthority, 0, len(portable.NameAuthorities)),
	}
	for _, authority := range portable.NameAuthorities {
		result.NameAuthorities = append(result.NameAuthorities, &deploymentv1.PortableNameAuthority{
			Provider: authority.Provider, Name: authority.Name, Target: authority.Target,
			AuthorityBytes: append([]byte(nil), authority.AuthorityBytes...), AuthoritySha256: authority.AuthoritySHA256,
		})
	}
	return result
}

func fromProtoPortable(portable *deploymentv1.PortableDeployment) (core.PortableDeployment, error) {
	if portable == nil || portable.Deployment == nil {
		return core.PortableDeployment{}, errors.New("portable deployment metadata is required")
	}
	deployment := portable.Deployment
	if deployment.GetPendingContentId() != "" {
		return core.PortableDeployment{}, errors.New("portable deployment cannot include pending update content")
	}
	record := core.Record{
		ID: deployment.GetId(), ComputeReference: deployment.GetComputeReference(), State: deployment.GetState(),
		Storage: core.StoredContent{
			Provider: deployment.GetStorageProvider(), CID: deployment.GetContentId(), URI: deployment.GetContentUri(),
			EntryPath: deployment.GetEntryPath(),
		},
		Names: make([]core.NamedContent, 0, len(deployment.GetNames())),
	}
	for _, named := range deployment.GetNames() {
		if named == nil {
			return core.PortableDeployment{}, errors.New("portable deployment has a missing name")
		}
		record.Names = append(record.Names, core.NamedContent{Provider: named.GetProvider(), Name: named.GetName(), Target: named.GetTarget()})
	}
	result := core.PortableDeployment{
		SchemaVersion: portable.GetSchemaVersion(), Deployment: record,
		ArtifactCAR: append([]byte(nil), portable.GetArtifactCar()...), ArtifactCARSHA256: portable.GetArtifactCarSha256(),
		NameAuthorities: make([]core.PortableNameAuthority, 0, len(portable.GetNameAuthorities())),
	}
	for _, authority := range portable.GetNameAuthorities() {
		if authority == nil {
			return core.PortableDeployment{}, errors.New("portable deployment has a missing name authority")
		}
		result.NameAuthorities = append(result.NameAuthorities, core.PortableNameAuthority{
			Provider: authority.GetProvider(), Name: authority.GetName(), Target: authority.GetTarget(),
			AuthorityBytes: append([]byte(nil), authority.GetAuthorityBytes()...), AuthoritySHA256: authority.GetAuthoritySha256(),
		})
	}
	return result, nil
}

func deploymentEntryPath(requested string) (string, error) {
	entryPath := strings.TrimSpace(requested)
	if entryPath == "" {
		return "site/index.html", nil
	}
	clean := filepath.Clean(entryPath)
	if filepath.IsAbs(entryPath) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("entry path must stay inside the bundled reference artifact")
	}
	return filepath.ToSlash(clean), nil
}

func (h *ConnectHandler) Get(ctx context.Context, req *connect.Request[deploymentv1.GetRequest]) (*connect.Response[deploymentv1.GetResponse], error) {
	if h.records == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment record store is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id is required"))
	}
	record, err := h.records.Get(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, err)
	}
	return connect.NewResponse(&deploymentv1.GetResponse{Deployment: toProto(record)}), nil
}

func (h *ConnectHandler) Resolve(ctx context.Context, req *connect.Request[deploymentv1.ResolveRequest]) (*connect.Response[deploymentv1.ResolveResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment lifecycle is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id is required"))
	}
	record, body, err := h.service.Resolve(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.ResolveResponse{Deployment: toProto(record), Content: body}), nil
}

func (h *ConnectHandler) Renew(ctx context.Context, req *connect.Request[deploymentv1.RenewRequest]) (*connect.Response[deploymentv1.RenewResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment lifecycle is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id is required"))
	}
	record, err := h.service.Renew(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.RenewResponse{Deployment: toProto(record)}), nil
}

func (h *ConnectHandler) Teardown(ctx context.Context, req *connect.Request[deploymentv1.TeardownRequest]) (*connect.Response[deploymentv1.TeardownResponse], error) {
	if h.service == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("deployment lifecycle is unavailable"))
	}
	if req.Msg == nil || !deploymentIDPattern.MatchString(req.Msg.Id) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("valid deployment id is required"))
	}
	record, err := h.service.Teardown(ctx, req.Msg.Id)
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	return connect.NewResponse(&deploymentv1.TeardownResponse{Deployment: toProto(record)}), nil
}

func toProto(record core.Record) *deploymentv1.DeploymentReceipt {
	pendingContentID := ""
	if record.PendingStorage != nil {
		pendingContentID = record.PendingStorage.CID
	}
	result := &deploymentv1.DeploymentReceipt{
		Id: record.ID, StorageProvider: record.Storage.Provider, ContentId: record.Storage.CID,
		ContentUri: record.Storage.URI, EntryPath: record.Storage.EntryPath, State: record.State, ComputeReference: record.ComputeReference,
		PendingContentId: pendingContentID,
		Names:            make([]*deploymentv1.NamedContent, 0, len(record.Names)),
	}
	for _, name := range record.Names {
		result.Names = append(result.Names, &deploymentv1.NamedContent{Provider: name.Provider, Name: name.Name, Target: name.Target})
	}
	return result
}
