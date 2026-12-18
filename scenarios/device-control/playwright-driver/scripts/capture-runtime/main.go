// Command capture-runtime resolves the local, read-only inventory toolchain.
// Provisioning belongs to verification/assets/stage.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/vrooli/platform-go/chromesandbox"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets/recording"
)

func main() {
	video := flag.Bool("recording", false, "require the verified Playwright registry for video tests")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := resolve(*video); err != nil {
		fmt.Fprintln(os.Stderr, "Local browser capture requires the verified Device Control runtime. Run make -C scenarios/device-control verification-browser. See scenarios/device-control/playwright-driver/docs/local-capture.md.")
		os.Exit(1)
	}
}

func resolve(video bool) error {
	root, err := assets.CacheRoot()
	if err != nil {
		return err
	}
	checked, err := assets.Verify(root)
	if err != nil {
		return err
	}
	paths := map[string]string{
		"node":    checked.Node,
		"core":    filepath.Join(checked.Core, "index.mjs"),
		"browser": filepath.Join(checked.Shell, assets.Executable),
		"helper":  chromesandbox.Helper(),
	}
	if video {
		dir, err := recording.CacheDir()
		if err != nil || recording.CheckRevision(checked.Core) != nil || recording.Verify(dir, false) != nil {
			return fmt.Errorf("missing or invalid Playwright encoder")
		}
		paths["registry"] = filepath.Dir(dir)
	}
	return json.NewEncoder(os.Stdout).Encode(paths)
}
