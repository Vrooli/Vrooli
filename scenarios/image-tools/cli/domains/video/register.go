package video

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
)

func Register(core *cliapp.ScenarioApp) cliapp.SubcommandGroup {
	return cliapp.SubcommandGroup{
		Name: "video", Description: "Submit local video jobs",
		Subcommands: []cliapp.Command{
			command(core, "analyze", "Measure clip metadata, frame quality and sample differences"),
			command(core, "animate", "Generate a short video from a consented still image"),
			command(core, "appearance", "Queue consented hair or upper-clothing appearance transfer"),
			command(core, "generate", "Queue local text-to-video generation"),
			command(core, "assemble", "Encode a parallax sequence ZIP into an MP4"),
			command(core, "join", "Join two clips in order on a shared canvas"),
			command(core, "edit", "Queue a video edit, restoration or freeze-frame extension"),
			command(core, "continue", "Generate motion after a consented source clip"),
			command(core, "export-animation", "Export a short clip as a looping GIF or animated PNG"),
			command(core, "segment", "Track a first-frame point selection to mask, isolate, or recolor it"),
			command(core, "ocr", "Read onscreen text at specified clip timestamps"),
			command(core, "stills", "Extract a PNG still or contact sheet at specified clip timestamps"),
			command(core, "face-swap", "Queue a consented face swap for one tracked subject"),
		},
	}
}

