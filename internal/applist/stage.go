package applist

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/scopecatalog"
	repocontract "github.com/vrooli/repo-contract-go"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// DesktopStage is an immutable catalog supplement for the desktop packager.
// A build with no local packages can still ship an authenticated list client.
type DesktopStage struct {
	Root, Out  string
	OS, Arch   string
	SignedList string   // Optional release-authority SignedAppList JSON file.
	Packages   []string // Signed package stage directories.
}

// StageDesktop reads only public metadata and signed release files. It
// cannot sign a package or accept an alternate release key.
func StageDesktop(ctx context.Context, r DesktopStage) (string, error) {
	key, err := readBounded(filepath.Join(r.Root, filepath.FromSlash(trustAnchor)), maxAnchorBytes)
	if err != nil {
		return "", err
	}
	var list []byte
	if r.SignedList != "" {
		raw, err := readBounded(r.SignedList, maxKeptBytes)
		if err != nil {
			return "", err
		}
		signed := &listv1.SignedAppList{}
		if err := protojson.Unmarshal(raw, signed); err != nil {
			return "", err
		}
		if list, err = proto.Marshal(signed); err != nil {
			return "", err
		}
	}
	return stageDesktop(ctx, r, key, list, false)
}

func stageDesktop(ctx context.Context, r DesktopStage, key, list []byte, private bool) (string, error) {
	if !filepath.IsAbs(r.Out) || !offers.KnownSystem(r.OS, r.Arch) {
		return "", errors.New("an absolute new output directory and a supported desktop target are required")
	}
	if _, err := os.Lstat(r.Out); !errors.Is(err, fs.ErrNotExist) {
		return "", errors.New("desktop catalog output already exists or cannot be checked")
	}
	contract, err := repocontract.LoadDefault(r.Root)
	if err != nil {
		return "", err
	}
	runtimeHome, err := contract.RuntimeHomeSnapshot()
	if err != nil {
		return "", err
	}
	layout := DesktopLayout{Version: 1, OS: r.OS, Arch: r.Arch, Private: private,
		Scenarios: contract.Layout().ScenarioDir, Resources: contract.Layout().ResourceDir,
		Runtime: runtimeHome, Anchor: fingerprint(key), Packages: make(map[string]StagedPackage)}
	scopes, err := stageLiveReadScopes(r.Root)
	if err != nil {
		return "", err
	}
	layout.LiveReadScopes = scopes
	dir, err := os.MkdirTemp(filepath.Dir(r.Out), ".desktop-catalog-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := put(dir, trustAnchor, key); err != nil {
		return "", err
	}
	if len(list) > 0 {
		verified, err := decodeSigned(list, key)
		if err != nil {
			return "", err
		}
		if reason := desktopAgeReason(verified, time.Now()); reason != "" {
			return "", errors.New(reason)
		}
		layout.List = fingerprint(list)
		if err := put(dir, desktopListFile, list); err != nil {
			return "", err
		}
	}
	for _, stage := range r.Packages {
		if err := layout.stagePackage(dir, stage, key); err != nil {
			return "", err
		}
	}
	encoded, err := json.Marshal(layout)
	if err != nil {
		return "", err
	}
	if err := put(dir, desktopLayoutFile, encoded); err != nil {
		return "", err
	}
	pin := fingerprint(encoded)
	if _, err := CheckDesktop(ctx, dir, pin, r.OS, r.Arch); err != nil {
		return "", err
	}
	return pin, os.Rename(dir, r.Out)
}

func stageLiveReadScopes(root string) (map[string]string, error) {
	if _, err := os.Stat(filepath.Join(root, "cli", "manifest.json")); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("project CLI manifest for desktop live read scopes: %w", err)
	}
	catalog, err := scopecatalog.BuildResilient(root)
	if err != nil {
		return nil, fmt.Errorf("scope catalog for desktop live read scopes: %w", err)
	}
	procedure := livechangev1connect.ChangeFeedServiceWatchChangesProcedure
	service := livechangev1connect.ChangeFeedServiceName
	service = service[strings.LastIndex(service, ".")+1:]
	method := procedure[strings.LastIndex(procedure, "/")+1:]
	scopes := catalog.ReadProcedures(service, method)
	if len(scopes) == 0 {
		return nil, nil
	}
	if err := validateLiveReadScopes(scopes); err != nil {
		return nil, err
	}
	return scopes, nil
}

func put(root, path string, data []byte) error {
	name := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	return os.WriteFile(name, data, 0o600)
}

func (layout *DesktopLayout) stagePackage(root, stage string, key []byte) error {
	encoded, err := readBounded(filepath.Join(stage, "entry.signed.json"), maxEntryBytes)
	if err != nil {
		return err
	}
	var signed component.SignedEntry
	if err := json.Unmarshal(encoded, &signed); err != nil {
		return err
	}
	if err := signed.Verify(string(key)); err != nil {
		return err
	}
	entry := signed.Entry
	if entry.OS != layout.OS || entry.Arch != layout.Arch || entry.Kind != component.KindApp || entry.Desktop == nil {
		return errors.New("included app does not match this desktop target")
	}
	if _, ok := layout.Packages[entry.SHA256]; ok {
		return errors.New("the same app package was requested twice")
	}
	base := filepath.Join("packages", entry.SHA256)
	part := StagedPackage{Entry: fingerprint(encoded)}
	// An inspection-only package cannot become launchable by dropping a
	// file beside an installed app. Its lack of a start check is pinned too.
	start, err := readBounded(filepath.Join(stage, component.StartCheckFile), 64<<10)
	if err == nil {
		if err := component.RequireStarted(stage, entry); err != nil {
			return err
		}
		part.Started = fingerprint(start)
		if err := put(root, filepath.Join(base, component.StartCheckFile), start); err != nil {
			return err
		}
	} else if !layout.Private || !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("start evidence for %q: %w", entry.ID, err)
	}
	if err := put(root, base+".entry.json", encoded); err != nil {
		return err
	}
	in, err := os.Open(filepath.Join(stage, "component.tar.gz"))
	if err != nil {
		return err
	}
	defer in.Close()
	src, err := in.Stat()
	if err != nil || !src.Mode().IsRegular() || src.Size() != entry.Size {
		return errors.New("the staged archive differs from its signed size")
	}
	out, err := os.OpenFile(filepath.Join(root, base+".tar.gz"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, in, entry.Size)
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	layout.Packages[entry.SHA256] = part
	return nil
}
