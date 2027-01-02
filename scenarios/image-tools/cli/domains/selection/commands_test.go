package selection

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	s "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection/selection_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/cli/internal/testutil/clitest"
)

func TestSelectCommands(t *testing.T) {
	edits := []*s.SuggestedEdit{{Id: "light", Label: "Raise light", RequiresMask: true, RequiresPrompt: true}}
	clitest.RPC(t, Register, "classes", api.SelectionServiceListRegionClassesProcedure, &s.ListRegionClassesRequest{}, &s.ListRegionClassesResponse{Classes: []*s.RegionClassInfo{{Name: "sky", Summary: "Sky", Edits: edits}}}, "sky", "1 edits")
	clitest.RPC(t, Register, "suggest sky", api.SelectionServiceSuggestEditsProcedure, &s.SuggestEditsRequest{RegionClass: "sky"}, &s.SuggestEditsResponse{RegionClass: "sky", Edits: edits}, "sky", "[masked]", "needs prompt")
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.png")
	if err := os.WriteFile(path, []byte("sample"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := "segment " + path
	out := filepath.Join(dir, "mask.png")
	for _, c := range []struct {
		args string
		want *s.SegmentParams
	}{
		{"", &s.SegmentParams{Mode: s.SegmentMode_SEGMENT_MODE_AUTO}},
		{" --point .3,.4 --model small --tolerance .7 --out " + out, &s.SegmentParams{Mode: s.SegmentMode_SEGMENT_MODE_POINT, ModelOverride: "small", Tolerance: .7, Points: []*s.Point{{X: .3, Y: .4}}}},
		{" --box 0,.2,.5,.4", &s.SegmentParams{Mode: s.SegmentMode_SEGMENT_MODE_BOX, Box: &s.Box{Y: .2, Width: .5, Height: .4}}},
	} {
		t.Run(c.args, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/v1/selection/segment", func(w http.ResponseWriter, r *http.Request) {
				file, h, err := r.FormFile("file")
				if err != nil {
					t.Error(err)
					return
				}
				file.Close()
				if h.Size != 6 {
					t.Errorf("file size %d", h.Size)
				}
				got := &s.SegmentParams{}
				if err := protojson.Unmarshal([]byte(r.FormValue("params")), got); err != nil || !proto.Equal(got, c.want) {
					t.Errorf("got %v want %v (%v)", got, c.want, err)
				}
				fmt.Fprint(w, `{"maskRef":"region","regionClass":"sky","areaFraction":0.21,"warnings":["partial"]}`)
			})
			mux.HandleFunc("GET /api/v1/blobs/region", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "mask") })
			clitest.Check(t, Register, mux, cmd+c.args, "", "Selected sky", "21.0%", "partial")
		})
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "mask" {
		t.Fatalf("saved mask %q %v", b, err)
	}
	for _, args := range []string{"--mode unknown", "--mode point", "--mode box", "--point 0", "--point NaN,0", "--point 2,0", "--box .2,.1,0,.4", "--box .8,.7,.4,.2", "--point 0,0 --box 0,0,.5,.5", "--box 1,bad,2,3", "--tolerance -1"} {
		clitest.Check(t, Register, http.NotFoundHandler(), cmd+" "+args, "--")
	}
	clitest.Check(t, Register, http.NotFoundHandler(), cmd, "404")
}
