package adapters

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/databasetest"
	wire "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	"image-tools/internal/access"
	catalog "image-tools/internal/adapters"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
)

type installQueue []jobs.Spec

func (q *installQueue) Submit(_ context.Context, s jobs.Spec) (jobs.Job, error) {
	*q = append(*q, s)
	return jobs.Job{ID: "install"}, nil
}

func writableCatalog(t *testing.T) (*connectHandler, *installQueue, *sql.DB) {
	t.Helper()
	db := databasetest.NewSQLite(t)
	if _, err := db.Exec(catalog.Schema()); err != nil {
		t.Fatal(err)
	}
	_, reg := newHandler(t)
	installer := &catalog.Installer{Root: t.TempDir(), Reg: reg, Custom: catalog.NewCustomStore(db), State: catalog.NewInstallStore(db)}
	q := new(installQueue)
	return NewConnectHandler(Deps{Registry: reg, Store: catalog.NewStore(db), Installer: installer, Jobs: q}), q, db
}

func TestGuidedImportPreviewAndLocalRemoval(t *testing.T) {
	h, q, _ := writableCatalog(t)
	ctx := t.Context()
	local := filepath.Join(t.TempDir(), "paint_lora.safetensors")
	if err := os.WriteFile(local, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	const id = "local-paint"
	_, err := h.InspectAdapterSource(ctx, connect.NewRequest(&wire.InspectAdapterSourceRequest{Source: " "}))
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal(err)
	}
	preview, err := h.InspectAdapterSource(ctx, connect.NewRequest(&wire.InspectAdapterSourceRequest{Source: local}))
	if err != nil {
		t.Fatal(err)
	}
	if preview.Msg.SizeBytes != 7 || preview.Msg.Kind.Kind != "lora" || preview.Msg.Proposed.Ready {
		t.Fatal(preview.Msg)
	}
	req := &wire.ImportAdapterRequest{Id: id, Source: local, Kind: "lora", Architecture: "invalid"}
	if _, err := h.ImportAdapter(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatal(err)
	}
	if a, err := h.customAdapters(ctx); err != nil || len(a) > 0 || len(*q) > 0 {
		t.Fatalf("registered before confirmation: %v %v", a, err)
	}
	req.Architecture = string(models.ArchSDXL)
	imported, err := h.ImportAdapter(ctx, connect.NewRequest(req))
	if err != nil {
		t.Fatal(err)
	}
	if !imported.Msg.Adapter.Custom || imported.Msg.Adapter.Ready || imported.Msg.JobId != "install" || len(*q) != 1 {
		t.Fatalf("unexpected import %v queue %v", imported.Msg, *q)
	}
	var payload catalog.InstallPayload
	s := (*q)[0]
	if json.Unmarshal(s.Payload, &payload) != nil || payload.AdapterID != id || s.Lane != jobs.LaneCPU || s.Operation != catalog.InstallJobOperation {
		t.Fatalf("unexpected install %v", s)
	}
	if _, err := h.ImportAdapter(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeAlreadyExists || len(*q) != 1 {
		t.Fatal("duplicate registration retried install")
	}
	if _, err = h.deps.Installer.Install(ctx, id, nil); err != nil {
		t.Fatal(err)
	}
	install, err := h.InstallAdapter(ctx, connect.NewRequest(&wire.InstallAdapterRequest{Id: id}))
	if err != nil || !install.Msg.AlreadyInstalled || len(*q) != 1 {
		t.Fatalf("installed twice %v %v", install, err)
	}
	again, err := h.ImportAdapter(ctx, connect.NewRequest(req))
	if err != nil || !again.Msg.AlreadyInstalled || len(*q) != 1 {
		t.Fatal("lost installed receipt", again, err)
	}
	req.AttestCommercialRights = true
	if _, err := h.ImportAdapter(ctx, connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeAlreadyExists || len(*q) != 1 {
		t.Fatal("ID reused for different rights", err)
	}
	for _, enabled := range []bool{false, true} {
		updated, err := h.SetAdapterEnabled(ctx, connect.NewRequest(&wire.SetAdapterEnabledRequest{Id: id, Enabled: enabled}))
		if err != nil || updated.Msg.Adapter.Enabled != enabled {
			t.Fatal(updated, err)
		}
		read, err := h.GetAdapter(ctx, connect.NewRequest(&wire.GetAdapterRequest{Id: id}))
		if err != nil || read.Msg.Adapter.Enabled != enabled || !read.Msg.Adapter.Install.Installed {
			t.Fatal(read, err)
		}
	}
	compatible, err := h.ListCompatibleAdapters(ctx, connect.NewRequest(&wire.ListCompatibleAdaptersRequest{Architecture: req.Architecture}))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range compatible.Msg.Adapters {
		if a.Id == id && a.Custom {
			found = true
		}
	}
	if !found {
		t.Fatal("confirmed style missing from compatible list")
	}
	removed, err := h.RemoveAdapter(ctx, connect.NewRequest(&wire.RemoveAdapterRequest{Id: id}))
	if err != nil || !removed.Msg.Removed || h.deps.Installer.Installed(ctx, id) {
		t.Fatal(removed, err)
	}
	if data, err := os.ReadFile(local); err != nil || string(data) != "fixture" {
		t.Fatal("owner file changed", err)
	}
}

func TestFolderNamesBelongToOneCatalogOwner(t *testing.T) {
	h, _, db := writableCatalog(t)
	endpoint := h.folders(catalog.Folders{DB: db})
	id := h.deps.Registry.Adapters()[0].ID
	call := func(owner, method, body string, want int) string {
		t.Helper()
		r := httptest.NewRequestWithContext(access.WithOwner(t.Context(), owner), method, foldersURL, strings.NewReader(body))
		w := httptest.NewRecorder()
		endpoint(w, r)
		if w.Code != want {
			t.Fatalf("%s %d %s", body, w.Code, w.Body)
		}
		return strings.TrimSpace(w.Body.String())
	}
	for _, name := range []string{"invalid\nlabel", strings.Repeat("界", 81)} {
		call("a", "PUT", fmt.Sprintf(`{"id":%q,"folder":%q}`, id, name), 400)
	}
	call("a", "PUT", `{"id":"missing","folder":"Blue"}`, 404)
	call("a", "PUT", fmt.Sprintf(`{"id":%q,"folder":"  Blue  "}`, id), 204)
	if call("a", "GET", "", 200) != fmt.Sprintf(`{%q:"Blue"}`, id) || call("b", "GET", "", 200) != "{}" {
		t.Fatal("incorrect owner or folder")
	}
	call("a", "PUT", fmt.Sprintf(`{"id":%q,"folder":""}`, id), 204)
	if call("a", "GET", "", 200) != "{}" {
		t.Fatal("folder survived removal")
	}
}
