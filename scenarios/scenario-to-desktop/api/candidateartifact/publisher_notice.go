package candidateartifact

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"

	"scenario-to-desktop-api/deploy"

	"github.com/vrooli/api-core/desktopupdate"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

// The general desktop generator may supply text for an unsigned preview.
// Release preparation only accepts a notice from the publisher's own pinned
// scenario. Nothing here selects, edits, or interprets licensing terms.
func publisherNotice(app, platform string) (map[string]string, error) {
	root, err := os.OpenRoot(app)
	if err != nil {
		return nil, errors.New("publisher source is unavailable")
	}
	defer root.Close()
	service, err := readRootJSONMap(root, filepath.Join(".vrooli", "service.json"), 4<<20)
	if err != nil {
		return nil, errors.New("publisher service declaration is unavailable")
	}
	meta, _ := service["service"].(map[string]any)
	declared, _ := meta["license"].(string)
	source, err := readRootNotice(root, "LICENSE")
	if err != nil {
		return nil, errors.New("the pinned scenario needs the publisher's LICENSE before desktop signing")
	}
	inputs, err := deliveryramp.PublisherNotice(declared, source)
	if err != nil {
		return nil, err
	}
	// A UI package may omit package metadata entirely in legacy pinned
	// fixtures. When it does carry an explicit license, it must agree.
	uiRel := filepath.Join("ui", "package.json")
	if info, statErr := root.Lstat(uiRel); statErr == nil {
		if !info.Mode().IsRegular() || info.Size() > 4<<20 {
			return nil, errors.New("publisher UI declaration is not a safe regular file")
		}
		if ui, readErr := readRootJSONMap(root, uiRel, 4<<20); readErr == nil {
			if uiLicense, ok := ui["license"].(string); ok && uiLicense != "" && uiLicense != declared {
				return nil, errors.New("the UI package license differs from the publisher declaration")
			}
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, errors.New("publisher UI declaration is unavailable")
	}
	desktop := filepath.Join("platforms", "electron")
	pkg, err := readRootJSONMap(root, filepath.Join(desktop, "package.json"), 4<<20)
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
	generated, err := readRootNotice(root, filepath.Join(desktop, "assets", "license.txt"))
	if err != nil || !bytes.Equal(generated, source) {
		return nil, errors.New("the installer notice differs from the pinned scenario LICENSE")
	}
	return inputs, nil
}

func readRootJSONMap(root *os.Root, rel string, limit int64) (map[string]any, error) {
	data, err := readRootRegularFile(root, rel, limit)
	if err != nil {
		return nil, err
	}
	var value map[string]any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	return value, nil
}

func readRootNotice(root *os.Root, rel string) ([]byte, error) {
	return readRootRegularFile(root, rel, 1<<20)
}

func readRootRegularFile(root *os.Root, rel string, limit int64) ([]byte, error) {
	info, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected a regular publisher file within the size limit")
	}
	file, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !opened.Mode().IsRegular() || opened.Size() > limit {
		return nil, errors.New("expected a regular publisher file within the size limit")
	}
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("publisher file exceeds the size limit")
	}
	return data, nil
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
