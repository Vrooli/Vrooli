package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	component "github.com/vrooli/vrooli/packages/desktop-component"
	"github.com/vrooli/vrooli/packages/desktop-component/offers"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
	listv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/proto"
	downloadhttp "landing-page-business-suite-api/handlers/delivery"
	"landing-page-business-suite-api/internal/delivery"
)

const (
	appListBundle  = "app-list-test"
	releaseBearer  = "Bearer release"
	appListBucket  = "packages"
	packageAddress = "https://store.example.test/"
)

type packageStorage struct{ delivery.Storage }

func (packageStorage) ProviderKey() string { return "s3" }
func (s packageStorage) New(context.Context, delivery.StorageSettings) (delivery.Storage, error) {
	return s, nil
}

func (packageStorage) PresignGet(_ context.Context, bucket, key string, _ time.Duration) (string, error) {
	return packageAddress + bucket + "/" + key, nil
}

// appListSite is the website with a database of its own and a throwaway key.
type appListSite struct {
	t       *testing.T
	url     string
	key     releasetest.Key
	catalog *delivery.CatalogService
	save    func(component.SignedEntry) int
	public  lpbsconnect.AppListServiceClient
	release lpbsconnect.AppListReleaseServiceClient
}

type releaseCaller struct{}

func (releaseCaller) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", releaseBearer)
	return http.DefaultTransport.RoundTrip(r)
}

func newAppListSite(t *testing.T) *appListSite {
	t.Helper()
	db := setupTestDB(t)
	site := &appListSite{t: t, key: releasetest.NewKey(t), catalog: delivery.NewCatalogService(db)}
	storage := delivery.NewService(db, packageStorage{})
	provider, bucket := "s3", appListBucket
	if _, err := storage.SaveSettings(t.Context(), appListBundle, delivery.StorageSettingsUpdate{Provider: &provider, Bucket: &bucket}); err != nil {
		t.Fatal(err)
	}
	bundle := func() string { return appListBundle }
	guard := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != releaseBearer {
				http.Error(w, "no", http.StatusUnauthorized)
				return
			}
			next(w, r)
		}
	}
	router := mux.NewRouter()
	downloadhttp.RegisterAppListRoutes(router, downloadhttp.AppListDependencies{BundleKey: bundle, Catalog: site.catalog, Storage: storage, Now: time.Now,
		PublicKey: func() ([]byte, error) { return site.key.PublicPEM, nil }}, guard)
	router.HandleFunc("/register", downloadhttp.RegisterComponent(downloadhttp.ComponentRegistrationDependencies{BundleKey: bundle, GetArtifact: storage.GetArtifact,
		UpsertAsset: site.catalog.UpsertAsset, SaveAppRelease: site.catalog.SaveAppRelease, DecodeJSON: decodeJSONBody, WriteError: writeJSONError, WriteData: writeJSONSuccessData}))
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	site.url = server.URL
	site.public = lpbsconnect.NewAppListServiceClient(server.Client(), server.URL, connect.WithHTTPGet())
	site.release = lpbsconnect.NewAppListReleaseServiceClient(&http.Client{Transport: releaseCaller{}}, server.URL)
	site.save = func(signed component.SignedEntry) int {
		entry := signed.Entry
		var artifact int64
		if err := db.QueryRow(`INSERT INTO download_artifacts (bundle_key, app_key, bucket, object_key, size_bytes, sha256, content_type, platform, release_version, metadata)
			VALUES ($1,$2,$3,$4,$5,$6,'application/gzip','linux',$7,'{"architecture":"amd64"}') RETURNING id`,
			appListBundle, entry.ID, appListBucket, entry.SHA256, entry.Size, entry.SHA256, entry.Version).Scan(&artifact); err != nil {
			t.Fatal(err)
		}
		body, err := json.Marshal(map[string]any{"artifact_id": artifact, "platform": "linux-x64", "entry": signed})
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.Post(server.URL+"/register", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			text, _ := io.ReadAll(response.Body)
			t.Logf("register: %s", text)
		}
		return response.StatusCode
	}
	return site
}

func (s *appListSite) app(id string, metadata map[string]any) {
	s.t.Helper()
	if _, err := s.catalog.UpsertApp(delivery.App{BundleKey: appListBundle, AppKey: id, Name: strings.ToUpper(id), Tagline: "Does " + id + ".", IconURL: "/icons/" + id + ".png", Metadata: metadata}); err != nil {
		s.t.Fatal(err)
	}
}

