package server

import (
	"net/http"
	"path/filepath"
	"testing"

	hostv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/host"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestHostCatalogIsServedInBundleWithoutCheckout(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, false)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)

	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostCatalog", `{"target":"local","query":"ffmpeg"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var response hostv1.ListHostCatalogResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	foundPortable, foundSystemFFmpeg := false, false
	for _, item := range response.GetItems() {
		switch item.GetId() {
		case "portable_ffmpeg":
			foundPortable = true
			if item.GetKind() != hostv1.HostCatalogKind_HOST_CATALOG_KIND_TOOL || item.GetActionability() == "" || item.GetCostNote() == "" {
				t.Fatalf("portable item = %+v", item)
			}
		case "tool:ffmpeg":
			foundSystemFFmpeg = true
			if len(item.GetOperations()) != 0 || item.GetActionability() == "" {
				t.Fatalf("system ffmpeg item = %+v", item)
			}
		}
	}
	if !foundPortable || !foundSystemFFmpeg {
		t.Fatalf("ffmpeg search = %+v", response.GetItems())
	}
	if response.GetComputer().GetTarget() != "local" {
		t.Fatalf("computer = %+v", response.GetComputer())
	}
}

func TestHostCatalogListsSharedPartResourceFromBundle(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, true)
	testutil.Write(t, filepath.Join(bundle, "catalog", "resources", "demo", "resource.json"), `{"name":"demo","display_name":"Demo","plain_name":"Records","description":"Demo resource","cli":{"enabled":false},"driver":"external-cli","binary":"demo","privilege":"user","bundling":"host-required","requirements":{"class":"general","weight":1,"ram_mb":512,"disk_mb":1024,"source":"estimated","confidence":"low"}}`)
	testutil.Write(t, filepath.Join(bundle, "catalog", "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha","description":"Alpha","system_required":true},"dependencies":{"resources":{"demo":{"required":true}}},"hostTools":[{"name":"tmux","required":true,"reason":"session support"}]}`)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)
	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostCatalog", `{"target":"local","query":"demo"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var response hostv1.ListHostCatalogResponse
	if err := protojson.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range response.GetItems() {
		if item.GetId() == "resource:demo" {
			found = true
			if item.GetKind() != hostv1.HostCatalogKind_HOST_CATALOG_KIND_RESOURCE || item.GetActionability() == "" || item.GetCostNote() == "" || item.GetDescription() != "Demo resource" {
				t.Fatalf("resource item = %+v", item)
			}
			if item.GetState() == hostv1.HostCatalogState_HOST_CATALOG_STATE_MISSING || item.GetState() == hostv1.HostCatalogState_HOST_CATALOG_STATE_UNSPECIFIED {
				t.Fatalf("packaged resource availability was not honest unknown/ready: %+v", item)
			}
		}
	}
	if !found {
		t.Fatalf("resource not listed: %+v", response.GetItems())
	}
}
