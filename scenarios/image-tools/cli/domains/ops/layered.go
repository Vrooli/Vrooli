package ops

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"

	"github.com/vrooli/cli-core/cliapp"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"

	"image-tools/cli/internal/jobstate"
	"image-tools/cli/internal/media"
	"image-tools/cli/internal/opid"
)

func (h *handlers) layeredHandler(name string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		raw, err := os.ReadFile(ctx.Flag("params-file"))
		if err != nil {
			return err
		}
		params := &opsv1.OpParams{}
		if err = protojson.Unmarshal(raw, params); err != nil {
			return fmt.Errorf("typed layered parameters: %w", err)
		}
		scene := params.GetComposite()
		if name == opid.Parallax {
			if params.GetParallax() == nil {
				return fmt.Errorf("params-file must contain parallax")
			}
			scene = params.GetParallax().GetScene()
		}
		if scene == nil {
			return fmt.Errorf("params-file must contain %s scene", name)
		}
		plates := ctx.FlagValues("plate")
		if len(plates) != len(scene.GetPlates()) {
			return fmt.Errorf("declared %d layers; supply exactly that many --plate paths", len(scene.GetPlates()))
		}
		if ctx.Flag("out") == "" {
			return fmt.Errorf("--out is required")
		}
		if name == opid.Parallax && ctx.Flag("operation-id") == "" {
			return fmt.Errorf("--operation-id is required; reuse it to recover the same job after an uncertain result")
		}
		result, err := runOpWithPlates(h.core, name, ctx.Positional("input"), "", extToFormat(ctx.Flag("out")), raw, plates, ctx.Flag("operation-id"))
		if err != nil {
			return err
		}
		if result.format == "queued" {
			fmt.Fprintf(ctx.Stderr(), "Parallax job %s accepted. Waiting once; recover with image-tools jobs get/wait/download %s.\n", result.jobID, result.jobID)
			result, err = waitParallax(h.core, result.jobID)
			if err != nil {
				return err
			}
		}
		return writeOutput(ctx, result, ctx.Flag("out"))
	}
}

func waitParallax(core *cliapp.ScenarioApp, id string) (runResult, error) {
	job, err := jobstate.WaitSuccess(context.Background(), core, id)
	if err != nil {
		return runResult{}, fmt.Errorf("wait for parallax job %s: %w", id, err)
	}
	data, err := media.Blob(context.Background(), core, job.GetResultRef(), 128<<20)
	if err != nil {
		return runResult{}, err
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != job.GetResultMeta()["sha256"] {
		return runResult{}, fmt.Errorf("parallax result digest mismatch")
	}
	return runResult{body: data, jobID: id, format: "zip", width: job.GetResultMeta()["width"], height: job.GetResultMeta()["height"]}, nil
}