// upload packages an app and registers it the way the release path does.
func (s *appListSite) upload(id string, day int) component.SignedEntry {
	s.t.Helper()
	tree := s.t.TempDir()
	if err := os.MkdirAll(filepath.Join(tree, ".vrooli"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	// 1e2 and the order of members are what a database that reads JSON would change.
	manifest := `{"service":{"name":"` + id + `"},"z":1e2,"components":{"api":{}},"a":1.0}`
	if err := os.WriteFile(filepath.Join(tree, ".vrooli", "service.json"), []byte(manifest), 0o644); err != nil {
		s.t.Fatal(err)
	}
	entry, err := component.PackApp(tree, filepath.Join(s.t.TempDir(), "app.tar.gz"), component.Entry{Version: "1.0.0", Publisher: component.VrooliPublisher,
		OS: "linux", Arch: "amd64", License: "MIT", ReleasedAt: time.Date(2026, 12, day, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)})
	if err != nil {
		s.t.Fatal(err)
	}
	entry.ArtifactURL = offers.FileURL(s.url, entry.ID, entry.SHA256)
	signed := s.key.Entry(s.t, entry)
	if code := s.save(signed); code != http.StatusOK {
		s.t.Fatalf("register answered %d", code)
	}
	return signed
}

func (s *appListSite) prepare() (*listv1.AppList, bool) {
	s.t.Helper()
	response, err := s.release.PrepareAppList(s.t.Context(), connect.NewRequest(&listv1.PrepareAppListRequest{}))
	if err != nil {
		s.t.Fatal(err)
	}
	list, err := offers.Decode(response.Msg.GetList())
	if err != nil {
		s.t.Fatal(err)
	}
	return list, response.Msg.GetChanged()
}

func (s *appListSite) publish(list *listv1.AppList) error {
	s.t.Helper()
	_, err := s.release.PublishAppList(s.t.Context(), connect.NewRequest(&listv1.PublishAppListRequest{Signed: s.key.List(s.t, list)}))
	return err
}

// read is what a computer does with the list.
func (s *appListSite) read() *listv1.AppList {
	s.t.Helper()
	response, err := s.public.GetAppList(s.t.Context(), connect.NewRequest(&listv1.GetAppListRequest{}))
	if err != nil {
		s.t.Fatal(err)
	}
	if cache := response.Header().Get("Cache-Control"); !strings.HasPrefix(cache, "public") {
		s.t.Errorf("the list cannot be cached: %q", cache)
	}
	list, err := offers.Verify(response.Msg.GetSigned(), s.key.PublicPEM)
	if err != nil {
		s.t.Fatal(err)
	}
	return list
}

func (s *appListSite) get(url string) (int, string, http.Header) {
	s.t.Helper()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Get(url)
	if err != nil {
		s.t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	return response.StatusCode, string(body), response.Header
}

func TestAppListIsPublishedSignedAndServed(t *testing.T) {
	s := newAppListSite(t)
	if _, err := s.public.GetAppList(t.Context(), connect.NewRequest(&listv1.GetAppListRequest{})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("before the first list: %v", err)
	}
	s.app("tide-notes", map[string]any{delivery.PriceMetadataKey: "included"})
	s.app("bird-song", map[string]any{delivery.PriceMetadataKey: "included"})
	first := s.upload("tide-notes", 1)
	s.upload("bird-song", 1)
	list, changed := s.prepare()
	if !changed || list.GetSequence() != 1 || len(list.GetApps()) != 2 {
		t.Fatalf("prepared changed=%t %v", changed, list)
	}
	if err := s.publish(list); err != nil {
		t.Fatal(err)
	}
	if err := s.publish(list); err != nil {
		t.Fatalf("publishing the same list again is not safe: %v", err)
	}
	served := s.read()
	bird, tide := served.GetApps()[0], served.GetApps()[1]
	if bird.GetId() != "bird-song" || tide.GetPrice() != listv1.AppPrice_APP_PRICE_INCLUDED || tide.GetIconUrl() != s.url+"/icons/tide-notes.png" {
		t.Fatalf("served %v", served)
	}
	if _, changed := s.prepare(); changed {
		t.Fatal("nothing changed, and a new list is asked for")
	}

	code, body, _ := s.get(tide.GetPackages()[0].GetEntryUrl())
	var signed component.SignedEntry
	if code != http.StatusOK || json.Unmarshal([]byte(body), &signed) != nil {
		t.Fatalf("entry answered %d %s", code, body)
	}
	if err := signed.Verify(string(s.key.PublicPEM)); err != nil {
		t.Fatalf("the stored entry no longer verifies: %v", err)
	}
	if err := offers.MatchesEntry(tide, tide.GetPackages()[0], signed.Entry); err != nil {
		t.Fatal(err)
	}
	if code, _, header := s.get(signed.Entry.ArtifactURL); code != http.StatusTemporaryRedirect || !strings.HasPrefix(header.Get("Location"), packageAddress) {
		t.Fatalf("file answered %d %v", code, header)
	}

	// The old release answers until the new list is out, and after.
	second := s.upload("tide-notes", 2)
	if code, _, _ := s.get(first.Entry.ArtifactURL); code != http.StatusTemporaryRedirect {
		t.Fatalf("the published release disappeared before the next list: %d", code)
	}
	list, _ = s.prepare()
	if got := list.GetApps()[1].GetPackages(); len(got) != 1 || got[0].GetSha256() != second.Entry.SHA256 {
		t.Fatalf("the newest release is not the one on offer: %v", got)
	}
	if err := s.publish(list); err != nil {
		t.Fatal(err)
	}

	if _, err := s.release.WithdrawApp(t.Context(), connect.NewRequest(&listv1.WithdrawAppRequest{Id: "tide-notes", Reason: "Its maker stopped."})); err != nil {
		t.Fatal(err)
	}
	list, _ = s.prepare()
	if err := s.publish(list); err != nil {
		t.Fatal(err)
	}
	if served = s.read(); len(served.GetApps()) != 1 || served.GetWithdrawn()[0].GetReason() != "Its maker stopped." || served.GetSequence() != 3 {
		t.Fatalf("after withdrawal %v", served)
	}
	if code, _, _ := s.get(second.Entry.ArtifactURL); code != http.StatusGone {
		t.Fatalf("a withdrawn app is still handed out: %d", code)
	}
	if _, err := s.release.WithdrawApp(t.Context(), connect.NewRequest(&listv1.WithdrawAppRequest{Id: "tide-notes", Reason: "Back.", Restore: true})); err != nil {
		t.Fatal(err)
	}
	if list, _ = s.prepare(); len(list.GetApps()) != 2 || len(list.GetWithdrawn()) != 0 {
		t.Fatalf("after offering it again %v", list)
	}
}

func TestAppListRefusesWhatTheReleaseKeyOrTheRecordsDoNotSay(t *testing.T) {
	s := newAppListSite(t)
	s.app("tide-notes", map[string]any{delivery.PriceMetadataKey: "included"})
	s.upload("tide-notes", 1)
	good, _ := s.prepare()

	signed := releasetest.NewKey(t).List(t, good)
	if _, err := s.release.PublishAppList(t.Context(), connect.NewRequest(&listv1.PublishAppListRequest{Signed: signed})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("another key: %v", err)
	}
	for name, change := range map[string]func(*listv1.AppList){
		"a price the records do not have": func(l *listv1.AppList) { l.Apps[0].Price = listv1.AppPrice_APP_PRICE_BUY },
		"a number that skips":             func(l *listv1.AppList) { l.Sequence += 5 },
	} {
		list := proto.CloneOf(good)
		change(list)
		if err := s.publish(list); connect.CodeOf(err) != connect.CodeAborted {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := s.publish(good); err != nil {
		t.Fatal(err)
	}
	s.upload("tide-notes", 2)
	next, _ := s.prepare()
	if err := s.publish(next); err != nil {
		t.Fatal(err)
	}
	if err := s.publish(good); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("an older list replaced a newer one: %v", err)
	}
}

func TestAnAppThatCannotBeOfferedDoesNotHoldUpTheOthers(t *testing.T) {
	s := newAppListSite(t)
	s.app("bird-song", nil)
	s.app("tide-notes", map[string]any{delivery.PriceMetadataKey: "included"})
	s.app("whale-map", map[string]any{delivery.PriceMetadataKey: "buy"})
	s.app("zebra-log", map[string]any{delivery.PriceMetadataKey: "in_your_plan"})
	paid := ""
	for _, id := range []string{"bird-song", "tide-notes", "whale-map", "zebra-log"} {
		if signed := s.upload(id, 1); id == "whale-map" {
			paid = signed.Entry.ArtifactURL
		}
	}
	prepared, err := s.release.PrepareAppList(t.Context(), connect.NewRequest(&listv1.PrepareAppListRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	list, err := offers.Decode(prepared.Msg.GetList())
	if err != nil || len(list.GetApps()) != 1 || list.GetApps()[0].GetId() != "tide-notes" || len(prepared.Msg.GetPublished()) != 0 {
		t.Fatalf("list %v, %v", list, err)
	}
	reasons := map[string]string{"bird-song": "what it costs", "whale-map": "who paid", "zebra-log": "who paid"}
	for _, app := range prepared.Msg.GetLeftOut() {
		if want := reasons[app.GetId()]; want == "" || !strings.Contains(app.GetReason(), want) {
			t.Errorf("%s was left out because %q", app.GetId(), app.GetReason())
		}
		delete(reasons, app.GetId())
	}
	if len(reasons) != 0 {
		t.Errorf("nothing said about %v", reasons)
	}
	if err := s.publish(list); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := s.get(paid); code != http.StatusForbidden {
		t.Errorf("an app that costs something was handed out: %d", code)
	}
}

func TestAppListReleaseRoutesAreProtected(t *testing.T) {
	s := newAppListSite(t)
	anyone := lpbsconnect.NewAppListReleaseServiceClient(http.DefaultClient, s.url)
	_, prepare := anyone.PrepareAppList(t.Context(), connect.NewRequest(&listv1.PrepareAppListRequest{}))
	_, publish := anyone.PublishAppList(t.Context(), connect.NewRequest(&listv1.PublishAppListRequest{Signed: &listv1.SignedAppList{}}))
	_, withdraw := anyone.WithdrawApp(t.Context(), connect.NewRequest(&listv1.WithdrawAppRequest{Id: "x", Reason: "y"}))
	for name, err := range map[string]error{"prepare": prepare, "publish": publish, "withdraw": withdraw} {
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("%s is open to anyone: %v", name, err)
		}
	}
}
