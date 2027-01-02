// Command stage handles explicit provisioning and offline release copies.
// Only --provision and --inspect can access the pinned upstream archives.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	browserclosure "github.com/vrooli/vrooli/packages/browser-closure"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets/recording"
)

const (
	ownerAccess = 0o700
	ownerFile   = 0o600
)

func main() {
	desktop := flag.Bool("desktop", false, "bind a compiled desktop driver and the exact offline runtime")
	video := flag.Bool("recording", false, "include the managed driver's video encoder")
	variant := flag.String("variant", "", "release variant")
	root := flag.String("repo", ".", "Vrooli repository root")
	output := flag.String("out", "", "optional staged Device Control scenario directory")
	inspect := flag.Bool("inspect", false, "print candidate digest without promoting anything")
	provision := flag.Bool("provision", false, "install the exact pinned runtime for this user")
	archives := flag.String("archives", "", "read upstream archives from this directory instead of HTTPS")
	verify := flag.Bool("verify-only", false, "check a staged directory without accessing the checkout or browser cache")
	flag.Parse()
	var err error
	switch {
	case *desktop:
		if *variant != "" || *provision || *inspect || *archives != "" || *video || flag.NArg() != 0 || *output == "" {
			err = errors.New("use --desktop --out <new package root> [--verify-only]")
		} else {
			err = stageDesktop(*output, *verify)
		}
	case flag.NArg() != 0 || (*provision && *inspect) || ((*provision || *inspect) && (*verify || *output != "" || *variant != "")):
		err = errors.New("choose one of --provision, --inspect, or --variant")
	case *provision || *inspect:
		err = build(*root, *archives, *inspect)
		if err == nil && *video {
			err = buildEncoder(*root, *archives, *inspect)
		}
	case *archives != "":
		err = errors.New("--archives requires --provision or --inspect")
	default:
		err = stage(*root, *output, *variant, *verify, *video)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func stage(root, output, variant string, verify, video bool) error {
	if !regexp.MustCompile("^[a-z0-9][a-z0-9-]{0,63}$").MatchString(variant) {
		return errors.New("set --variant to the release variant")
	}
	if output == "" {
		output = filepath.Join(root, "scenarios/device-control")
	}
	output, err := filepath.Abs(output)
	if err != nil {
		return err
	}
	if err := stageRuntime(filepath.Join(output, "verification/runtime", variant), verify); err != nil || !video {
		return err
	}
	driver := filepath.Join(output, "playwright-driver")
	if err := recording.CheckRevision(filepath.Join(driver, "node_modules/playwright-core")); err != nil {
		return err
	}
	return stageEncoder(filepath.Join(driver, "dist", variant), verify)
}

func stageDesktop(root string, verify bool) error {
	root, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	identity := assets.Identity()
	registry := filepath.Join(root, browserclosure.DriverDir, filepath.Dir(browserclosure.Entry))
	if !verify {
		if err := stageRuntime(filepath.Join(root, browserclosure.RuntimeDir), false); err != nil {
			return err
		}
		if err := stageEncoder(registry, false); err != nil {
			return err
		}
		digest, err := browserclosure.ComputeRuntimeDigest(filepath.Join(root, browserclosure.DriverDir))
		if err != nil {
			return err
		}
		data, err := json.MarshalIndent(browserclosure.Release{
			Identity: identity, Platform: browserclosure.HostPlatform(),
			Browser: assets.Browser + "/" + assets.Executable, DriverSHA256: digest,
		}, "", "  ")
		if err != nil {
			return err
		}
		f, err := os.OpenFile(filepath.Join(root, browserclosure.Descriptor), os.O_WRONLY|os.O_CREATE|os.O_EXCL, ownerFile)
		if err != nil {
			return err
		}
		_, err = f.Write(append(data, '\n'))
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	launch, err := assets.DesktopLaunch(root)
	if err != nil {
		return err
	}
	if err := recording.CheckRevision(assets.Packaged(launch.Root).Core); err != nil {
		return err
	}
	if err := recording.Verify(filepath.Join(registry, recording.Directory), true); err != nil {
		return err
	}
	fmt.Printf("verified desktop %s %s\n", identity.BundleVersion, identity.SHA256)
	return nil
}

func stageRuntime(target string, verify bool) error {
	return browser.install(target, false, verify, func(dir string) error {
		src, err := assets.CacheRoot()
		if err != nil {
			return err
		}
		if _, err := assets.Verify(src); err != nil {
			return fmt.Errorf("run make -C scenarios/device-control verification-browser first: %w", err)
		}
		return copyTree(src, dir)
	})
}

func stageEncoder(registry string, verify bool) error {
	if st, err := os.Lstat(filepath.Join(registry, "server.js")); err != nil || !st.Mode().IsRegular() {
		return errors.New("the video registry requires a staged Playwright driver")
	}
	return encoder.install(filepath.Join(registry, recording.Directory), false, verify, func(dir string) error {
		src, err := recording.CacheDir()
		if err != nil {
			return err
		}
		if err := encoder.check(src); err != nil {
			return fmt.Errorf("run make -C scenarios/device-control verification-browser first: %w", err)
		}
		return copyTree(src, dir)
	})
}

type payload struct {
	pin   string
	check func(string) error
}

var browser = payload{assets.Pin, func(dir string) error { _, err := assets.Verify(dir); return err }}
var encoder = payload{recording.ArchiveSHA256, func(dir string) error { return recording.Verify(dir, false) }}

func (p payload) install(target string, inspect, verify bool, write func(string) error) error {
	if !inspect {
		if _, err := os.Lstat(target); err == nil {
			if err := p.check(target); err != nil {
				return err
			}
			fmt.Printf("verified %s %s\n", p.pin, target)
			return nil
		} else if verify || !os.IsNotExist(err) {
			return err
		}
	}
	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, ownerAccess); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(parent, ".staging-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	if err := write(dir); err != nil {
		return err
	}
	if inspect {
		digest, err := browserclosure.ComputeRuntimeDigest(dir)
		if err == nil {
			fmt.Println(digest)
		}
		return err
	}
	if err := p.check(dir); err != nil {
		return err
	}
	if err := os.Rename(dir, target); err != nil {
		return err
	}
	fmt.Printf("staged %s %s\n", p.pin, target)
	return nil
}

func copyTree(source, dest string) error {
	return filepath.WalkDir(source, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		name := filepath.Join(dest, rel)
		if entry.IsDir() {
			return os.MkdirAll(name, ownerAccess)
		}
		if !entry.Type().IsRegular() {
			return errors.New("worker input contains a symlink or special file")
		}
		from, err := os.Open(path)
		if err != nil {
			return err
		}
		defer from.Close()
		return writeFile(name, from)
	})
}

func writeFile(name string, from io.Reader) error {
	mode := fs.FileMode(ownerFile)
	if base := filepath.Base(name); base == assets.Executable || base == "node" || base == recording.Executable {
		mode = ownerAccess
	}
	to, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(to, from)
	return errors.Join(err, to.Close())
}
