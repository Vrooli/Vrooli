package analyze

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	analysis "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/analysis"
	client "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/analysis/analysis_v1connect"
)

type available struct{}

func (available) ListAnalysisOperations(context.Context, *connect.Request[analysis.ListAnalysisOperationsRequest]) (*connect.Response[analysis.ListAnalysisOperationsResponse], error) {
	return connect.NewResponse(&analysis.ListAnalysisOperationsResponse{Operations: []*analysis.AnalysisOperationInfo{
		{Name: "probe", Summary: "Read image properties"},
		{Name: "ocr", ModelBacked: true, DefaultModelId: "letters"},
	}}), nil
}

func TestGeneratedAnalysisCommands(t *testing.T) {
	image := filepath.Join(t.TempDir(), "card.png")
	if err := os.WriteFile(image, []byte("example"), 0600); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ verb, id, response, text string }{
		{"probe", "probe", `{"probe":{"width":12,"height":10,"dominantColors":[{"hex":"#ff0055","fraction":1}]}}`, "#ff0055"},
		{"ocr", "ocr", `{"ocr":{"fullText":"Green square","language":"eng"}}`, "Green square"},
		{"nsfw", "nsfw_classify", `{"nsfw":{"label":"clean","categories":[{"label":"drawing","score":1}]}}`, "drawing"},
		{"quality", "quality_assessment", `{"quality":{"overallScore":0.9,"notes":["high contrast"]}}`, "high contrast"},
		{"duplicate", "duplicate_detect", `{"duplicate":{"phashHex":"01020304"}}`, "01020304"},
		{"faces", "face_detection", `{"faceDetection":{"imageWidth":100,"imageHeight":100,"faces":[{"box":{"x":5,"y":7,"width":8,"height":9},"score":0.86}]}}`, "Anonymous detections: 1"},
	}
	routes := http.NewServeMux()
	routes.Handle(client.NewAnalysisServiceHandler(available{}))
	for _, tc := range cases {
		routes.HandleFunc("POST /api/v1/analysis/"+tc.id, func(w http.ResponseWriter, r *http.Request) {
			part, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				return
			}
			defer part.Close()
			data, err := io.ReadAll(part)
			if err != nil || string(data) != "example" {
				t.Errorf("%s: %v, %s", tc.id, err, data)
			}
			_, _ = io.WriteString(w, tc.response)
		})
	}
	app := cliapptest.NewTestApp(t, routes)
	group, err := Register(app, cliapptest.ReadManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, args ...string) (string, error) {
		cmd := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, name)
		return cliapptest.RunCommand(t, cmd, app, args...)
	}
	if out, err := run("list"); err != nil || !strings.Contains(out, "letters") || !strings.Contains(out, "probe") {
		t.Fatalf("list: %v, %s", err, out)
	}
	for _, tc := range cases {
		t.Run(tc.verb, func(t *testing.T) {
			out, err := run(tc.verb, image)
			if err != nil || !strings.Contains(out, tc.text) {
				t.Errorf("human: %v, %s", err, out)
			}
			out, err = run(tc.verb, image, "--json")
			if err != nil || !json.Valid([]byte(out)) {
				t.Errorf("json: %v, %s", err, out)
			}
		})
	}
	if _, err := run("probe", image+".absent"); err == nil {
		t.Error("missing file uploaded")
	}
}
