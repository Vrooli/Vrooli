package gates

import (
	"fmt"
	"os"
	"path/filepath"
)

// materializeDuplicateCatalogID plants a second asset that copied the
// fixture asset's manifest, catalog identity included.
func materializeDuplicateCatalogID(overlayRoot *os.Root, tmp, fixtureDir string, fixture CalibrationFixture, name, ext string) error {
	twinName := name + "Twin"
	twinDir := filepath.Join(tmp, "scenarios", "react-component-library", "library", "components", twinName)
	twinVersion := filepath.Join(twinDir, "versions", "1.0.0")
	if err := overlayMkdirAll(overlayRoot, twinVersion, 0o755); err != nil {
		return err
	}
	twin := fmt.Sprintf("{\"libraryId\":\"%s\",\"catalogId\":\"%s\",\"latest\":\"1.0.0\"}\n", twinName, fixture.AssetID)
	if err := overlayWriteFile(overlayRoot, filepath.Join(twinDir, "component.json"), []byte(twin), 0o644); err != nil {
		return err
	}
	return copyFile(filepath.Join(fixtureDir, fixture.Source), filepath.Join(twinVersion, twinName+ext))
}
