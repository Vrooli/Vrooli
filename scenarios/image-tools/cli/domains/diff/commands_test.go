package diff

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	d "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff/diff_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	"image-tools/cli/internal/testutil/clitest"
)

func TestDiffCommands(t *testing.T) {
	clitest.RPC(t, Register, "modes", api.DiffServiceListDiffModesProcedure, &d.ListDiffModesRequest{}, &d.ListDiffModesResponse{Modes: []*d.DiffModeInfo{{Name: "pixel", Summary: "precise"}}}, "pixel", "precise")
	dir := t.TempDir()
	for _, name := range []string{"base", "compare"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := "compare " + filepath.Join(dir, "base") + " " + filepath.Join(dir, "compare")
	for _, c := range []struct {
		args string
		want *d.DiffParams
	}{
		{" --out " + filepath.Join(dir, "heatmap"), &d.DiffParams{Mode: d.DiffMode_DIFF_MODE_PIXEL, IncludeHeatmap: true}},
		{" --mode perceptual --no-heatmap --tolerance 0.5 --highlight #fa0", &d.DiffParams{Mode: d.DiffMode_DIFF_MODE_PERCEPTUAL, HighlightHex: "#fa0", Tolerance: 0.5}},
	} {
		t.Run(c.args, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("POST /api/v1/diff/compare", func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseMultipartForm(4096); err != nil {
					t.Error(err)
					return
				}
				got := &d.DiffParams{}
				if err := protojson.Unmarshal([]byte(r.FormValue("params")), got); err != nil || !proto.Equal(got, c.want) {
					t.Errorf("got %v want %v (%v)", got, c.want, err)
				}
				for _, field := range []string{"base", "compare"} {
					f, _, err := r.FormFile(field)
					if err != nil {
						t.Error(err)
						return
					}
					b, _ := io.ReadAll(f)
					f.Close()
					if string(b) != field {
						t.Error("wrong image", field)
					}
				}
				if c.want.IncludeHeatmap {
					fmt.Fprint(w, `{"verdict":"different","warnings":["cropped"],"heatmapRef":"map","changedPixels":"4","totalPixels":"8"}`)
				} else {
					fmt.Fprint(w, `{"verdict":"different","warnings":["cropped"]}`)
				}
			})
			mux.HandleFunc("GET /api/v1/blobs/map", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "result") })
			clitest.Check(t, Register, mux, cmd+c.args, "", "DIFFERENT", "warning: cropped", "dimensions differ", "PSNR")
			if c.want.IncludeHeatmap {
				if data, err := os.ReadFile(filepath.Join(dir, "heatmap")); string(data) != "result" || err != nil {
					t.Fatalf("heatmap: %q %v", data, err)
				}
			}
		})
	}
	for _, option := range []string{"--mode invalid", "--tolerance bad", "--tolerance NaN", "--tolerance 1.3"} {
		clitest.Check(t, Register, http.NotFoundHandler(), cmd+" "+option, "--")
	}
	clitest.Check(t, Register, http.NotFoundHandler(), cmd, "404")
}
