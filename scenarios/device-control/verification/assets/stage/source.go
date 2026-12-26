package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets/recording"
)

const (
	nodeName        = "node-" + assets.NodeVersion + "-linux-x64"
	downloadTimeout = 3 * time.Minute
)

type archive struct {
	url, digest string
	size        int64
	unpack      func(*os.File, string) error
}

var upstream = []archive{
	{
		"https://storage.googleapis.com/chrome-for-testing-public/" + assets.BrowserVersion + "/linux64/" + assets.Browser + ".zip",
		"1d9dc38e80e56bf5e2924cb884b0a28323657c10def0a600649c95b48a245fad", 131925368, chrome,
	},
	{
		"https://nodejs.org/dist/" + assets.NodeVersion + "/" + nodeName + ".tar.gz",
		"dde10a3a9dc4b3a942ecd0aef322dd9ed3ad869eebe7988cfba8101efd6ea937", 58536341, node,
	},
}

func build(root, archives string, inspect bool) error {
	target, err := assets.CacheRoot()
	if err != nil {
		return err
	}
	return browser.install(target, inspect, false, func(dir string) error {
		for _, a := range upstream {
			if err := a.extract(archives, dir); err != nil {
				return err
			}
		}
		device := filepath.Join(root, "scenarios/device-control")
		ui := filepath.Join(root, "scenarios/ui-health/api/internal/uiruntime/capture")
		axe := filepath.Join(device, "ui/node_modules/axe-core")
		dst := assets.Packaged(dir)
		for _, pair := range [][2]string{
			{filepath.Join(device, "tools/verification-browser/node_modules/playwright-core"), dst.Core},
			{filepath.Join(axe, "axe.min.js"), dst.Axe},
			{filepath.Join(axe, "LICENSE"), filepath.Join(dir, "axe-LICENSE")},
			{filepath.Join(axe, "LICENSE-3RD-PARTY.txt"), filepath.Join(dir, "axe-LICENSE-3RD-PARTY.txt")},
			{filepath.Join(ui, "geometry.js"), dst.Geometry},
		} {
			src, err := filepath.EvalSymlinks(pair[0])
			if err != nil {
				return err
			}
			if err := copyTree(src, pair[1]); err != nil {
				return err
			}
		}
		return nil
	})
}

func buildEncoder(root, archives string, inspect bool) error {
	if err := recording.CheckRevision(filepath.Join(root, "scenarios/device-control/playwright-driver/node_modules/playwright-core")); err != nil {
		return err
	}
	target, err := recording.CacheDir()
	if err != nil {
		return err
	}
	return encoder.install(target, inspect, false, func(dir string) error {
		// Use the direct HTTPS endpoint Playwright's CDN redirects to.
		source := archive{
			"https://playwright.download.prss.microsoft.com/dbazure/download/playwright/builds/ffmpeg/" + recording.Revision + "/ffmpeg-linux.zip",
			recording.ArchiveSHA256, 2302701, func(f *os.File, dest string) error {
				return unzip(f, dest, func(name string) bool {
					return name == recording.Executable || name == recording.License
				})
			},
		}
		if err := source.extract(archives, dir); err != nil {
			return err
		}
		return writeFile(filepath.Join(dir, "NOTICE"), strings.NewReader(recording.Notice()))
	})
}

func (a archive) open(archives string) (io.ReadCloser, error) {
	if archives != "" {
		return os.Open(filepath.Join(archives, path.Base(a.url)))
	}
	client := http.Client{Timeout: downloadTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Get(a.url)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("download from %s: %s", a.url, resp.Status)
	}
	return resp.Body, nil
}

// Hash a bounded private copy before using a parser, even for offline input.
func (a archive) extract(archives, dir string) error {
	src, err := a.open(archives)
	if err != nil {
		return err
	}
	defer src.Close()
	f, err := os.CreateTemp(dir, ".upstream-")
	if err != nil {
		return err
	}
	defer f.Close()
	if err := os.Remove(f.Name()); err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(src, a.size+1))
	if err != nil || n != a.size || hex.EncodeToString(h.Sum(nil)) != a.digest {
		return fmt.Errorf("archive size or SHA-256 mismatch for %s", a.url)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return a.unpack(f, dir)
}

func chrome(f *os.File, dir string) error {
	return unzip(f, dir, func(name string) bool { return strings.HasPrefix(name, assets.Browser+"/") })
}

func unzip(f *os.File, dir string, allowed func(string) bool) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	z, err := zip.NewReader(f, info.Size())
	if err != nil {
		return err
	}
	for _, entry := range z.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if !entry.Mode().IsRegular() || !filepath.IsLocal(entry.Name) || path.Clean(entry.Name) != entry.Name || !allowed(entry.Name) {
			return errors.New("unexpected browser archive entry")
		}
		name := filepath.Join(dir, entry.Name)
		if err := os.MkdirAll(filepath.Dir(name), ownerAccess); err != nil {
			return err
		}
		body, err := entry.Open()
		if err != nil {
			return err
		}
		if err := errors.Join(writeFile(name, body), body.Close()); err != nil {
			return err
		}
	}
	return nil
}

func node(f *os.File, dir string) error {
	g, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer g.Close()
	t := tar.NewReader(g)
	files := map[string]string{nodeName + "/bin/node": "node", nodeName + "/LICENSE": "node-LICENSE"}
	for len(files) > 0 {
		h, err := t.Next()
		if err != nil {
			return err
		}
		if out, ok := files[h.Name]; ok && h.Typeflag == tar.TypeReg {
			if err := writeFile(filepath.Join(dir, out), t); err != nil {
				return err
			}
			delete(files, h.Name)
		}
	}
	return nil
}
