package deployment

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	deploymentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment"
	deploymentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment/deployment_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

const GroupName = "deployment"

// A 64 MiB CAR expands by roughly one third when encoded as protobuf JSON.
const maxPortableFileSize = 90 * 1024 * 1024

type handlers struct {
	client deploymentconnect.DeploymentServiceClient
}

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	h := &handlers{client: deploymentconnect.NewDeploymentServiceClient(httpClient, baseURL)}
	service := deploymentconnect.DeploymentServiceName + "."
	bindings := map[string]cliapp.PrimitiveHandler{
		service + "Deploy":   cliapp.ProtoMutation(h.deployCall, h.deployReport),
		service + "Update":   cliapp.ProtoMutation(h.updateCall, h.updateReport),
		service + "Get":      cliapp.ProtoList(h.getCall, h.getReport),
		service + "Resolve":  cliapp.ProtoList(h.resolveCall, h.resolveReport),
		service + "Renew":    cliapp.ProtoMutation(h.renewCall, h.renewReport),
		service + "Teardown": cliapp.ProtoMutation(h.teardownCall, h.teardownReport),
		service + "Export":   cliapp.ProtoMutation(h.exportCall, h.exportReport),
		service + "Restore":  cliapp.ProtoMutation(h.restoreCall, h.restoreReport),
	}
	group, err := cliapp.LoadFromManifestPrimitives(manifest, GroupName, bindings)
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("deployment: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) exportCall(ctx cliapp.OperationContext) (*deploymentv1.ExportResponse, error) {
	path := ctx.Flag("output")
	// O_EXCL makes the operation fail for existing files and symlinks alike; the
	// exported portable document contains local naming authority material.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, fmt.Errorf("create portable export securely (destination must not exist): %w", err)
	}
	resp, err := h.client.Export(context.Background(), connect.NewRequest(&deploymentv1.ExportRequest{Id: ctx.Flag("id")}))
	if err != nil {
		_ = file.Close()
		_ = os.Remove(path)
		return nil, cliapp.WrapAPIError("export deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Portable == nil {
		_ = file.Close()
		_ = os.Remove(path)
		return nil, fmt.Errorf("server returned no portable deployment")
	}
	data, err := protojson.Marshal(resp.Msg.Portable)
	if err == nil && len(data) > maxPortableFileSize {
		err = fmt.Errorf("portable export exceeds %d MiB limit", maxPortableFileSize/(1024*1024))
	}
	if err == nil {
		_, err = file.Write(data)
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return nil, fmt.Errorf("write portable export: %w", err)
	}
	return resp.Msg, nil
}

func (h *handlers) exportReport(_ cliapp.OperationContext, msg *deploymentv1.ExportResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Exported deployment %s to a private portable file.", msg.GetPortable().GetDeployment().GetId())}, Changes: []string{"The portable file includes local recovery authority material. It was created with owner-only permissions; keep it private."}}
}

func (h *handlers) restoreCall(ctx cliapp.OperationContext) (*deploymentv1.RestoreResponse, error) {
	path := ctx.Flag("file")
	info, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("inspect portable input: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 || info.Size() <= 0 || info.Size() > maxPortableFileSize {
		return nil, fmt.Errorf("portable input must be a regular, non-symlink file between 1 byte and %d MiB", maxPortableFileSize/(1024*1024))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open portable input: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxPortableFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("read portable input: %w", err)
	}
	if len(data) == 0 || len(data) > maxPortableFileSize {
		return nil, fmt.Errorf("portable input exceeds size limit or is empty")
	}
	portable := &deploymentv1.PortableDeployment{}
	if err := protojson.Unmarshal(data, portable); err != nil {
		return nil, fmt.Errorf("parse portable protobuf JSON: %w", err)
	}
	resp, err := h.client.Restore(context.Background(), connect.NewRequest(&deploymentv1.RestoreRequest{Portable: portable}))
	if err != nil {
		return nil, cliapp.WrapAPIError("restore deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no restored deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) restoreReport(_ cliapp.OperationContext, msg *deploymentv1.RestoreResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Restored deployment %s from portable state.", msg.GetDeployment().GetId())}, Changes: []string{formatReceipt(msg.GetDeployment()), "Local authority material was sent to the configured local deployment service; keep the source file private."}}
}

