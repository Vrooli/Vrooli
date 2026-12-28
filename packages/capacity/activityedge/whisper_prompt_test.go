package activityedge

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWhisperPromptPrecedence(t *testing.T) {
	for _, tc := range []struct{ native, alias, query, want string }{
		{"body", "legacy", "prompt=query&initial_prompt=old", "body"},
		{"", "legacy", "prompt=query", "legacy"},
		{"", "", "prompt=query&initial_prompt=old", "query"},
		{"", "", "initial_prompt=old", "old"},
		{"", "", "", ""},
	} {
		t.Run(tc.want, func(t *testing.T) {
			var buf bytes.Buffer
			w := multipart.NewWriter(&buf)
			for k, v := range map[string]string{"initial_prompt": tc.alias, "prompt": tc.native} {
				if v != "" {
					if err := w.WriteField(k, v); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, "/asr?"+tc.query, &buf)
			req.Header.Set("Content-Type", w.FormDataContentType())
			adapted, err := adaptNativeRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			received := httptest.NewRequest(http.MethodPost, adapted.URL.String(), adapted.Body)
			received.Header = adapted.Header
			reader, err := received.MultipartReader()
			if err != nil {
				t.Fatal(err)
			}
			form, err := reader.ReadForm(4096)
			if err != nil {
				t.Fatal(err)
			}
			defer form.RemoveAll()
			got := form.Value["prompt"]
			if len(form.Value["initial_prompt"]) > 0 || len(got) > 1 || (len(got) == 0) != (tc.want == "") || len(got) == 1 && got[0] != tc.want {
				t.Fatalf("expected a single resolved prompt %q, got %v", tc.want, form.Value)
			}
		})
	}
}
