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

func TestSharedWhisperPreservesEncoderContext(t *testing.T) {
	for _, route := range []string{"/asr", "/detect-language", "/inference"} {
		for _, tc := range []struct {
			values        []string
			file, wantErr bool
		}{
			{nil, false, false}, {[]string{"0"}, false, false},
			{[]string{"512"}, false, true}, {[]string{"0", "512"}, false, true},
			{nil, true, true},
		} {
			var body bytes.Buffer
			w := multipart.NewWriter(&body)
			for _, value := range tc.values {
				if err := w.WriteField("audio_ctx", value); err != nil {
					t.Fatal(err)
				}
			}
			if tc.file {
				if _, err := w.CreateFormFile("audio_ctx", "override"); err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodPost, route, &body)
			req.Header.Set("Content-Type", w.FormDataContentType())
			got, err := adaptNativeRequest(req)
			if (err != nil) != tc.wantErr {
				t.Fatalf("%s values %v file %t got %v", route, tc.values, tc.file, err)
			}
			if err == nil && route == "/inference" {
				native := httptest.NewRequest(http.MethodPost, route, got.Body)
				native.Header = got.Header
				if native.FormValue("response_format") != "" {
					t.Fatal("direct native defaults changed")
				}
			}
		}
	}
}