func (h *handlers) updateCall(ctx cliapp.OperationContext) (*deploymentv1.UpdateResponse, error) {
	carPath := ctx.Flag("car-file")
	if !strings.EqualFold(filepath.Ext(carPath), ".car") {
		return nil, fmt.Errorf("--car-file must name a .car archive")
	}
	info, err := os.Stat(carPath)
	if err != nil {
		return nil, fmt.Errorf("inspect update CAR: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64*1024*1024 {
		return nil, fmt.Errorf("update CAR must be a regular file between 1 byte and 64 MiB")
	}
	car, err := os.ReadFile(carPath)
	if err != nil {
		return nil, fmt.Errorf("read update CAR: %w", err)
	}
	resp, err := h.client.Update(context.Background(), connect.NewRequest(&deploymentv1.UpdateRequest{
		Id: ctx.Flag("id"), UpdateId: ctx.Flag("update-id"), ExpectedContentId: ctx.Flag("expected-content-id"),
		EntryPath: ctx.Flag("entry-path"), ArtifactCar: car,
	}))
	if err != nil {
		return nil, cliapp.WrapAPIError("update deployment release", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no updated deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) updateReport(_ cliapp.OperationContext, msg *deploymentv1.UpdateResponse) cliapp.MutationReport {
	d := msg.GetDeployment()
	return cliapp.MutationReport{
		Result:      []string{fmt.Sprintf("Updated deployment %s to %s.", d.GetId(), d.GetContentUri())},
		Changes:     []string{formatReceipt(d), "The name target was read back through the configured local naming adapter."},
		NextCommand: []string{fmt.Sprintf("`decentralized-deploy deployment resolve %s` — verify the exact new entry bytes", d.GetId())},
	}
}

func (h *handlers) deployCall(ctx cliapp.OperationContext) (*deploymentv1.DeployResponse, error) {
	resp, err := h.client.Deploy(context.Background(), connect.NewRequest(&deploymentv1.DeployRequest{Id: ctx.Flag("id"), Name: ctx.Flag("name"), ComputeReference: ctx.Flag("compute-reference"), StorageProvider: ctx.Flag("storage-provider"), EntryPath: ctx.Flag("entry-path")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("deploy reference bundle", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) deployReport(_ cliapp.OperationContext, msg *deploymentv1.DeployResponse) cliapp.MutationReport {
	d := msg.GetDeployment()
	if d.GetStorageProvider() == "turbo-sandbox" {
		return cliapp.MutationReport{
			Result:  []string{fmt.Sprintf("Uploaded synthetic reference content to the free ar.io sandbox as %s.", d.GetId())},
			Changes: []string{formatReceipt(d), "Sandbox content is public and ephemeral; this scenario cannot guarantee remote deletion."},
			NextCommand: []string{
				fmt.Sprintf("`decentralized-deploy deployment resolve %s` — verify exact content retrieval", d.GetId()),
				fmt.Sprintf("`decentralized-deploy deployment teardown %s` — remove the local lifecycle receipt (the sandbox copy may remain until purged)", d.GetId()),
			},
		}
	}
	return cliapp.MutationReport{
		Result:  []string{fmt.Sprintf("Deployed reference %s to %s.", d.GetId(), d.GetContentUri())},
		Changes: []string{formatReceipt(d)},
		NextCommand: []string{
			fmt.Sprintf("`decentralized-deploy deployment resolve %s` — verify exact content retrieval", d.GetId()),
			fmt.Sprintf("`decentralized-deploy deployment renew %s` — renew the active references", d.GetId()),
		},
	}
}

func (h *handlers) getCall(ctx cliapp.OperationContext) (*deploymentv1.GetResponse, error) {
	resp, err := h.client.Get(context.Background(), connect.NewRequest(&deploymentv1.GetRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) getReport(_ cliapp.OperationContext, msg *deploymentv1.GetResponse) cliapp.ListReport {
	d := msg.GetDeployment()
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Deployment %s.", d.GetId())}, ResultsHeading: "Lifecycle receipt", Results: []string{formatReceipt(d)}}
}

func (h *handlers) resolveCall(ctx cliapp.OperationContext) (*deploymentv1.ResolveResponse, error) {
	resp, err := h.client.Resolve(context.Background(), connect.NewRequest(&deploymentv1.ResolveRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("resolve deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no resolved deployment")
	}
	return resp.Msg, nil
}

func (h *handlers) resolveReport(_ cliapp.OperationContext, msg *deploymentv1.ResolveResponse) cliapp.ListReport {
	d := msg.GetDeployment()
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Resolved %d exact bytes for %s (%s).", len(msg.GetContent()), d.GetId(), d.GetContentUri())},
		ResultsHeading: "Resolved content",
		Results:        []string{string(msg.GetContent())},
	}
}

func (h *handlers) renewCall(ctx cliapp.OperationContext) (*deploymentv1.RenewResponse, error) {
	resp, err := h.client.Renew(context.Background(), connect.NewRequest(&deploymentv1.RenewRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("renew deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no renewed deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) renewReport(_ cliapp.OperationContext, msg *deploymentv1.RenewResponse) cliapp.MutationReport {
	d := msg.GetDeployment()
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Renewed deployment %s.", d.GetId())}, Changes: []string{formatReceipt(d)}, NextCommand: []string{fmt.Sprintf("`decentralized-deploy deployment get %s` — inspect the receipt", d.GetId())}}
}

func (h *handlers) teardownCall(ctx cliapp.OperationContext) (*deploymentv1.TeardownResponse, error) {
	resp, err := h.client.Teardown(context.Background(), connect.NewRequest(&deploymentv1.TeardownRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("teardown deployment", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.Deployment == nil {
		return nil, fmt.Errorf("server returned no torn-down deployment receipt")
	}
	return resp.Msg, nil
}

func (h *handlers) teardownReport(_ cliapp.OperationContext, msg *deploymentv1.TeardownResponse) cliapp.MutationReport {
	d := msg.GetDeployment()
	if d.GetStorageProvider() == "turbo-sandbox" {
		return cliapp.MutationReport{Result: []string{fmt.Sprintf("Removed local lifecycle state for %s; the ar.io sandbox copy may remain until its ephemeral retention window expires.", d.GetId())}, Changes: []string{formatReceipt(d)}}
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Tore down deployment %s.", d.GetId())}, Changes: []string{formatReceipt(d)}, NextCommand: []string{"`decentralized-deploy deployment deploy --id <stable-id> --name <ens.eth-or-arns-name>` — create another deployment"}}
}

func formatReceipt(d *deploymentv1.DeploymentReceipt) string {
	result := fmt.Sprintf("id=%s state=%s compute=%s storage=%s uri=%s cid=%s", d.GetId(), d.GetState(), d.GetComputeReference(), d.GetStorageProvider(), d.GetContentUri(), d.GetContentId())
	for _, name := range d.GetNames() {
		result += fmt.Sprintf("\n%s name=%s target=%s", name.GetProvider(), name.GetName(), name.GetTarget())
	}
	if len(d.GetNames()) == 0 {
		result += "\nnaming adapters: none configured"
	}
	return result
}
