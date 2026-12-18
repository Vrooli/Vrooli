package formats

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func uploadScan(t *testing.T, name, query string) *httptest.ResponseRecorder {
	t.Helper()
	data, err := os.ReadFile("testdata/scanned-resume.pdf")
	require.NoError(t, err)
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	p, err := m.CreateFormFile("file", name)
	require.NoError(t, err)
	_, err = p.Write(data)
	require.NoError(t, err)
	require.NoError(t, m.Close())
	req := httptest.NewRequest(http.MethodPost, "/api/v1/formats/import?"+query, &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	w := httptest.NewRecorder()
	importHandler(w, req)
	return w
}
func TestScanIsOptInAndNeverReaderEvidence(t *testing.T) {
	require.Equal(t, 400, uploadScan(t, "scan.pdf", "ocr=1&view=reader").Code)
	require.Equal(t, 400, uploadScan(t, "scan.docx", "ocr=1").Code)
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("requires Poppler")
	}
	for _, query := range []string{"", "view=reader"} {
		w := uploadScan(t, "scan.pdf", query)
		require.Equal(t, 422, w.Code)
		require.Contains(t, w.Body.String(), "No embedded text")
	}
}
func TestLocalScanImport(t *testing.T) {
	for _, tool := range []string{"pdfinfo", "pdftoppm", "tesseract"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("requires %s", tool)
		}
	}
	w := uploadScan(t, "scan.PDF", "ocr=1")
	require.Equal(t, 200, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var result map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
	require.Equal(t, "ocr", result["method"])
	require.Equal(t, "eng", result["language"])
	require.Equal(t, 1, strings.Count(result["text"], pageBreak))
	require.Regexp(t, "(?s)Jordan Lee.*Product Designer.*2023.*2026.*Experience.*Designed checkout forms", result["text"])
}
