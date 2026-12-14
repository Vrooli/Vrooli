package shots

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	projectsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/projects"
	projectsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/projects/projects_v1connect"
	shotsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots"
	shotsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-studio/v1/shots/shots_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

type handlers struct {
	core   *cliapp.ScenarioApp
	client shotsconnect.ShotsServiceClient
	media  projectsconnect.ProjectsServiceClient
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, base := cliapp.NewConnectHTTPClient(core)
	return &handlers{core: core, client: shotsconnect.NewShotsServiceClient(httpClient, base), media: projectsconnect.NewProjectsServiceClient(httpClient, base)}
}

type packageCommandResult struct{ Message string }

func (h *handlers) exportPackage(ctx cliapp.OperationContext) (packageCommandResult, error) {
	shotID := ctx.Positional("id")
	revisionNumber, err := strconv.ParseInt(ctx.Flag("revision"), 10, 64)
	if err != nil || revisionNumber <= 0 {
		return packageCommandResult{}, fmt.Errorf("revision must be a positive immutable revision number")
	}
	output := strings.TrimSpace(ctx.Flag("out"))
	if output == "" {
		return packageCommandResult{}, fmt.Errorf("out is required")
	}
	shotResponse, err := h.client.GetShot(context.Background(), connect.NewRequest(&shotsv1.GetShotRequest{Id: shotID}))
	if err != nil {
		return packageCommandResult{}, cliapp.WrapAPIError("get shot for package export", err, nil)
	}
	if shotResponse.Msg.Shot == nil || shotResponse.Msg.Shot.ProjectId == "" {
		return packageCommandResult{}, errors.New("server returned incomplete shot identity")
	}
	revisionResponse, err := h.client.GetShotRevision(context.Background(), connect.NewRequest(&shotsv1.GetShotRevisionRequest{ShotId: shotID, Revision: revisionNumber}))
	if err != nil {
		return packageCommandResult{}, cliapp.WrapAPIError("get exact shot revision for package export", err, nil)
	}
	revision := revisionResponse.Msg.GetRevision()
	if revision == nil || revision.Snapshot == nil || revision.Revision != revisionNumber {
		return packageCommandResult{}, errors.New("server returned incomplete exact shot revision")
	}
	snapshotBytes, err := (protojson.MarshalOptions{UseProtoNames: false}).Marshal(revision.Snapshot)
	if err != nil {
		return packageCommandResult{}, fmt.Errorf("encode owner-native shot snapshot: %w", err)
	}
	manifest := shotPackage{Owner: "device-studio", Format: shotPackageFormat, SourceProjectID: shotResponse.Msg.Shot.ProjectId, SourceShotID: shotID, SourceRevision: revisionNumber, Name: revision.Name, NativeSchema: "vrooli.device_studio.v1.shots.ShotSnapshot", PayloadPath: "shot.json", PayloadSHA256: digest(snapshotBytes)}
	ids := snapshotMediaIDs(revision.Snapshot)
	blobs := make(map[string][]byte, len(ids))
	for _, id := range ids {
		metadataResponse, err := h.media.GetSourceMedia(context.Background(), connect.NewRequest(&projectsv1.GetSourceMediaRequest{ProjectId: shotResponse.Msg.Shot.ProjectId, Id: id}))
		if err != nil {
			return packageCommandResult{}, cliapp.WrapAPIError("get referenced source media", err, nil)
		}
		media := metadataResponse.Msg.GetSourceMedia()
		if media == nil || media.Id != id || media.ProjectId != shotResponse.Msg.Shot.ProjectId || media.SizeBytes <= 0 || !validSHA256(media.Sha256) {
			return packageCommandResult{}, fmt.Errorf("source media %q returned incomplete or invalid metadata", id)
		}
		path := "/projects/" + url.PathEscape(media.ProjectId) + "/media/" + url.PathEscape(media.Id) + "/content"
		blob, err := h.core.GetWithoutTimeout(path, nil)
		if err != nil {
			return packageCommandResult{}, fmt.Errorf("download referenced source media %q: %w", id, err)
		}
		sum := sha256.Sum256(blob)
		if int64(len(blob)) != media.SizeBytes || hex.EncodeToString(sum[:]) != media.Sha256 {
			return packageCommandResult{}, fmt.Errorf("downloaded source media %q did not match owner metadata", id)
		}
		manifest.Media = append(manifest.Media, packageMedia{SourceMediaID: id, OriginalName: media.OriginalFilename, MediaType: media.MediaType, SizeBytes: media.SizeBytes, SHA256: media.Sha256})
		blobs[id] = blob
	}
	manifest, err = writeShotPackage(output, manifest, snapshotBytes, blobs)
	if err != nil {
		return packageCommandResult{}, err
	}
	verified, _, err := verifyShotPackage(output)
	if err != nil {
		return packageCommandResult{}, fmt.Errorf("verify written shot package: %w", err)
	}
	return packageCommandResult{Message: fmt.Sprintf("Exported %s revision %d with %d project media item(s) to %s (package sha256 %s).", shotID, revisionNumber, len(verified.Media), output, verified.PackageSHA256)}, nil
}

