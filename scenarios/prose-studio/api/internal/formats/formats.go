// Package formats imports and exports editable prose documents.
package formats

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"

	"strings"
	"time"
)

const maxUpload = 20 << 20

// Register mounts the document import, export, and rendered preview API.
func Register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/formats/import", importHandler)
	mux.HandleFunc("/api/v1/formats/export", exportHandler)
	mux.HandleFunc("/api/v1/formats/preview", previewHandler)
}

func importHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		http.Error(w, "upload must be a multipart file under 20 MB", http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing file field", http.StatusBadRequest)
		return
	}
	defer file.Close()
	reader := r.URL.Query().Get("view") == "reader"
	scan := r.URL.Query().Get("ocr") == "1"
	if scan && (reader || !strings.EqualFold(filepath.Ext(header.Filename), ".pdf")) {
		http.Error(w, "OCR is only available for editable PDF imports", http.StatusBadRequest)
		return
	}
	result, err := extract(r.Context(), file, header, reader, scan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if strings.TrimSpace(result.Text) == "" {
		if strings.EqualFold(filepath.Ext(header.Filename), ".docx") && (reader || (result.Header == "" && result.Footer == "")) {
			http.Error(w, "No body text in this Word document. Check the header and footer in editable import.", http.StatusUnprocessableEntity)
			return
		}
		if result.Header == "" && result.Footer == "" {
			http.Error(w, "No embedded text found. For a scanned PDF, choose Read scanned PDF under PDF & Word.", http.StatusUnprocessableEntity)
			return
		}
	}
	if draft := r.MultipartForm.Value["draft"]; reader && len(draft) == 1 {
		result.Comparison = compareDraft(draft[0], result.Text)
	}
	result.Filename = filepath.Base(header.Filename)
	if scan {
		result.Method = "ocr"
		result.Language = "eng"
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
}

func exportHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var req exportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpload)).Decode(&req); err != nil {
		http.Error(w, "invalid export request", http.StatusBadRequest)
		return
	}
	format := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(req.Format), "."))
	if format != "pdf" && format != "docx" {
		http.Error(w, "format must be pdf or docx", http.StatusBadRequest)
		return
	}
	if len(req.Text) > maxUpload {
		http.Error(w, "text is too large", http.StatusRequestEntityTooLarge)
		return
	}
	var data []byte
	var err error
	if format == "docx" {
		data, err = makeDOCX(req.Text, req.Style, req.Title)
	} else {
		data, err = renderPDF(r.Context(), req.Text, req.Style, req.Title)
	}
	if err != nil {
		http.Error(w, "document rendering failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	name := safeName(req.Title)
	w.Header().Set("Content-Type", map[string]string{"pdf": "application/pdf", "docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}[format])
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+"."+format))
	w.Write(data)
}

func previewHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var req exportRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpload)).Decode(&req); err != nil {
		http.Error(w, "invalid preview request", http.StatusBadRequest)
		return
	}
	if len(req.Text) > maxUpload {
		http.Error(w, "text is too large", http.StatusRequestEntityTooLarge)
		return
	}
	pdf, err := renderPDF(r.Context(), req.Text, req.Style, req.Title)
	if err != nil {
		http.Error(w, "preview rendering failed: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", "inline; filename=preview.pdf")
	w.Write(pdf)
}

type exportRequest struct {
	Text   string `json:"text"`
	Format string `json:"format"`
	Style  string `json:"style"`
	Title  string `json:"title"`
}

type importedDocument struct {
	Header     string             `json:"header,omitempty"`
	Footer     string             `json:"footer,omitempty"`
	Text       string             `json:"text"`
	Filename   string             `json:"filename"`
	Method     string             `json:"method,omitempty"`
	Language   string             `json:"language,omitempty"`
	Comparison *draftComparison   `json:"draftComparison,omitempty"`
	Difference *readingDifference `json:"readingDifference,omitempty"`
}
type readingDifference struct {
	Reader string `json:"reader"`
	Layout string `json:"layout"`
}

