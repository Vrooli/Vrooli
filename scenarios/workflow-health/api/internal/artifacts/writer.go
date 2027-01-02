package artifacts

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/vrooli/api-core/workflows"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	"path/filepath"
	"strings"

	corestorage "github.com/vrooli/api-core/storage"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"google.golang.org/protobuf/encoding/protojson"
)

type RunArtifact struct {
	Dir        string      `json:"dir"`
	Workflow   string      `json:"workflow"`
	Timeline   string      `json:"timeline,omitempty"`
	Latest     string      `json:"latest"`
	References []Reference `json:"references,omitempty"`
}

// Reference is the provider-neutral metadata for one durable artifact. The
// latest summary is a redacted derivative: it contains no workflow payload,
// request data, or credentials, only execution identity and outcome fields.
// Consumers can safely link it into a combined evidence manifest without
// depending on Workflow Health's internal artifact layout.
type Reference struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	URI       string `json:"uri"`
	MediaType string `json:"media_type,omitempty"`
	Checksum  string `json:"checksum"`
	Redacted  bool   `json:"redacted"`
}

type WorkflowLatest = workflows.WorkflowSummary
type TimelineCounts = workflows.TimelineCounts

type Writer struct {
	scenarioDir string
	runID       string
}

func NewWriter(scenarioDir, runID string) *Writer {
	return &Writer{scenarioDir: filepath.Clean(scenarioDir), runID: strings.TrimSpace(runID)}
}

func (w *Writer) WriteWorkflow(assetID, assetPath string, timeline *bastimeline.ExecutionTimeline, latest WorkflowLatest) (RunArtifact, error) {
	if w == nil {
		return RunArtifact{}, fmt.Errorf("artifact writer is nil")
	}
	runID := w.runID
	if runID == "" {
		runID = "manual"
	}
	resolver, err := corestorage.NewResolver(corestorage.ResolverConfig{AppID: "vrooli", Profile: corestorage.ProfileAuto})
	if err != nil {
		return RunArtifact{}, fmt.Errorf("create artifact resolver: %w", err)
	}
	dir, err := resolver.EnsureArtifactDir(corestorage.Options{ScenarioID: "workflow-health"}, workflows.RunArtifact(w.scenarioDir, runID, assetID), 0o755)
	if err != nil {
		return RunArtifact{}, fmt.Errorf("create artifact dir: %w", err)
	}
	out := RunArtifact{
		Dir:      filepath.ToSlash(dir),
		Workflow: filepath.ToSlash(assetPath),
	}
	if timeline != nil {
		data, err := protojson.MarshalOptions{UseProtoNames: true, EmitUnpopulated: false}.Marshal(timeline)
		if err != nil {
			return out, fmt.Errorf("marshal timeline: %w", err)
		}
		path := filepath.Join(dir, "timeline.json")
		if err := corestorage.WriteFileAtomic(path, prettyJSON(data), 0o644); err != nil {
			return out, fmt.Errorf("publish timeline: %w", err)
		}
		out.Timeline = filepath.ToSlash(path)
	}
	path := filepath.Join(dir, "latest.json")
	latest.Summary = Counts(timeline)
	data, err := latest.SummaryBytes()
	if err != nil {
		return out, fmt.Errorf("marshal latest: %w", err)
	}
	if err := corestorage.WriteFileAtomic(path, data, 0o644); err != nil {
		return out, fmt.Errorf("publish latest: %w", err)
	}
	out.Latest = filepath.ToSlash(path)
	out.References = []Reference{{
		ID:        assetID + ":latest",
		Kind:      "workflow-summary",
		URI:       out.Latest,
		MediaType: "application/json",
		Checksum:  fmt.Sprintf("sha256:%x", sha256.Sum256(data)),
		Redacted:  latest.Error == "" && !filepath.IsAbs(latest.AssetPath),
	}}
	return out, nil
}

func Counts(timeline *bastimeline.ExecutionTimeline) TimelineCounts {
	if timeline == nil {
		return TimelineCounts{}
	}
	counts := TimelineCounts{Entries: len(timeline.GetEntries()), Logs: len(timeline.GetLogs())}
	if timeline.GetExecutionId() == "" || timeline.GetStatus() != basbase.ExecutionStatus_EXECUTION_STATUS_COMPLETED {
		return counts
	}
	for _, entry := range timeline.GetEntries() {
		ctx := entry.GetContext()
		if entry.GetNodeId() != "" && entry.GetAction().GetType() == basactions.ActionType_ACTION_TYPE_ASSERT &&
			ctx.GetExecutionId() == timeline.GetExecutionId() && ctx.GetSuccess() && ctx.GetError() == "" && ctx.GetAssertion().GetSuccess() {
			counts.PassedAssertions++
		}
	}
	return counts
}

func prettyJSON(data []byte) []byte {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return append(data, '\n')
	}
	out, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return append(data, '\n')
	}
	return append(out, '\n')
}