func (h *handlers) verifyPackage(ctx cliapp.OperationContext) (packageCommandResult, error) {
	root := strings.TrimSpace(ctx.Flag("bundle"))
	p, _, err := verifyShotPackage(root)
	if err != nil {
		return packageCommandResult{}, err
	}
	return packageCommandResult{Message: fmt.Sprintf("Verified %s: shot %s revision %d, %d media item(s), package sha256 %s.", p.Format, p.SourceShotID, p.SourceRevision, len(p.Media), p.PackageSHA256)}, nil
}

func (h *handlers) importPackage(ctx cliapp.OperationContext) (packageCommandResult, error) {
	root := strings.TrimSpace(ctx.Flag("bundle"))
	p, snapshot, err := verifyShotPackage(root)
	if err != nil {
		return packageCommandResult{}, err
	}
	projectID := strings.TrimSpace(ctx.Flag("project-id"))
	name := strings.TrimSpace(ctx.Flag("name"))
	if projectID == "" || name == "" {
		return packageCommandResult{}, errors.New("project-id and name are required")
	}
	remap := make(map[string]string, len(p.Media))
	importedMedia := make(map[string]*projectsv1.SourceMedia, len(p.Media))
	for _, item := range p.Media {
		filePath := filepath.Join(root, filepath.FromSlash(item.Path))
		blob, err := os.ReadFile(filePath)
		if err != nil {
			return packageCommandResult{}, fmt.Errorf("read package media %q: %w", item.SourceMediaID, err)
		}
		if int64(len(blob)) != item.SizeBytes || digest(blob) != item.SHA256 {
			return packageCommandResult{}, fmt.Errorf("package media %q changed after verification", item.SourceMediaID)
		}
		responseBytes, uploadErr := cliapp.UploadFile(h.core, "/projects/"+url.PathEscape(projectID)+"/media", nil, cliapp.UploadedFile{Name: filepath.Base(item.OriginalName), ContentType: item.MediaType, Reader: bytes.NewReader(blob)})
		if uploadErr != nil {
			return packageCommandResult{}, cliapp.WrapAPIError("restore package source media", uploadErr, nil)
		}
		response, err := cliapp.DecodeUploadResponse[*projectsv1.UploadSourceMediaResponse](responseBytes)
		if err != nil {
			return packageCommandResult{}, err
		}
		media := response.GetSourceMedia()
		if media == nil || media.ProjectId != projectID || media.SizeBytes != item.SizeBytes || media.Sha256 != item.SHA256 || media.MediaType != item.MediaType {
			return packageCommandResult{}, fmt.Errorf("receiver media import for %q did not preserve the verified bytes and media type", item.SourceMediaID)
		}
		if media.Kind == projectsv1.SourceMediaKind_SOURCE_MEDIA_KIND_VIDEO {
			media, err = h.awaitVideoInspection(projectID, media.Id)
			if err != nil {
				return packageCommandResult{}, fmt.Errorf("package media %q was uploaded as %s but its new project inspection did not finish: %w", item.SourceMediaID, media.GetId(), err)
			}
		}
		remap[item.SourceMediaID] = media.Id
		importedMedia[item.SourceMediaID] = media
	}
	if err := remapSnapshotMedia(snapshot, remap); err != nil {
		return packageCommandResult{}, err
	}
	if err := rebindImportedVideoTiming(snapshot, importedMedia); err != nil {
		return packageCommandResult{}, err
	}
	created, err := h.client.CreateShot(context.Background(), connect.NewRequest(&shotsv1.CreateShotRequest{ProjectId: projectID, Name: name, Snapshot: snapshot}))
	if err != nil {
		return packageCommandResult{}, cliapp.WrapAPIError("create imported shot through ShotsService", err, nil)
	}
	if created.Msg.GetShot() == nil || created.Msg.GetRevision() == nil {
		return packageCommandResult{}, errors.New("server returned incomplete imported shot")
	}
	return packageCommandResult{Message: fmt.Sprintf("Imported package shot as %s revision %d in project %s after restoring %d media item(s).", created.Msg.Shot.Id, created.Msg.Revision.Revision, projectID, len(remap))}, nil
}