// Keep the reader text authoritative. Report the first difference between
// Poppler's default order and physical layout, ignoring whitespace changes.
func compareReadings(reader, layout string) *readingDifference {
	a, b := strings.Fields(reader), strings.Fields(layout)
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	if i == len(a) && i == len(b) {
		return nil
	}
	snippet := func(words []string) string {
		text := strings.Join(words[max(0, i-3):min(len(words), i+7)], " ")
		if len(text) > 480 {
			return string([]rune(text)[:min(120, len([]rune(text)))]) + "…"
		}
		return text
	}
	return &readingDifference{Reader: snippet(a), Layout: snippet(b)}
}

func extract(ctx context.Context, f multipart.File, h *multipart.FileHeader, reader, scan bool) (importedDocument, error) {
	var result importedDocument
	ext := strings.ToLower(filepath.Ext(h.Filename))
	data, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
	if err != nil {
		return result, err
	}
	if len(data) > maxUpload {
		return result, fmt.Errorf("file exceeds 20 MB")
	}
	switch ext {
	case ".docx":
		err = importWord(data, reader, &result)
		return result, err
	case ".pdf":
		path, err := os.MkdirTemp("", "prose-import-")
		if err != nil {
			return result, err
		}
		defer os.RemoveAll(path)
		pdf := filepath.Join(path, "input.pdf")
		if err = os.WriteFile(pdf, data, 0600); err != nil {
			return result, err
		}
		if scan {
			result.Text, err = scanPDF(ctx, pdf)
			return result, err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		result.Text, err = pdfText(ctx, pdf, !reader, !reader)
		if err == nil && reader && result.Text != "" {
			layout, e := pdfText(ctx, pdf, true, false)
			if e != nil {
				return result, e
			}
			result.Difference = compareReadings(result.Text, layout)
		}
		return result, err
	default:
		return result, fmt.Errorf("supported imports are PDF and DOCX")
	}
}

func pdfText(ctx context.Context, pdf string, layout, editable bool) (string, error) {
	args := []string{"-enc", "UTF-8"}
	if layout {
		args = append(args, "-layout")
	}
	cmd := exec.CommandContext(ctx, "pdftotext", append(args, pdf, "-")...)
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("could not extract PDF text (pdftotext required): %w", err)
	}
	if editable {
		if len(bytes.TrimSpace(out)) == 0 {
			return "", nil
		}
		pages := strings.Split(strings.TrimSuffix(string(out), "\f"), "\f")
		for i, page := range pages {
			pages[i] = strings.TrimRight(page, "\r\n")
		}
		return strings.TrimSpace(strings.Join(pages, "\n"+pageBreak+"\n")), nil
	}
	return strings.TrimSpace(strings.ReplaceAll(string(out), "\f", "\n\n")), nil
}

// Preview and export share the exact DOCX layout, including font fallback,
// word wrapping, pagination and headings. Only generated DOCX reaches Office.
func renderPDF(ctx context.Context, text, style, title string) ([]byte, error) {
	bin, err := exec.LookPath("libreoffice")
	if err != nil {
		return nil, fmt.Errorf("PDF rendering requires LibreOffice: %w", err)
	}
	root := ""
	// Snap applications have a private /tmp mount.
	if strings.HasPrefix(bin, "/snap/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		root = filepath.Join(home, "snap", "libreoffice", "common")
		if err = os.MkdirAll(root, 0700); err != nil {
			return nil, err
		}
	}
	dir, err := os.MkdirTemp(root, "prose-render-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	data, err := makeDOCX(text, style, title)
	if err != nil {
		return nil, err
	}
	input := filepath.Join(dir, "draft.docx")
	if err = os.WriteFile(input, data, 0600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	profile := url.URL{Scheme: "file", Path: filepath.Join(dir, "profile")}
	cmd := exec.CommandContext(ctx, bin, "-env:UserInstallation="+profile.String(), "--headless", "--convert-to", "pdf", "--outdir", dir, input)
	if err = cmd.Run(); err != nil {
		return nil, fmt.Errorf("LibreOffice failed: %w", err)
	}
	pdf, err := os.ReadFile(filepath.Join(dir, "draft.pdf"))
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, fmt.Errorf("LibreOffice did not produce a readable PDF")
	}
	return pdf, nil
}

func safeName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "document"
	}
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "document"
	}
	return b.String()
}
func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\"", "&quot;", "'", "&apos;").Replace(s)
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
func methodNotAllowed(w http.ResponseWriter) {
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}
