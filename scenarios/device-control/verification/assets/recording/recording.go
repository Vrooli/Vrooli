// Package recording verifies the Playwright video encoder independently of
// the browser payload shared with website verification workers.
package recording

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const (
	Revision      = "1013"
	Directory     = "ffmpeg-" + Revision
	Executable    = "ffmpeg-linux"
	License       = "COPYING.LGPLv2.1"
	ArchiveSHA256 = "ee986434d158f74fb5d9c5ff1092026ceedb63f324fe90b5be89460926b7b679"
)

//go:embed NOTICE
var notice string

func Notice() string { return notice }

func CacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "vrooli/device-control/recording", ArchiveSHA256, Directory), nil
}

// CheckRevision reads the registry actually used by this driver build.
func CheckRevision(core string) error {
	var registry struct {
		Browsers []struct {
			Name, Revision    string
			RevisionOverrides map[string]string
		}
	}
	path := filepath.Join(core, "browsers.json")
	if stat, err := os.Lstat(path); err != nil || !stat.Mode().IsRegular() || stat.Size() > 1<<20 {
		return errors.New("missing or invalid Playwright browser registry")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, &registry); err != nil {
		return err
	}
	found := false
	for _, b := range registry.Browsers {
		if b.Name != "ffmpeg" {
			continue
		}
		if found || b.Revision != Revision || len(b.RevisionOverrides) != 0 {
			return errors.New("Playwright FFmpeg registry differs from the approved encoder")
		}
		found = true
	}
	if !found {
		return errors.New("missing Playwright FFmpeg revision")
	}
	return nil
}

// Verify accepts only the three reviewed files. The desktop release owner
// separately enforces a uniform private or packaged mode for the whole tree.
func Verify(dir string, desktop bool) error {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" || !filepath.IsAbs(dir) {
		return errors.New("the managed recording encoder requires a Linux x64 asset directory")
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0022 != 0 {
		return errors.New("missing or unsafe Playwright encoder directory")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 3 {
		return errors.New("expected the encoder, FFmpeg license and third-party notices")
	}
	for _, file := range []struct {
		name            string
		size            int64
		hash            string
		mode, installed os.FileMode
	}{
		{Executable, 5270472, "e829f7f8c497178109f4a388247b778a86637bf075d7bba5834c797a9d61a269", 0700, 0755},
		{License, 26526, "b634ab5640e258563c536e658cad87080553df6f34f62269a21d554844e58bfe", 0600, 0644},
		{"NOTICE", int64(len(notice)), fmt.Sprintf("%x", sha256.Sum256([]byte(notice))), 0600, 0644},
	} {
		path := filepath.Join(dir, file.name)
		stat, err := os.Lstat(path)
		if err != nil || stat.Size() != file.size || (stat.Mode() != file.mode && !(desktop && stat.Mode() == file.installed)) {
			return fmt.Errorf("invalid Playwright encoder file %s", file.name)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, io.LimitReader(f, file.size+1))
		if errors.Join(err, f.Close()) != nil || hex.EncodeToString(h.Sum(nil)) != file.hash {
			return fmt.Errorf("Playwright encoder digest mismatch for %s", file.name)
		}
	}
	return nil
}
