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
	"unicode/utf8"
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
	if scan && !editablePDF(header.Filename, reader) {
		http.Error(w, "OCR is only available for editable PDF imports", http.StatusBadRequest)
		return
	}
	result, err := extract(r.Context(), file, header, reader, scan)
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if err := result.validateBody(header.Filename, reader); err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	result.describeImport(header.Filename, reader, scan, r.MultipartForm.Value["draft"])
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, result)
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
	Chapters []chapter `json:"chapters"`
	Language string    `json:"language"`
	Text     string    `json:"text"`
	Format   string    `json:"format"`
	Style    string    `json:"style"`
	Title    string    `json:"title"`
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
	case ".doc":
		return result, importLegacyWord(ctx, data, reader, &result)
	case ".md", ".markdown", ".txt":
		return importPlainText(data, &result)
	case ".pdf":
		return extractPDF(ctx, data, reader, scan)
	default:
		return result, fmt.Errorf("supported imports are PDF, Word, and Markdown")
	}
}

// Legacy .doc is a binary OLE2 file. Convert it to DOCX with the local
// LibreOffice, then read it through the same Word reader as .docx.
func importLegacyWord(ctx context.Context, data []byte, reader bool, doc *importedDocument) error {
	docx, err := convertViaLibreOffice(ctx, data, "input.doc", "docx")
	if err != nil {
		return fmt.Errorf("could not read this Word document: %w", err)
	}
	return importWord(docx, reader, doc)
}

// Markdown and plain text are already readable; keep them editable as-is.
func importPlainText(data []byte, result *importedDocument) (importedDocument, error) {
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return *result, fmt.Errorf("choose a UTF-8 Markdown or text file")
	}
	text := strings.TrimPrefix(string(data), "\uFEFF")
	result.Text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	return *result, nil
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
	data, err := makeDOCX(text, style, title)
	if err != nil {
		return nil, err
	}
	return convertDOCX(ctx, data)
}

func convertDOCX(ctx context.Context, data []byte) ([]byte, error) {
	pdf, err := convertViaLibreOffice(ctx, data, "draft.docx", "pdf")
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, fmt.Errorf("LibreOffice did not produce a readable PDF")
	}
	return pdf, nil
}

// convertViaLibreOffice converts an Office document using the local
// LibreOffice. It writes the input into a rendering directory and reads the
// converted file back by its deterministic name.
func convertViaLibreOffice(ctx context.Context, data []byte, inputName, outputExt string) ([]byte, error) {
	bin, err := exec.LookPath("libreoffice")
	if err != nil {
		return nil, fmt.Errorf("document conversion requires LibreOffice: %w", err)
	}
	dir, err := renderDirectory(bin)
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	input := filepath.Join(dir, inputName)
	if err = os.WriteFile(input, data, 0600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	profile := url.URL{Scheme: "file", Path: filepath.Join(dir, "profile")}
	cmd := exec.CommandContext(ctx, bin, "-env:UserInstallation="+profile.String(), "--headless", "--convert-to", outputExt, "--outdir", dir, input)
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("document conversion interrupted: %w", ctx.Err())
		}
		return nil, fmt.Errorf("LibreOffice failed: %w", err)
	}
	output := filepath.Join(dir, strings.TrimSuffix(inputName, filepath.Ext(inputName))+"."+outputExt)
	converted, err := os.ReadFile(output)
	if err != nil {
		return nil, fmt.Errorf("LibreOffice did not produce a %s file", outputExt)
	}
	return converted, nil
}

func safeName(s string) string {
	clean := strings.Map(filenameRune, s)
	if clean == "" {
		return "document"
	}
	return clean
}

func filenameRune(r rune) rune {
	if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
		return r
	}
	return -1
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

func (d importedDocument) validateBody(filename string, reader bool) error {
	if strings.TrimSpace(d.Text) != "" {
		return nil
	}
	hasMargins := d.Header != "" || d.Footer != ""
	ext := strings.ToLower(filepath.Ext(filename))
	if (ext == ".docx" || ext == ".doc") && (reader || !hasMargins) {
		return fmt.Errorf("No body text in this Word document. Check the header and footer in editable import.")
	}
	if (ext == ".md" || ext == ".markdown" || ext == ".txt") && d.Text == "" {
		return fmt.Errorf("This text file has no text.")
	}
	if !hasMargins {
		return fmt.Errorf("No embedded text found. For a scanned PDF, choose Read scanned PDF under PDF & Word.")
	}
	return nil
}

func extractPDF(ctx context.Context, data []byte, reader, scan bool) (importedDocument, error) {
	var result importedDocument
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
}

func renderDirectory(bin string) (string, error) {
	root := ""
	// Snap applications have a private /tmp mount.
	if strings.HasPrefix(bin, "/snap/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		root = filepath.Join(home, "snap", "libreoffice", "common")
		if err = os.MkdirAll(root, 0700); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(root, "prose-render-")
}

func editablePDF(filename string, reader bool) bool {
	return !reader && strings.EqualFold(filepath.Ext(filename), ".pdf")
}

func (result *importedDocument) describeImport(filename string, reader, scan bool, draft []string) {
	if reader && len(draft) == 1 {
		result.Comparison = compareDraft(draft[0], result.Text)
	}
	result.Filename = filepath.Base(filename)
	if scan {
		result.Method = "ocr"
		result.Language = "eng"
	}
}