func (h *handlers) awaitVideoInspection(projectID, mediaID string) (*projectsv1.SourceMedia, error) {
	deadline := time.Now().Add(5 * time.Minute)
	for {
		response, err := h.media.GetSourceMedia(context.Background(), connect.NewRequest(&projectsv1.GetSourceMediaRequest{ProjectId: projectID, Id: mediaID}))
		if err != nil {
			return nil, cliapp.WrapAPIError("check imported video inspection", err, nil)
		}
		media := response.Msg.GetSourceMedia()
		if media == nil {
			return nil, errors.New("owner returned no imported source media")
		}
		switch media.Readiness {
		case projectsv1.MediaReadiness_MEDIA_READINESS_READY:
			if media.InspectionReceipt == nil || media.InspectionReceipt.Classification != "accepted" {
				return nil, errors.New("video inspection is ready without an accepted receipt")
			}
			return media, nil
		case projectsv1.MediaReadiness_MEDIA_READINESS_REJECTED:
			return nil, fmt.Errorf("video inspection rejected the bytes: %s %s", media.InspectionIssueCode, media.InspectionIssueMessage)
		}
		if time.Now().After(deadline) {
			return nil, errors.New("timed out waiting for source inspection; the imported media item remains in the target project")
		}
		time.Sleep(time.Second)
	}
}

func rebindImportedVideoTiming(snapshot *shotsv1.ShotSnapshot, imported map[string]*projectsv1.SourceMedia) error {
	timing := snapshot.GetVideoTiming()
	if timing == nil {
		return nil
	}
	media := imported[timing.GetSourceMediaId()]
	if media == nil || media.Kind != projectsv1.SourceMediaKind_SOURCE_MEDIA_KIND_VIDEO {
		return fmt.Errorf("shot package video source %q is not in its restored media set", timing.GetSourceMediaId())
	}
	r := media.GetInspectionReceipt()
	if r == nil || r.Classification != "accepted" || r.TimeBaseNumerator == nil || r.TimeBaseDenominator == nil || r.StreamStartPts == nil || r.SourceEndPts == nil || r.LastFrameDurationTicks == nil || r.VideoStreamIndex == nil {
		return errors.New("restored video does not have complete accepted source-clock facts")
	}
	timing.SourceSha256 = media.Sha256
	timing.SourceSizeBytes = media.SizeBytes
	timing.InspectionJobId = r.JobId
	timing.InspectionAttemptId = r.AttemptId
	timing.InspectionReceiptId = r.Id
	timing.InspectionReceiptSha256 = r.Sha256
	timing.ClockArtifactId = r.ClockArtifactRef
	timing.ClockSha256 = r.ClockSha256
	timing.ClockSizeBytes = r.ClockArtifactSizeBytes
	timing.SelectedVideoStream = r.GetVideoStreamIndex()
	timing.TimeBaseNum = r.GetTimeBaseNumerator()
	timing.TimeBaseDen = r.GetTimeBaseDenominator()
	timing.StreamStartPts = r.StreamStartPts
	timing.SourceEndPts = r.GetSourceEndPts()
	timing.LastFrameDurationTicks = r.GetLastFrameDurationTicks()
	// A sample binding is a receipt from the source project's render history.
	// The portable package carries source media and the authored timing only.
	timing.SampleBinding = nil
	return nil
}

