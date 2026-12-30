package applist

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func desktopFixture(t *testing.T, include bool) (*fixture, *DesktopCatalog, string) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	f.now = time.Now().UTC().Truncate(time.Second)
	r := DesktopStage{Root: root, Out: filepath.Join(t.TempDir(), "安装 é"), OS: runtime.GOOS, Arch: runtime.GOARCH}
	var data []byte
	if include {
		data, err = proto.Marshal(f.desktopList(2, "example"))
		if err != nil {
			t.Fatal(err)
		}
	}
	pin, err := stageDesktop(t.Context(), r, f.key.PublicPEM, data, true)
	if err != nil {
		t.Fatal(err)
	}
	c, err := CheckDesktop(t.Context(), r.Out, pin, r.OS, r.Arch)
	if err != nil {
		t.Fatal(err)
	}
	return f, c, pin
}

func (f *fixture) desktopList(sequence uint64, names ...string) *listv1.SignedAppList {
	list := listOf(sequence, names...)
	list.PublishedAt = timestamppb.New(f.now)
	return f.key.List(f.t, list)
}

type countingTransport struct{ calls atomic.Int32 }

func (c *countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	return http.DefaultTransport.RoundTrip(r)
}

func TestDesktopRequiresItsOwnInputsAndTarget(t *testing.T) {
	f, c, pin := desktopFixture(t, true)
	t.Chdir(t.TempDir())
	t.Setenv("HOME", f.home)
	t.Setenv("PATH", "")
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv(SiteEnv, f.server.URL)
	if _, err := readDesktop(c.root, "", c.OS, c.Arch); err == nil {
		t.Fatal("unpinned layout trusted")
	}
	if _, err := readDesktop(c.root, pin, c.OS, "different"); err == nil {
		t.Fatal("different target accepted")
	}
	if _, err := Open(Options{Root: c.root, Desktop: c, Home: f.home, Key: releasetest.NewKey(t).PublicPEM}); err == nil {
		t.Fatal("verification key overridden")
	}
	client, err := Open(Options{Root: c.root, Desktop: c, Home: f.home})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Kept()
	if err != nil || !got.Included || !got.Fresh || got.CanRefresh || got.Reachable || got.List.GetSequence() != 2 {
		t.Fatalf("offline first read = %+v %v", got, err)
	}
	if _, err := client.Refresh(t.Context()); err == nil {
		t.Fatal("offered an ineffective retry")
	}
	if entries, err := os.ReadDir(f.home); err != nil || len(entries) != 0 {
		t.Fatal("opening a catalog modified the profile")
	}
	for _, file := range []string{trustAnchor, desktopListFile, desktopLayoutFile} {
		path := filepath.Join(c.root, file)
		original, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(original, 0), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktop(c.root, pin, c.OS, c.Arch); err == nil {
			t.Fatalf("changed %s accepted", file)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if _, err := readDesktop(c.root, pin, c.OS, c.Arch); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("missing %s: %v", file, err)
		}
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDesktopRefreshRetainsSignedFloorAcrossOfflineLaunches(t *testing.T) {
	f, c, _ := desktopFixture(t, true)
	counter := &countingTransport{}
	open := func() *Client {
		client, err := Open(Options{Root: c.root, Home: f.home, Desktop: c, Site: f.server.URL, HTTP: &http.Client{Transport: counter}, Now: func() time.Time { return f.now }})
		if err != nil {
			t.Fatal(err)
		}
		return client
	}
	var attempts int32
	refresh := func(list *listv1.SignedAppList, seq uint64, reason string) Status {
		f.site.answer = list
		got, err := open().Refresh(t.Context())
		attempts++
		if err != nil || got.List.GetSequence() != seq || got.RefusedReason != reason || !got.CanRefresh || counter.calls.Load() != attempts {
			t.Fatalf("refresh %d = %+v, requests=%d, err=%v", attempts, got, counter.calls.Load(), err)
		}
		return got
	}
	refresh(f.desktopList(1, "earlier"), 2, reasonOlder)
	refresh(f.desktopList(2, "other"), 2, reasonChanged)
	good := refresh(f.desktopList(3, "different"), 3, "")
	if good.Included || !good.Fresh || !good.Reachable {
		t.Fatalf("changed list = %+v", good)
	}
	f.now = f.now.Add(time.Hour)
	altered := f.desktopList(4, "untrusted")
	altered.List[0] ^= 0x40
	refresh(altered, 3, reasonAltered)
	tooOld := listOf(4, "ancient")
	tooOld.PublishedAt = timestamppb.New(f.now.Add(-desktopOfferAge))
	refresh(f.key.List(t, tooOld), 3, reasonExpired)
	tooOld.PublishedAt = timestamppb.New(f.now.Add(time.Hour))
	refresh(f.key.List(t, tooOld), 3, reasonFuture)
	f.server.Close()
	offline := refresh(nil, 3, "")
	if !offline.Fresh || offline.Reachable || !offline.ListedAt.Equal(good.ListedAt) {
		t.Fatalf("offline = %+v", offline)
	}
	f.now = f.now.Add(desktopOfferAge)
	got, err := open().Kept()
	if err != nil || got.List.GetSequence() != 3 || got.Fresh || got.RefusedReason != reasonExpired || counter.calls.Load() != attempts {
		t.Fatalf("expiry reopened = %+v %v", got, err)
	}
	t.Logf("%d deliberate refreshes produced exactly %d list requests, including one offline attempt", attempts, counter.calls.Load())
}

func TestDesktopColdOfflineAndNewerCache(t *testing.T) {
	f, c, _ := desktopFixture(t, false)
	f.server.Close()
	client, err := Open(Options{Root: c.root, Home: f.home, Desktop: c, Site: f.server.URL})
	if err != nil {
		t.Fatal(err)
	}
	got, err := client.Refresh(t.Context())
	if err != nil || got.List != nil || got.Reachable || got.Fresh || got.TriedAt.IsZero() {
		t.Fatalf("cold offline = %+v %v", got, err)
	}
	if err := os.WriteFile(client.path, []byte("wrong"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := client.Kept(); err != nil || got.RefusedReason != reasonKept || got.List != nil {
		t.Fatalf("damaged cache = %+v %v", got, err)
	}
	next := `{"schema_version":2,"future":true}`
	if err := os.WriteFile(client.path, []byte(next), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Refresh(t.Context()); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("new format: %v", err)
	}
	if b, err := os.ReadFile(client.path); err != nil || string(b) != next {
		t.Fatal("newer cache replaced")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.Refresh(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled refresh: %v", err)
	}
}

func TestDesktopStagingManifestOnlyIncludesPinnedSupplementalFiles(t *testing.T) {
	_, c, _ := desktopFixture(t, true)
	if err := os.WriteFile(filepath.Join(c.root, "personal.file"), []byte("not for packaging"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := c.Files(); !slices.Equal(got, []string{"app-list.pb", "desktop.v1.json", "install/vrooli-release.pub"}) {
		t.Fatal(got)
	}
	_, c, _ = desktopFixture(t, false)
	c.packages = map[string]StagedPackage{"z": {}, "a": {Started: "set"}}
	expected := []string{"desktop.v1.json", "install/vrooli-release.pub", "packages/a.entry.json", "packages/a.tar.gz", "packages/a/started.json", "packages/z.entry.json", "packages/z.tar.gz"}
	if got := c.Files(); !slices.Equal(got, expected) {
		t.Fatal(got)
	}
}

func TestDesktopDamagedCacheDoesNotRestoreWithdrawnBundle(t *testing.T) {
	f, c, _ := desktopFixture(t, true)
	client, err := Open(Options{Root: c.root, Home: f.home, Desktop: c, Site: f.server.URL, Now: func() time.Time { return f.now }})
	if err != nil {
		t.Fatal(err)
	}
	f.site.answer = f.desktopList(3, "replacement")
	if got, err := client.Refresh(t.Context()); err != nil || got.List.GetSequence() != 3 || !got.Fresh {
		t.Fatal("initial signed list", got, err)
	}
	if err = os.WriteFile(client.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	// The signed built-in copy can still identify rooms but cannot stand in for
	// a damaged newer edition when deciding which packages to let someone add.
	check := func(got Status, err error) {
		t.Helper()
		if err != nil || got.Fresh || got.RefusedReason != reasonKept || got.List.GetSequence() != 2 {
			t.Fatalf("damaged cache restored old permission: %+v %v", got, err)
		}
	}
	check(client.Kept())
	f.site.answer = f.desktopList(4, "other")
	f.site.answer.List[0] ^= 1
	check(client.Refresh(t.Context()))
	check(client.Kept())
	f.site.answer = f.desktopList(5, "another")
	if got, err := client.Refresh(t.Context()); err != nil || got.List.GetSequence() != 5 || !got.Fresh || got.RefusedReason != "" {
		t.Fatal("verified recovery", got, err)
	}
	if err = os.WriteFile(client.path, []byte(`{"schema_version":1,"refused_reason":"private-path-from-damaged-state"}`), 0600); err != nil {
		t.Fatal(err)
	}
	check(client.Kept())
	f.server.Close()
	check(client.Refresh(t.Context()))
	check(client.Kept())
}

func TestDesktopLiveReadScopesAreCanonicalPinnedAndOmittedWithoutScopes(t *testing.T) {
	_, c, _ := desktopFixture(t, true)
	path := filepath.Join(c.root, desktopLayoutFile)
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.WriteFile(path, original, 0o600); err != nil {
			t.Fatal(err)
		}
	}()
	readLayout := func(t *testing.T) DesktopLayout {
		t.Helper()
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var layout DesktopLayout
		if err := json.Unmarshal(raw, &layout); err != nil {
			t.Fatal(err)
		}
		return layout
	}
	writeLayout := func(t *testing.T, layout DesktopLayout) string {
		t.Helper()
		encoded, err := json.Marshal(layout)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		return fingerprint(encoded)
	}

	old := readLayout(t)
	old.LiveReadScopes = nil
	oldPin := writeLayout(t, old)
	oldRaw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(oldRaw), "live_read_scopes") {
		t.Fatal("a layout without live scopes changed its canonical shape")
	}
	legacy, err := readDesktop(c.root, oldPin, c.OS, c.Arch)
	if err != nil {
		t.Fatalf("old pin without live scopes: %v", err)
	}
	if scope, ok := legacy.LiveReadScope("personal-planner"); ok || scope != "" {
		t.Fatalf("old pin lookup = %q, %v", scope, ok)
	}
	if scope, ok := (*DesktopCatalog)(nil).LiveReadScope("personal-planner"); ok || scope != "" {
		t.Fatalf("nil lookup = %q, %v", scope, ok)
	}

	fresh := readLayout(t)
	fresh.LiveReadScopes = map[string]string{"personal-planner": "personal-planner:read"}
	newPin := writeLayout(t, fresh)
	checked, err := readDesktop(c.root, newPin, c.OS, c.Arch)
	if err != nil {
		t.Fatalf("new pin with live scopes: %v", err)
	}
	if scope, ok := checked.LiveReadScope("personal-planner"); !ok || scope != "personal-planner:read" {
		t.Fatalf("new pin lookup = %q, %v", scope, ok)
	}
	if scope, ok := checked.LiveReadScope("missing"); ok || scope != "" {
		t.Fatalf("missing lookup = %q, %v", scope, ok)
	}

	// Keeping the old pin while changing the live scope is tampering.
	tampered := readLayout(t)
	tampered.LiveReadScopes = map[string]string{"personal-planner": "personal-planner:write"}
	if err := os.WriteFile(path, mustJSON(t, tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readDesktop(c.root, newPin, c.OS, c.Arch); err == nil {
		t.Fatal("tampered live scopes accepted under the old pin")
	}

	for name, scopes := range map[string]map[string]string{
		"write":        {"personal-planner": "personal-planner:write"},
		"wildcard":     {"*": "*:read"},
		"wildcard app": {"personal-planner": "*:read"},
		"wildcard eff": {"personal-planner": "personal-planner:*"},
		"empty":        {"personal-planner": ""},
		"padded":       {"personal-planner": " personal-planner:read"},
		"mismatch":     {"personal-planner": "nutrition-planner:read"},
		"bad slug":     {"Personal_Planner": "Personal_Planner:read"},
	} {
		t.Run(name, func(t *testing.T) {
			layout := readLayout(t)
			layout.LiveReadScopes = scopes
			badPin := writeLayout(t, layout)
			if _, err := readDesktop(c.root, badPin, c.OS, c.Arch); err == nil {
				t.Fatalf("malformed live scopes %v accepted", scopes)
			}
			if err := os.WriteFile(path, original, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestStageLiveReadScopesProjectsForNormalAndPrivateAndOmitsMinimalFixtures(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t)
	for _, private := range []bool{false, true} {
		r := DesktopStage{Root: root, Out: filepath.Join(t.TempDir(), "catalog"), OS: runtime.GOOS, Arch: runtime.GOARCH}
		pin, err := stageDesktop(t.Context(), r, f.key.PublicPEM, nil, private)
		if err != nil {
			t.Fatalf("private=%v stage: %v", private, err)
		}
		c, err := CheckDesktop(t.Context(), r.Out, pin, r.OS, r.Arch)
		if err != nil {
			t.Fatalf("private=%v check: %v", private, err)
		}
		if scope, ok := c.LiveReadScope("personal-planner"); !ok || scope != "personal-planner:read" {
			t.Fatalf("private=%v live scope = %q, %v", private, scope, ok)
		}
	}
	for _, minimal := range []string{t.TempDir(), func() string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, "scenarios", "empty"), 0o700); err != nil {
			t.Fatal(err)
		}
		return dir
	}()} {
		scopes, err := stageLiveReadScopes(minimal)
		if err != nil || scopes != nil {
			t.Fatalf("minimal fixture scopes = %#v, %v", scopes, err)
		}
	}
	corrupt := t.TempDir()
	if err := os.MkdirAll(filepath.Join(corrupt, "cli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corrupt, "cli", "manifest.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if scopes, err := stageLiveReadScopes(corrupt); err == nil || scopes != nil {
		t.Fatalf("corrupt project manifest scopes = %#v, %v", scopes, err)
	}
	shape := DesktopLayout{Version: 1, OS: "windows", Arch: "amd64", Scenarios: "scenarios", Resources: "resources",
		Runtime: json.RawMessage(`{"version":1}`), Anchor: strings.Repeat("a", 64)}
	encoded := mustJSON(t, shape)
	if strings.Contains(string(encoded), "live_read_scopes") {
		t.Fatal("omitted live scopes still encode a key")
	}
}
