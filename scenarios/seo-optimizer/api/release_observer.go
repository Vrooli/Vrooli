package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	repo "github.com/vrooli/repo-contract-go"
	"seo-optimizer-api/internal/capture"
	"seo-optimizer-api/internal/release"
)

// This explicit local operation owns public reads and private retention.
// Test Genie validation and normal server startup never invoke it.
func observeRelease(args []string, out, stderr io.Writer) int {
	flags := flag.NewFlagSet("observe-release", flag.ContinueOnError)
	flags.SetOutput(stderr)
	scenario := flags.String("scenario", "", "installed target scenario")
	inventory := flags.String("inventory", "", "independent public deployment export")
	page := flags.String("page", "", "single public HTTPS address for an unbound diagnostic")
	action := flags.String("action", "", "expected section destination for the diagnostic")
	dir := flags.String("out", "", "new private directory for the evidence")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	stop := func(err error) int { fmt.Fprintln(stderr, err); return 2 }
	if flags.NArg() != 0 || *dir == "" || !repo.IsScenarioSlug(*scenario) || (*inventory == "") == (*page == "") || *inventory != "" && *action != "" {
		flags.Usage()
		return 2
	}
	root, e := repo.ResolveRepoRoot()
	if e != nil {
		return stop(e)
	}
	target := repo.ScenarioRoot(root, *scenario)
	if _, e := os.Stat(filepath.Join(target, ".vrooli", "service.json")); e != nil {
		return stop(errors.New("select an installed scenario"))
	}
	receipt := release.Receipt{Scenario: *scenario, Exposure: "public"}
	actions := map[string]string{}
	var routes []release.DeployedRoute
	var export []byte
	name := "diagnostic.json"
	if *page != "" {
		u, err := capture.PublicURL(*page)
		if err != nil || u.Scheme != "https" || strings.ContainsAny(*page, "?#") {
			return stop(errors.New("supply a clean public HTTPS page"))
		}
		if *action != "" {
			a, err := u.Parse(*action)
			if err != nil || a.Fragment == "" || a.Scheme != u.Scheme || a.Host != u.Host || a.User != nil || a.RawQuery != "" || a.EscapedPath() != u.EscapedPath() {
				return stop(errors.New("the public action must be a section of this page"))
			}
			actions[*page] = a.String()
		}
		routes = []release.DeployedRoute{{URL: *page}}
	} else {
		export, e = readExport(*inventory)
		if e != nil {
			return stop(e)
		}
		inv, err := release.DecodeInventory(export)
		if err != nil {
			return stop(err)
		}
		if inv.Scenario != *scenario {
			return stop(errors.New("the deployment export belongs to a different scenario"))
		}
		raw, err := readExport(filepath.Join(target, ".vrooli", "seo.json"))
		if err != nil {
			return stop(err)
		}
		var declaration release.Manifest
		if json.Unmarshal(raw, &declaration) != nil || declaration.Release != inv.Release || declaration.Exposure != inv.Exposure {
			return stop(errors.New("the declaration and deployment differ in release or exposure"))
		}
		for _, r := range declaration.Routes {
			actions[r.URL] = r.Action
		}
		routes = inv.Routes
		receipt.Release = inv.Release
		name = *scenario + ".json"
	}
	if e = os.Mkdir(*dir, 0700); e != nil {
		return stop(e)
	}
	store, err := os.OpenRoot(*dir)
	if err != nil {
		return stop(err)
	}
	defer store.Close()
	if export != nil {
		receipt.InventoryHash, e = putBlob(store, export)
		if e != nil {
			return stop(e)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	for _, r := range routes {
		if ctx.Err() != nil {
			return stop(ctx.Err())
		}
		obs, e := observeDeploymentRoute(ctx, store, receipt.Release, r.URL, actions[r.URL])
		if e != nil {
			return stop(e)
		}
		receipt.Routes = append(receipt.Routes, obs)
		fmt.Fprintf(out, "%s  capture=%s  keyboard=%s  touch=%s\n", r.URL, obs.Page.Status, obs.Assertions["keyboard"], obs.Assertions["touch"])
	}
	receipt.ObservedAt = time.Now().UTC()
	raw, e := json.MarshalIndent(receipt, "", "  ")
	if e != nil {
		return stop(e)
	}
	if len(raw) > 16<<20 {
		return stop(errors.New("receipt exceeds 16 MiB"))
	}
	if e = store.WriteFile(".pending", raw, 0600); e != nil {
		return stop(e)
	}
	if e = store.Rename(".pending", name); e != nil {
		return stop(e)
	}
	fmt.Fprintln(out, filepath.Join(*dir, name))
	if *inventory == "" {
		fmt.Fprintln(out, "Diagnostic only. No independent release inventory or owner approval was supplied.")
		return 0
	}
	result := release.Check(*scenario, target, *dir, time.Now().UTC())
	_ = json.NewEncoder(out).Encode(result)
	if result.State != "pass" {
		return 1
	}
	return 0
}
func readExport(path string) ([]byte, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 1<<20 {
		return nil, errors.New("expected a regular deployment file up to 1 MiB")
	}
	return io.ReadAll(io.LimitReader(f, 1<<20+1))
}
func putBlob(root *os.Root, b []byte) (string, error) {
	key := capture.Digest(b)
	return key, root.WriteFile(key, b, 0600)
}

func observeDeploymentRoute(ctx context.Context, root *os.Root, version, address, action string) (release.Observation, error) {
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	u, e := capture.PublicURL(address)
	if e != nil {
		return release.Observation{}, e
	}
	var saved captureArtifacts
	report, _, err := capturePage(ctx, captureRequest{URL: address, retain: &saved}, u)
	if err != nil {
		report.Source.Status = "unavailable"
		report.Source.Detail = err.Error()
	}
	obs := release.Observation{Page: report, Artifacts: map[string]string{}, Assertions: map[string]string{}}
	for _, key := range []string{"discovery", "alternates", "structuredData", "socialClaim", "imageAccessibility", "offer", "keyboard", "touch", "returnControl"} {
		obs.Assertions[key] = "unknown"
	}
	if len(saved.image) > 0 {
		obs.ImageHash, e = putBlob(root, saved.image)
		if e != nil {
			return obs, e
		}
		obs.Page.Image.Screenshot = ""
	}
	key := release.ActionKey(report, action)
	for mode, view := range map[string]capture.BrowserView{"keyboard": saved.desktop, "touch": saved.mobile} {
		if view.Status != "ok" {
			continue
		}
		jpeg, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(view.Screenshot, "data:image/jpeg;base64,"))
		if err != nil {
			return obs, err
		}
		photo, e := putBlob(root, jpeg)
		if e != nil {
			return obs, e
		}
		obs.Artifacts[mode+".jpeg"] = photo
		nav, e := json.Marshal(release.BindJourney(version, mode, report, photo, view.Navigation))
		if e != nil {
			return obs, e
		}
		obs.Artifacts[mode+".navigation"], e = putBlob(root, nav)
		if e != nil {
			return obs, e
		}
		obs.Assertions[mode] = capture.ActionStatus(view.Navigation, key)
	}
	obs.Page.Browser.Screenshot = ""
	obs.Page.Mobile.Screenshot = ""
	if obs.Assertions["keyboard"] == "pass" && obs.Assertions["touch"] == "pass" {
		obs.Action = action
	}
	return obs, nil
}