func packageCommandReport(_ cliapp.OperationContext, result packageCommandResult) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{result.Message}}
}

func readSnapshot(path string) (*shotsv1.ShotSnapshot, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("snapshot is required; pass a proto-JSON file path or - for stdin")
	}
	var data []byte
	var err error
	if path == "-" {
		data, err = io.ReadAll(os.Stdin)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, fmt.Errorf("read snapshot: %w", err)
	}
	snapshot := &shotsv1.ShotSnapshot{}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: false}).Unmarshal(data, snapshot); err != nil {
		return nil, fmt.Errorf("parse typed ShotSnapshot proto JSON: %w", err)
	}
	return snapshot, nil
}

func (h *handlers) createCall(ctx cliapp.OperationContext) (*shotsv1.CreateShotResponse, error) {
	snapshot, err := readSnapshot(ctx.Flag("snapshot"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.CreateShot(context.Background(), connect.NewRequest(&shotsv1.CreateShotRequest{ProjectId: ctx.Flag("project-id"), Name: ctx.Flag("name"), Snapshot: snapshot}))
	if err != nil {
		return nil, cliapp.WrapAPIError("create shot", err, nil)
	}
	if resp.Msg.Shot == nil || resp.Msg.Revision == nil {
		return nil, fmt.Errorf("server returned an incomplete shot response")
	}
	return resp.Msg, nil
}

func (h *handlers) createReport(_ cliapp.OperationContext, msg *shotsv1.CreateShotResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Created shot %s at revision %d.", msg.Shot.Id, msg.Revision.Revision)}, Changes: []string{formatRevision(msg.Revision)}, NextCommand: []string{fmt.Sprintf("`shots get %s` — inspect this shot", msg.Shot.Id)}}
}

func (h *handlers) saveCall(ctx cliapp.OperationContext) (*shotsv1.SaveShotResponse, error) {
	revision, err := strconv.ParseInt(ctx.Flag("expected-revision"), 10, 64)
	if err != nil || revision <= 0 {
		return nil, fmt.Errorf("expected-revision must be a positive integer")
	}
	snapshot, err := readSnapshot(ctx.Flag("snapshot"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.SaveShot(context.Background(), connect.NewRequest(&shotsv1.SaveShotRequest{ShotId: ctx.Positional("id"), ExpectedRevision: revision, Name: ctx.Flag("name"), Snapshot: snapshot}))
	if err != nil {
		if detail, ok := shotConflict(err); ok {
			return nil, detail
		}
		return nil, cliapp.WrapAPIError("save shot", err, nil)
	}
	if resp.Msg.Shot == nil || resp.Msg.Revision == nil {
		return nil, fmt.Errorf("server returned an incomplete shot response")
	}
	return resp.Msg, nil
}

func (h *handlers) saveReport(_ cliapp.OperationContext, msg *shotsv1.SaveShotResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Saved shot %s at revision %d.", msg.Shot.Id, msg.Revision.Revision)}, Changes: []string{formatRevision(msg.Revision)}}
}

func (h *handlers) listCall(ctx cliapp.OperationContext) (*shotsv1.ListShotsResponse, error) {
	size, err := parsePageSize(ctx.Flag("page-size"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.ListShots(context.Background(), connect.NewRequest(&shotsv1.ListShotsRequest{ProjectId: ctx.Flag("project-id"), PageSize: size, PageToken: ctx.Flag("page-token")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list shots", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) listReport(ctx cliapp.OperationContext, msg *shotsv1.ListShotsResponse) cliapp.ListReport {
	rows := make([]string, 0, len(msg.Shots))
	for _, s := range msg.Shots {
		rows = append(rows, formatShot(s))
	}
	hints := []string{}
	if msg.NextPageToken != "" {
		hints = append(hints, fmt.Sprintf("`shots list --project-id %s --page-token %s` — next page", ctx.Flag("project-id"), msg.NextPageToken))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d shot(s).", len(rows))}, ResultsHeading: "Shots", Results: rows, RetrievalHints: hints}
}

func (h *handlers) getCall(ctx cliapp.OperationContext) (*shotsv1.GetShotResponse, error) {
	resp, err := h.client.GetShot(context.Background(), connect.NewRequest(&shotsv1.GetShotRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get shot", err, nil)
	}
	if resp.Msg.Shot == nil || resp.Msg.Head == nil {
		return nil, fmt.Errorf("server returned an incomplete shot response")
	}
	return resp.Msg, nil
}

func (h *handlers) getReport(_ cliapp.OperationContext, msg *shotsv1.GetShotResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Opened shot."}, ResultsHeading: "Shot", Results: []string{formatShot(msg.Shot), formatRevision(msg.Head)}}
}

func (h *handlers) revisionsCall(ctx cliapp.OperationContext) (*shotsv1.ListShotRevisionsResponse, error) {
	size, err := parsePageSize(ctx.Flag("page-size"))
	if err != nil {
		return nil, err
	}
	resp, err := h.client.ListShotRevisions(context.Background(), connect.NewRequest(&shotsv1.ListShotRevisionsRequest{ShotId: ctx.Positional("id"), PageSize: size, PageToken: ctx.Flag("page-token")}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list shot revisions", err, nil)
	}
	return resp.Msg, nil
}

func parsePageSize(raw string) (int32, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 50, nil
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid page-size: %w", err)
	}
	return int32(n), nil
}

func (h *handlers) revisionsReport(ctx cliapp.OperationContext, msg *shotsv1.ListShotRevisionsResponse) cliapp.ListReport {
	rows := make([]string, 0, len(msg.Revisions))
	for _, r := range msg.Revisions {
		rows = append(rows, formatRevision(r))
	}
	hints := []string{}
	if msg.NextPageToken != "" {
		hints = append(hints, fmt.Sprintf("`shots revisions %s --page-token %s` — next page", ctx.Positional("id"), msg.NextPageToken))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Found %d revision(s).", len(rows))}, ResultsHeading: "Shot revisions", Results: rows, RetrievalHints: hints}
}

func (h *handlers) revisionCall(ctx cliapp.OperationContext) (*shotsv1.GetShotRevisionResponse, error) {
	revision, e := strconv.ParseInt(ctx.Flag("revision"), 10, 64)
	if e != nil || revision <= 0 {
		return nil, fmt.Errorf("revision must be a positive integer")
	}
	resp, err := h.client.GetShotRevision(context.Background(), connect.NewRequest(&shotsv1.GetShotRevisionRequest{ShotId: ctx.Positional("id"), Revision: revision}))
	if err != nil {
		return nil, cliapp.WrapAPIError("get shot revision", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) revisionReport(_ cliapp.OperationContext, msg *shotsv1.GetShotRevisionResponse) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{"Loaded immutable revision."}, ResultsHeading: "Shot revision", Results: []string{formatRevision(msg.Revision)}}
}

func (h *handlers) compileCall(ctx cliapp.OperationContext) (*shotsv1.CompileShotResponse, error) {
	revision, e := strconv.ParseInt(ctx.Flag("revision"), 10, 64)
	if e != nil || revision <= 0 {
		return nil, fmt.Errorf("revision must be a positive integer")
	}
	resp, err := h.client.CompileShot(context.Background(), connect.NewRequest(&shotsv1.CompileShotRequest{ShotId: ctx.Positional("id"), Revision: revision}))
	if err != nil {
		return nil, cliapp.WrapAPIError("compile shot", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) compileReport(_ cliapp.OperationContext, msg *shotsv1.CompileShotResponse) cliapp.ListReport {
	if msg.Compiled == nil {
		return cliapp.ListReport{Summary: []string{"Server returned no compiled shot."}}
	}
	state := "render eligible"
	if !msg.Compiled.RenderEligible {
		state = "render blocked"
	}
	return cliapp.ListReport{Summary: []string{state}, ResultsHeading: "Compiled shot", Results: []string{
		fmt.Sprintf("%s revision=%d profile=%s recipe=%s", msg.Compiled.ShotId, msg.Compiled.Revision, msg.Compiled.CompositorProfile, msg.Compiled.RecipeSha256),
		fmt.Sprintf("scene=%s (%s) presentation=%s (%s)", msg.Compiled.SceneSha256, msg.Compiled.SceneVersion, msg.Compiled.PresentationSha256, msg.Compiled.PresentationVersion),
		formatIssues(msg.Compiled.Issues),
	}}
}

func (h *handlers) validateCall(ctx cliapp.OperationContext) (*shotsv1.ValidateShotResponse, error) {
	snapshot, e := readSnapshot(ctx.Flag("snapshot"))
	if e != nil {
		return nil, e
	}
	resp, err := h.client.ValidateShot(context.Background(), connect.NewRequest(&shotsv1.ValidateShotRequest{ProjectId: ctx.Flag("project-id"), Snapshot: snapshot}))
	if err != nil {
		return nil, cliapp.WrapAPIError("validate shot", err, nil)
	}
	return resp.Msg, nil
}

func (h *handlers) validateReport(_ cliapp.OperationContext, msg *shotsv1.ValidateShotResponse) cliapp.ListReport {
	state := "render eligible"
	if !msg.RenderEligible {
		state = "render blocked"
	}
	return cliapp.ListReport{Summary: []string{state}, ResultsHeading: "Validation", Results: []string{formatIssues(msg.Issues)}}
}

func shotConflict(err error) (error, bool) {
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != connect.CodeAborted {
		return nil, false
	}
	for _, detail := range ce.Details() {
		value, e := detail.Value()
		if e != nil {
			continue
		}
		if conflict, ok := value.(*shotsv1.ShotConflict); ok {
			return fmt.Errorf("shot %s revision conflict: expected %d, current %d", conflict.ShotId, conflict.ExpectedRevision, conflict.CurrentRevision), true
		}
	}
	return nil, false
}

func formatShot(s *shotsv1.Shot) string {
	if s == nil {
		return "(nil)"
	}
	return fmt.Sprintf("%s — %s [revision=%d]", s.Id, s.Name, s.HeadRevision)
}

func formatRevision(r *shotsv1.ShotRevision) string {
	if r == nil {
		return "(nil)"
	}
	return fmt.Sprintf("revision=%d name=%q eligible=%t recipe=%s", r.Revision, r.Name, r.RenderEligible, r.RecipeSha256)
}

func formatIssues(issues []*shotsv1.ShotIssue) string {
	if len(issues) == 0 {
		return "No blocking issues."
	}
	parts := make([]string, 0, len(issues))
	for _, i := range issues {
		parts = append(parts, fmt.Sprintf("%s: %s", i.FieldPath, i.Summary))
	}
	return strings.Join(parts, "; ")
}

var _ io.Reader = (*os.File)(nil)
