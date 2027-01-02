package video

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadFromManifestWithHandlerFamilies(manifest, "video", nil, map[string]cliapp.ManifestHandlerFamily{"video": func(name string) (func(cliapp.RunContext) error, bool) { return runVideo(core, name), true }})
}
func runVideo(core *cliapp.ScenarioApp, name string) func(cliapp.RunContext) error {
	return func(ctx cliapp.RunContext) error {
		var port, supplemental string
		for _, flag := range ctx.Schema().Flags {
			if flag.LocalOnly {
				port, supplemental = flag.Name, ctx.Flag(flag.Name)
			}
		}
		var params []byte
		switch {
		case ctx.FlagDeclared("consent-affirmed"):
			if !ctx.BoolFlag("consent-affirmed") {
				return fmt.Errorf("modeled video edits require --consent-affirmed")
			}
			values := map[string]any{"consent_affirmed": true}
			names := []string{"fps"}
			if ctx.FlagDeclared("source-face") {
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
		case !ctx.FlagDeclared("params"):
			params = []byte("{}")
		default:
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
		var response *sharedv1.RunOpResponse
		var err error
		if len(ctx.Schema().Positionals) == 0 {
			response, err = submitGeneration(context.Background(), httpClient, baseURL, name, id, params)
		} else {
			response, err = submit(context.Background(), httpClient, baseURL, name, id, params, ctx.Positional("input"), port, supplemental)
		}
		if err != nil {
			return fmt.Errorf("video %s (operation id %s): %w", name, id, err)
		}
		jobID := response.GetJobId()
		return cliapp.RenderProtoMutation(ctx, response, cliapp.MutationReport{
			Result:      []string{"Queued video job " + jobID},
			NextCommand: []string{"image-tools jobs wait " + jobID},
		})
	}
}
