package compose

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/compose"
	composeclient "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/compose/compose_v1connect"
	surfaces "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/surfaces"
	surfaceclient "github.com/vrooli/vrooli/packages/proto/gen/go/graphics-studio/v1/surfaces/surfaces_v1connect"
)

// Read only the inputs needed for rendering. Answers and seller information never leave the file.
type picture struct {
	ID, Image, Version, Shape string
	Captions                  map[string]string
	Hidden                    bool
}
type listing struct {
	Pictures []picture
	Look     string
}

func SetCommand(core *cliapp.ScenarioApp) cliapp.Command {
	return cliapp.Command{Name: "listing-set", Description: "Compose release captures from a listing into a new directory", Usage: "listing-set <listing.json> <version> <language> <surface,...> <new-directory>", NeedsAPI: true, Run: func(args []string) error {
		if len(args) != 5 || args[1] == "" || args[2] == "" {
			return fmt.Errorf("expected listing file, version, language, surface IDs and output directory")
		}
		data, err := os.ReadFile(args[0])
		if err != nil {
			return err
		}
		var draft listing
		if err = json.Unmarshal(data, &draft); err != nil {
			return err
		}
		client, base := cliapp.NewConnectHTTPClient(core)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		response, err := surfaceclient.NewSurfacesServiceClient(client, base).ListSurfaces(ctx, connect.NewRequest(&surfaces.ListSurfacesRequest{}))
		if err != nil {
			return err
		}
		byID := map[string]*surfaces.Surface{}
		for _, s := range response.Msg.GetSurfaces() {
			byID[s.Id] = s
		}
		var targets []*surfaces.Surface
		for _, id := range strings.Split(args[3], ",") {
			s := byID[id]
			if s == nil || s.Kind != "store" || strings.ContainsAny(id, "/\\") || id == "play.feature-graphic" {
				return fmt.Errorf("unknown store screenshot surface %q", id)
			}
			targets = append(targets, s)
		}
		composer := composeclient.NewComposeServiceClient(client, base)
		return renderSet(draft, args[1], args[2], targets, args[4], func(req *v1.ComposeDeviceFrameRequest) ([]byte, error) {
			resp, err := composer.ComposeDeviceFrame(ctx, connect.NewRequest(req))
			if err != nil {
				return nil, err
			}
			return resp.Msg.GetImagePng(), nil
		})
	}}
}
func renderSet(d listing, version, lang string, targets []*surfaces.Surface, out string, compose func(*v1.ComposeDeviceFrameRequest) ([]byte, error)) error {
	if _, err := os.Lstat(out); !os.IsNotExist(err) {
		return fmt.Errorf("choose a new output directory")
	}
	staging, err := os.MkdirTemp(filepath.Dir(out), ".listing-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	for _, s := range targets {
		if s.Width <= 0 || s.Height <= 0 || s.Width > 4096 || s.Height > 4096 {
			return fmt.Errorf("invalid store dimensions for %s", s.Id)
		}
		shape := "tall"
		if s.Width > s.Height {
			shape = "wide"
		}
		bg := image.NewRGBA(image.Rect(0, 0, int(s.Width), int(s.Height)))
		tint := map[string]color.RGBA{"calm": {247, 243, 234, 255}, "night": {11, 12, 18, 255}, "bold": {14, 42, 82, 255}, "plain": {255, 255, 255, 255}}[d.Look]
		if tint.A == 0 {
			tint = color.RGBA{14, 42, 82, 255}
		}
		draw.Draw(bg, bg.Bounds(), image.NewUniform(tint), image.Point{}, draw.Src)
		var backdrop bytes.Buffer
		if err := png.Encode(&backdrop, bg); err != nil {
			return err
		}
		n := 0
		for _, p := range d.Pictures {
			if p.Hidden || p.Shape != shape || strings.HasPrefix(p.Image, "preview:") {
				continue
			}
			if p.Version != version || p.Version == "" {
				return fmt.Errorf("capture %s is missing or belongs to another version", p.ID)
			}
			prefix, encoded, ok := strings.Cut(p.Image, ",")
			if !ok || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") {
				return fmt.Errorf("unsupported capture %s", p.ID)
			}
			raw, err := base64.StdEncoding.DecodeString(encoded)
			if err != nil {
				return err
			}
			caption := p.Captions[lang]
			arrangement := "caption_above_device"
			if d.Look == "plain" {
				caption = ""
				arrangement = "device_center"
			} else if strings.TrimSpace(caption) == "" {
				return fmt.Errorf("missing %s caption for %s", lang, p.ID)
			}
			result, err := compose(&v1.ComposeDeviceFrameRequest{SurfaceId: s.Id, Width: s.Width, Height: s.Height, BackdropPng: backdrop.Bytes(), ScreenshotPng: raw, Caption: caption, Arrangement: arrangement})
			if err != nil {
				return err
			}
			cfg, err := png.DecodeConfig(bytes.NewReader(result))
			if err != nil || cfg.Width != int(s.Width) || cfg.Height != int(s.Height) {
				return fmt.Errorf("renderer returned invalid dimensions for %s", s.Id)
			}
			n++
			if err = os.WriteFile(filepath.Join(staging, fmt.Sprintf("%s-%02d.png", s.Id, n)), result, 0600); err != nil {
				return err
			}
		}
		if n == 0 {
			return fmt.Errorf("no %s release captures for %s", shape, s.Id)
		}
	}
	return os.Rename(staging, out)
}
