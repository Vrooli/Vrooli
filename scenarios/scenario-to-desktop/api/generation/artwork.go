package generation

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"scenario-to-desktop-api/shared/validation"

	"github.com/google/uuid"
)

const (
	splashPNG       = "splash.png"
	maxArtworkBytes = 2 << 20
)

type artworkFile struct {
	name          string
	width, height int
}

// These are the only names shared between ui/desktop and generated assets.
var artworkFiles = [...]artworkFile{
	{splashPNG, 1040, 480},
	{"installerHeader.bmp", 150, 57},
	{"installerSidebar.bmp", 164, 314},
}

// Keep the bytes used to derive the template flag for this generation attempt.
// The scenario may be edited while the template generator runs.
type desktopArtwork map[string][]byte

func (s *DefaultService) prepareDesktopArtwork(config *DesktopConfig) (desktopArtwork, error) {
	// The template generator also writes into assets. Check links before it starts.
	if dir, err := openDesktopAssets(config.OutputPath); err == nil {
		dir.Close()
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	presentation, err := readDesktopPresentation(s.vrooliRoot, config.sourceScenarioName())
	if err != nil {
		return nil, fmt.Errorf("desktop customization in ui/desktop: %w", err)
	}
	if err := applyDesktopPresentation(config, presentation); err != nil {
		return nil, err
	}
	config.desktopCustomizationDigest = presentation.ManifestSHA256
	return presentation.Artwork, nil
}

// Pin each directory and reject links even when they resolve inside the root.
func openArtworkDir(root string, parts ...string) (*os.Root, error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	for _, part := range parts {
		info, err := dir.Lstat(part)
		if err != nil {
			dir.Close()
			return nil, err
		}
		if !info.IsDir() {
			dir.Close()
			return nil, fmt.Errorf("desktop artwork requires a directory at %s", filepath.Join(dir.Name(), part))
		}
		child, err := dir.OpenRoot(part)
		dir.Close()
		if err != nil {
			return nil, err
		}
		dir = child
	}
	return dir, nil
}

func openScenarioDesktopDir(root, scenario string) (*os.Root, error) {
	if root == "" || scenario == "" {
		return nil, os.ErrNotExist
	}
	if !validation.IsSafeScenarioName(scenario) || scenario == "." || !filepath.IsLocal(scenario) {
		return nil, fmt.Errorf("invalid scenario name %q", scenario)
	}
	return openArtworkDir(root, "scenarios", scenario, "ui", "desktop")
}

func readDesktopArtwork(root, scenario string) (desktopArtwork, error) {
	dir, err := openScenarioDesktopDir(root, scenario)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return readDesktopArtworkDir(dir)
}

func readDesktopArtworkDir(dir *os.Root) (desktopArtwork, error) {
	artwork := make(desktopArtwork)
	for _, file := range artworkFiles {
		info, err := dir.Lstat(file.name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxArtworkBytes {
			return nil, fmt.Errorf("%s must be a regular file of at most 2 MiB", file.name)
		}
		f, err := dir.Open(file.name)
		if err != nil {
			return nil, err
		}
		data, err := io.ReadAll(io.LimitReader(f, maxArtworkBytes+1))
		f.Close()
		if err != nil {
			return nil, err
		}
		if len(data) > maxArtworkBytes {
			return nil, fmt.Errorf("%s exceeds 2 MiB", file.name)
		}
		if err := file.validate(data); err != nil {
			return nil, fmt.Errorf("%s: %w", file.name, err)
		}
		artwork[file.name] = data
	}
	return artwork, nil
}

func (file artworkFile) validate(data []byte) error {
	if file.name == splashPNG {
		// Bound allocation before decoding the pixels. PNG IHDR color types
		// 2 and 6 are truecolor, respectively without and with an alpha channel.
		cfg, err := png.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width != file.width || cfg.Height != file.height ||
			len(data) <= 25 || (data[25] != 2 && data[25] != 6) {
			return fmt.Errorf("expected a %d×%d RGB or RGBA PNG", file.width, file.height)
		}
		_, err = png.Decode(bytes.NewReader(data))
		return err
	}

	// Windows BITMAPFILEHEADER and BITMAPINFOHEADER. BI_RGB scanlines
	// are padded to four bytes, and a negative height denotes top-down rows.
	if len(data) < 54 || string(data[:2]) != "BM" {
		return fmt.Errorf("missing Windows BMP header")
	}
	le := binary.LittleEndian
	size := uint32(len(data))
	offset := le.Uint32(data[10:])
	header := le.Uint32(data[14:])
	height := int32(le.Uint32(data[22:]))
	stride := (file.width*3 + 3) &^ 3
	pixels := uint32(stride * file.height)
	imageSize := le.Uint32(data[34:])
	if le.Uint32(data[2:]) != size || header < 40 || header > size-14 ||
		offset < 14+header || offset > size || size-offset < pixels ||
		le.Uint32(data[18:]) != uint32(file.width) || (height != int32(file.height) && height != -int32(file.height)) ||
		le.Uint16(data[26:]) != 1 || le.Uint16(data[28:]) != 24 || le.Uint32(data[30:]) != 0 ||
		(imageSize != 0 && imageSize != pixels) {
		return fmt.Errorf("expected a %d×%d uncompressed 24-bit Windows BMP", file.width, file.height)
	}
	return nil
}

func openDesktopAssets(output string) (*os.Root, error) {
	if output == "" {
		return nil, os.ErrNotExist
	}
	output = filepath.Clean(output)
	dir, err := openArtworkDir(filepath.Dir(output), filepath.Base(output), "assets")
	if err != nil {
		return nil, err
	}
	for _, file := range artworkFiles {
		info, err := dir.Lstat(file.name)
		if os.IsNotExist(err) {
			continue
		}
		if err == nil && !info.Mode().IsRegular() {
			err = fmt.Errorf("expected a regular file at assets/%s", file.name)
		}
		if err != nil {
			dir.Close()
			return nil, err
		}
	}
	return dir, nil
}

// The generator has prepared assets. Only replace or retire the three managed
// names after a successful render, before icon sync and bundle packaging.
func (artwork desktopArtwork) sync(output string) error {
	dir, err := openDesktopAssets(output)
	if os.IsNotExist(err) && len(artwork) == 0 {
		return nil
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	for _, file := range artworkFiles {
		data, ok := artwork[file.name]
		if !ok {
			if err := dir.Remove(file.name); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if err := writeDesktopAsset(dir, file.name, data); err != nil {
			return err
		}
	}
	return nil
}

// Replace the directory entry so a hard-linked destination cannot redirect a
// write, and a failed write leaves the old bytes intact.
func writeDesktopAsset(dir *os.Root, name string, data []byte) error {
	temp := "." + name + "." + uuid.NewString()
	f, err := dir.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if err = errors.Join(writeErr, f.Close()); err == nil {
		err = dir.Rename(temp, name)
	}
	if err != nil {
		return errors.Join(err, dir.Remove(temp))
	}
	return nil
}
