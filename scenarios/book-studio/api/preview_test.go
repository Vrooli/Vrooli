package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestPreviewFirstPage(t *testing.T) {
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("Poppler unavailable")
	}
	id := strings.Repeat("a", 64)
	const pdf = `%PDF-1.4
1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj
2 0 obj << /Type /Pages /Count 2 /Kids [3 0 R 4 0 R] >> endobj
3 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 200 400] >> endobj
4 0 obj << /Type /Page /Parent 2 0 R /MediaBox [0 0 400 200] >> endobj
trailer << /Root 1 0 R /Size 5 >>
%%EOF
`
	for _, source := range []string{pdf, "invalid"} {
		handler := reviewHandler(func(_ context.Context, _ io.Reader, args ...string) ([]byte, error) {
			if strings.Join(args[:3], " ") != "download "+id+" pdf" {
				t.Fatalf("unexpected worker operation %v", args)
			}
			return nil, os.WriteFile(args[3], []byte(source), 0600)
		}, rendererConfig{})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/api/editions/"+id+"/preview.jpg", nil))
		if source != pdf {
			if w.Code != 422 {
				t.Fatal(w.Code)
			}
			continue
		}
		config, err := jpeg.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
		if err != nil || config.Width != 320 || config.Height != 640 || w.Header().Get("Content-Type") != "image/jpeg" {
			t.Fatalf("status %d, image %v, %v", w.Code, config, err)
		}
	}
}
