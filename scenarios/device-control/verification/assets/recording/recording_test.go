package recording

import (
	"os"
	"path/filepath"
	"testing"
)

func TestOnlyOneReviewedEncoderRevision(t *testing.T) {
	core := t.TempDir()
	const encoder = `{"name":"ffmpeg","revision":"` + Revision + `"}`
	for _, entries := range []string{
		encoder, "", `{"name":"ffmpeg","revision":"1011"}`, encoder + "," + encoder,
		`{"name":"ffmpeg","revision":"` + Revision + `","revisionOverrides":{"ubuntu24.04-x64":"1011"}}`,
	} {
		data := []byte(`{"browsers":[` + entries + `]}`)
		if err := os.WriteFile(filepath.Join(core, "browsers.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := CheckRevision(core); (err == nil) != (entries == encoder) {
			t.Errorf("registry %s admission error %v", data, err)
		}
	}
}
