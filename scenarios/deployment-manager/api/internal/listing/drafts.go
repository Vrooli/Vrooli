package listing

import (
	"bytes"
	"deployment-manager/internal/releasefiles"
	"embed"
	"encoding/base64"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"

	repocontract "github.com/vrooli/repo-contract-go"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"

	"strings"
)

// Launch artwork has no release provenance. Its preview references never count as versioned captures.
//
//go:embed drafts/*.json
var drafts embed.FS

func initial(app string) (*ramp.Listing, error) {
	d := &ramp.Listing{App: app, Look: "bold"}
	if raw, err := drafts.ReadFile("drafts/" + app + ".json"); err == nil {
		if err = json.Unmarshal(raw, d); err != nil {
			return nil, err
		}
	}
	if root, err := repocontract.ResolveRepoRoot(); err == nil {
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			return d, nil
		}
		file, err := contract.ScenarioFile(root, app, "service")
		if err != nil {
			return d, nil
		}
		var meta struct {
			Branding struct{ Brand string }
			Service  struct{ DisplayName, Description string }
		}
		if b, err := releasefiles.Read(root, file); err == nil && json.Unmarshal(b, &meta) == nil {
			d.Brand = meta.Branding.Brand
			if meta.Service.DisplayName != "" {
				d.Name = meta.Service.DisplayName
			}
			if d.Description == "" {
				d.Description = meta.Service.Description
			}
		}
	}
	return d, nil
}

func validImage(src string) bool {
	if strings.HasPrefix(src, "preview:") {
		return true
	}
	prefix, data, ok := strings.Cut(src, ",")
	if !ok || (prefix != "data:image/png;base64" && prefix != "data:image/jpeg;base64") {
		return false
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return false
	}

	return validRaster(prefix, raw)
}

func validRaster(prefix string, raw []byte) bool {
	config, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > 4096 || config.Height > 4096 || prefix != "data:image/"+format+";base64" {
		return false
	}
	_, _, err = image.Decode(bytes.NewReader(raw))
	return err == nil
}
