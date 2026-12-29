package candidateartifact

import (
	"bytes"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"scenario-to-desktop-api/deploy"

	"github.com/vrooli/api-core/desktopupdate"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// The general desktop generator may supply text for an unsigned preview.
// Release preparation only accepts a notice from the publisher's own pinned
// scenario. Nothing here selects, edits, or interprets licensing terms.
func publisherNotice(app, platform string) (map[string]string, error) {
	service, err := readJSONMap(filepath.Join(app, ".vrooli", "service.json"))
	if err != nil {
		return nil, errors.New("publisher service declaration is unavailable")
	}
	meta, _ := service["service"].(map[string]any)
	declared, _ := meta["license"].(string)
	source, err := readNotice(filepath.Join(app, "LICENSE"))
	if err != nil {
		return nil, errors.New("the pinned scenario needs the publisher's LICENSE before desktop signing")
	}
	inputs, err := deliveryramp.PublisherNotice(declared, source)
	if err != nil {
		return nil, err
	}
	desktop := filepath.Join(app, "platforms", "electron")
	pkg, err := readJSONMap(filepath.Join(desktop, "package.json"))
	if err != nil || pkg["license"] != declared {
		return nil, errors.New("the desktop license differs from the publisher declaration")
	}
	version, _ := pkg["version"].(string)
	if !desktopupdate.ValidVersion(version) {
		return nil, errors.New("the reviewed desktop package requires a release version")
	}
	monetization, err := deploy.PinnedMonetization(app)
	if err != nil {
		return nil, err
	}
	if _, err := desktopupdate.PinnedDistribution(monetization); err != nil {
		return nil, err
	}
	inputs["desktop.version"] = version
	inputs["desktop.monetization"] = monetization
	if platform == "windows" {
		build, _ := pkg["build"].(map[string]any)
		nsis, _ := build["nsis"].(map[string]any)
		if nsis["license"] != "assets/license.txt" {
			return nil, errors.New("the Windows installer must use the pinned publisher notice")
		}
	}
	generated, err := readNotice(filepath.Join(desktop, "assets", "license.txt"))
	if err != nil || !bytes.Equal(generated, source) {
		return nil, errors.New("the installer notice differs from the pinned scenario LICENSE")
	}
	return inputs, nil
}

func readNotice(path string) ([]byte, error) {
	file, err := openRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, (1<<20)+1))
}

func verifyPublisherNotice(app, platform string, before map[string]string) error {
	after, err := publisherNotice(app, platform)
	if err != nil {
		return err
	}
	if !maps.Equal(after, before) {
		return errors.New("publisher notice changed during the build")
	}
	return nil
}
