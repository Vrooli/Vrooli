package looks

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	l "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks/looks_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestLooksThroughManifest(t *testing.T) {
	item := &l.Look{Id: "dawn", Name: "Dawn", Kind: l.LookKind_LOOK_KIND_FILM, PromptTemplate: "sample", Steps: []*l.LookStep{{Operation: "adjust", Params: map[string]string{"brightness": "4"}}}}
	clitest.RPC(t, Register, "list --kind film", api.LooksServiceListLooksProcedure, &l.ListLooksRequest{Kind: l.LookKind_LOOK_KIND_FILM}, &l.ListLooksResponse{Looks: []*l.Look{item}}, "Dawn", "film")
	clitest.RPC(t, Register, "get dawn", api.LooksServiceGetLookProcedure, &l.GetLookRequest{Id: "dawn"}, &l.GetLookResponse{Look: item}, "adjust", "sample")
	path := filepath.Join(t.TempDir(), "look.json")
	if err := os.WriteFile(path, []byte(`{"name":"Dawn"}`), 0600); err != nil {
		t.Fatal(err)
	}
	clitest.RPC(t, Register, "create --file "+path, api.LooksServiceCreateLookProcedure, &l.CreateLookRequest{Look: &l.Look{Name: "Dawn"}}, &l.CreateLookResponse{Look: item}, "Created Look dawn")
	clitest.Check(t, Register, http.NotFoundHandler(), "update --file "+path, "include")
	if err := os.WriteFile(path, []byte(`{"name":"Dawn","id":"dawn"}`), 0600); err != nil {
		t.Fatal(err)
	}
	clitest.RPC(t, Register, "update --file "+path, api.LooksServiceUpdateLookProcedure, &l.UpdateLookRequest{Look: &l.Look{Id: "dawn", Name: "Dawn"}}, &l.UpdateLookResponse{Look: item}, "Updated Look dawn")
	clitest.RPC(t, Register, "delete dawn", api.LooksServiceDeleteLookProcedure, &l.DeleteLookRequest{Id: "dawn"}, &l.DeleteLookResponse{}, "Deleted Look dawn")
	clitest.RPC(t, Register, "compile dawn --subject sky --prompt blue --has-input", api.LooksServiceCompileLookProcedure, &l.CompileLookRequest{LookId: "dawn", Subject: "sky", Prompt: "blue", HasInput: true}, &l.CompileLookResponse{Steps: []*l.CompiledStep{{Operation: "adjust", Params: map[string]string{"brightness": "4"}}}, RequiresImage: true, Warnings: []string{"notice"}, PrimaryPrompt: "blue"}, "adjust", "notice", "requires_image=true", "blue")
	clitest.RPC(t, Register, "render-preview dawn", api.LooksServiceRenderPreviewProcedure, &l.RenderPreviewRequest{LookId: "dawn"}, &l.RenderPreviewResponse{ThumbnailRef: "preview", DeferredSteps: []string{"caption"}}, "preview", "caption")
}