func command(core *cliapp.ScenarioApp, name, description string) cliapp.Command {
	args := cliapp.ArgSchema{
		Positionals: []cliapp.Positional{{Name: "input", Required: true, Description: "Path to the target clip"}},
		Flags:       []cliapp.Flag{{Name: "operation-id", Description: "Optional idempotency key for a safe retry"}},
	}
	switch name {
	case "generate":
		args.Positionals = nil
		args.Flags = append(args.Flags, cliapp.Flag{Name: "params", Required: true, Description: "Native video generation parameters as JSON for the configured model"})
	case "assemble":
		args.Positionals[0].Description = "Path to the parallax sequence ZIP"
	case "face-swap", "appearance":
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "reference", Required: true, Description: "Path to the reference portrait"},
			cliapp.Flag{Name: "consent-affirmed", Bool: true, Description: "Affirm consent for the reference and everyone depicted in the target clip"},
			cliapp.Flag{Name: "fps", Default: "24", Description: "Output frame rate from 1 through 60"},
		)
		if name == "appearance" {
			args.Flags = append(args.Flags,
				cliapp.Flag{Name: "parts", Required: true, Description: "Comma-separated hair or upper-clothes"},
				cliapp.Flag{Name: "prompt", Description: "Optional edit instructions for the VACE profile"},
			)
			break
		}
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "source-face", Default: "0", Description: "Zero-based reference face index, largest face first"},
			cliapp.Flag{Name: "target-face", Default: "0", Description: "Zero-based target face index on the first frame, largest face first"},
		)
	case "animate":
		args.Positionals[0].Description = "Path to the first-frame PNG, JPEG or WebP image"
		fallthrough
	case "continue":
		args.Flags = append(args.Flags, cliapp.Flag{Name: "params", Required: true, Description: "Conditioned generation JSON, including prompt, fps, seed and consent_affirmed"})
	case "export-animation":
		args.Flags = append(args.Flags, cliapp.Flag{Name: "params", Required: true, Description: "Animated export JSON, including format (gif or apng)"})
	case "segment":
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "params", Required: true, Description: "Tracking JSON, including normalized first-frame points and fps"},
			cliapp.Flag{Name: "background", Description: "Path to a replacement still when use_background_image is set"},
		)
	case "ocr":
		args.Flags = append(args.Flags, cliapp.Flag{Name: "params", Required: true, Description: "Frame selection JSON with timestamps_ms and optional PaddleOCR max_detector_side"})
	case "analyze":
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "params", Required: true, Description: "Analysis JSON with timestamps_ms or all_frames and optional compare_reference"},
			cliapp.Flag{Name: "next", Description: "Path to the matched reference clip when compare_reference is set"},
		)
	case "stills":
		args.Flags = append(args.Flags, cliapp.Flag{Name: "params", Required: true, Description: "Frame selection JSON, including timestamps_ms"})
	case "join":
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "next", Required: true, Description: "Path to the second clip"},
			cliapp.Flag{Name: "params", Required: true, Description: "Join JSON with width, height and fps"},
		)
	case "edit":
		args.Flags = append(args.Flags,
			cliapp.Flag{Name: "params", Default: "{}", Description: "Video edit JSON including ordered frame operations and timed overlays (requires fps)"},
			cliapp.Flag{Name: "overlay", Description: "Path to the still used by use_overlay_image frame operations"},
		)
	}
	return cliapp.Command{
		Name: name, Description: description, NeedsAPI: true, Args: args,
		RunCtx: func(ctx cliapp.RunContext) error {
			var supplemental string
			var params []byte
			switch name {
			case "face-swap", "appearance":
				if !ctx.BoolFlag("consent-affirmed") {
					return fmt.Errorf("modeled video edits require --consent-affirmed")
				}
				values := map[string]any{"consent_affirmed": true}
				names := []string{"fps"}
				if name == "face-swap" {
					names = append(names, "source-face", "target-face")
				} else {
					parts := strings.Split(ctx.Flag("parts"), ",")
					seen := map[string]bool{}
					for i, part := range parts {
						part = strings.TrimSpace(part)
						if (part != "hair" && part != "upper-clothes") || seen[part] {
							return fmt.Errorf("--parts accepts hair, upper-clothes or both")
						}
						parts[i], seen[part] = part, true
					}
					values["parts"] = parts
					if prompt := strings.TrimSpace(ctx.Flag("prompt")); prompt != "" {
						values["prompt"] = prompt
					}
				}
				for _, name := range names {
					n, err := strconv.Atoi(ctx.Flag(name))
					if err != nil || n < 0 || (name == "fps" && (n < 1 || n > 60)) {
						return fmt.Errorf("invalid --%s: %q", name, ctx.Flag(name))
					}
					values[strings.ReplaceAll(name, "-", "_")] = n
				}
				var err error
				params, err = json.Marshal(values)
				if err != nil {
					return err
				}
				supplemental = ctx.Flag("reference")
			case "assemble":
				params = []byte("{}")
			case "join":
				supplemental = ctx.Flag("next")
				fallthrough
			case "edit", "generate", "stills", "analyze", "ocr", "continue", "animate", "export-animation", "segment":
				switch name {
				case "edit":
					supplemental = ctx.Flag("overlay")
				case "segment":
					supplemental = ctx.Flag("background")
				case "analyze":
					supplemental = ctx.Flag("next")
				}
				raw := strings.TrimSpace(ctx.Flag("params"))
				if !strings.HasPrefix(raw, "{") || !json.Valid([]byte(raw)) {
					return fmt.Errorf("--params must be a JSON object")
				}
				params = []byte(raw)
			}

			id := strings.TrimSpace(ctx.Flag("operation-id"))
			if id == "" {
				id = rand.Text()
			}
			httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
			var response *opsv1.RunOpResponse
			var err error
			if name == "generate" {
				response, err = submitGeneration(context.Background(), httpClient, baseURL, id, params)
			} else {
				response, err = submit(context.Background(), httpClient, baseURL, name, id, params, ctx.Positional("input"), supplemental)
			}
			if err != nil {
				return fmt.Errorf("video %s (operation id %s): %w", name, id, err)
			}
			jobID := response.GetJobId()
			return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{
				Result:      []string{"Queued video job " + jobID},
				NextCommand: []string{"image-tools jobs wait " + jobID},
			})
		},
	}
}
