// Package atlas binds the world commands to the same generated service the UI uses.
package atlas

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas/atlas_v1connect"
	"google.golang.org/protobuf/proto"
)

const GroupName = "world"

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadProtoGroupFromManifest(core, rpc.AtlasServiceName, manifest, GroupName, cliapp.ProtoBindingOptions{
		Normalize: map[string]func([]byte) ([]byte, error){"AtlasService.CommitWorld": normalizeChanges},
		Render: map[string]cliapp.Renderer{
			"AtlasService.ListWorlds":  render,
			"AtlasService.CreateWorld": render,
			"AtlasService.LoadWorld":   render,
			"AtlasService.CommitWorld": render,
			"AtlasService.ListHistory": render,
		},
	})
}

// Accept UI-style data objects and the wire-format JSON string. Keep the
// submitted bytes, including whitespace and exact numeric literals.
func normalizeChanges(body []byte) ([]byte, error) {
	if len(body) > 4<<20 {
		return nil, fmt.Errorf("change file exceeds 4 MiB")
	}
	var edits []struct {
		Kind   string          `json:"kind"`
		ID     string          `json:"id"`
		Data   json.RawMessage `json:"data"`
		JSON   *string         `json:"json"`
		Remove bool            `json:"remove"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&edits); err != nil {
		return nil, fmt.Errorf("expected an array of edits: %w", err)
	}
	if len(bytes.TrimSpace(body[dec.InputOffset():])) > 0 || len(edits) == 0 {
		return nil, fmt.Errorf("expected one nonempty array of edits")
	}
	changes := make([]*pb.Change, 0, len(edits))
	for i, e := range edits {
		raw := string(e.Data)
		if e.JSON != nil {
			if raw != "" {
				return nil, fmt.Errorf("change %d contains both data and json", i+1)
			}
			raw = *e.JSON
		}
		changes = append(changes, &pb.Change{Kind: e.Kind, Id: e.ID, Json: raw, Remove: e.Remove})
	}
	return json.Marshal(changes)
}

func worldTitle(w *pb.World) string {
	title := fmt.Sprintf("%s · %s@%d · %d documents", w.GetName(), w.GetId(), w.GetRevision(), w.GetDocumentCount())
	if w.GetSourceWorldId() != "" {
		title += fmt.Sprintf(" · from %s@%d", w.SourceWorldId, w.SourceRevision)
	}
	return title
}

func render(ctx cliapp.RunContext, msg proto.Message) error {
	if ctx.JSON() {
		return cliapp.PrintProtoJSON(ctx.Stdout(), msg)
	}
	report := cliapp.ListReport{}
	var cursor string
	switch r := msg.(type) {
	case *pb.ListWorldsResponse:
		report.ResultsHeading = "Worlds"
		for _, w := range r.Worlds {
			report.Results = append(report.Results, worldTitle(w))
		}
		cursor = r.NextCursor
	case *pb.CreateWorldResponse:
		action := "Created " + r.World.GetName()
		if r.Replayed {
			action = "First creation receipt returned. No new world created."
		}
		return cliapp.RenderProtoMutation(ctx, msg, cliapp.MutationReport{Result: []string{worldTitle(r.World)}, Changes: []string{action}, NextCommand: []string{"tech-tree-designer world load " + r.World.GetId()}})
	case *pb.LoadWorldResponse:
		report.Summary = []string{worldTitle(r.World), fmt.Sprintf("%d of %d matching documents on this page", len(r.Documents), r.Total)}
		report.ResultsHeading = "Documents"
		for _, d := range r.Documents {
			report.Results = append(report.Results, fmt.Sprintf("%s/%s · revision %d · %s", d.Kind, d.Id, d.Revision, strings.TrimSpace(d.Json)))
		}
		cursor = r.NextCursor
	case *pb.CommitWorldResponse:
		action := r.Commit.GetMessage()
		if r.Replayed {
			action = "Existing receipt returned. No additional changes."
		}
		return cliapp.RenderProtoMutation(ctx, msg, cliapp.MutationReport{Result: []string{worldTitle(r.World)}, Changes: []string{action}, NextCommand: []string{"tech-tree-designer world history " + r.World.GetId()}})
	case *pb.ListHistoryResponse:
		report.ResultsHeading = "Revisions"
		for _, c := range r.Commits {
			report.Results = append(report.Results, fmt.Sprintf("%d · %s · %s · %d changed · %s", c.Revision, c.CreatedAt, c.Message, c.Changed, c.RequestId))
		}
		cursor = r.NextCursor
	default:
		return fmt.Errorf("unrecognized workspace response %T", msg)
	}
	if len(report.Results) == 0 {
		report.Results = []string{"No matching records."}
	}
	if cursor != "" {
		report.RetrievalHints = []string{"Continue with the same filters and --cursor " + cursor}
	}
	return cliapp.RenderProtoList(ctx, msg, report)
}
