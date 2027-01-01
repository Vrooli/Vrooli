package formats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

type chapter struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

var media = map[string]string{
	"txt":   "text/plain; charset=utf-8",
	"plain": "text/plain; charset=utf-8",
	"md":    "text/markdown; charset=utf-8",
	"docx":  "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"pdf":   "application/pdf",
	"epub":  "application/epub+zip",
}

var languageTag = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

func exportHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if r.Method != http.MethodPost {
		methodNotAllowed(w)
		return
	}
	var req exportRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpload))
	if dec.Decode(&req) != nil || dec.Decode(new(any)) != io.EOF {
		http.Error(w, "invalid export request or manuscript exceeds 20 MiB", http.StatusBadRequest)
		return
	}
	if err := req.validate(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	data, err := req.render(r.Context())
	if err != nil {
		http.Error(w, "document rendering failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	name := safeName(req.Title)
	if len(name) > 160 {
		name = name[:160]
	}
	w.Header().Set("Content-Type", media[req.Format])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name+"."+exportExtension(req.Format)))
	w.Write(data)
}

func exportExtension(format string) string {
	if format == "plain" {
		return "txt"
	}
	return format
}

func (req *exportRequest) validate() error {
	req.Format = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(req.Format), "."))
	if media[req.Format] == "" {
		return errors.New("format must be txt, plain, md, pdf, docx or epub")
	}
	if req.Language == "" {
		req.Language = "und"
	}
	if !validLanguage(req.Language) {
		return errors.New("invalid document language")
	}
	if req.Chapters != nil && (len(req.Chapters) == 0 || len(req.Chapters) > 1024 || req.Text != "") {
		return errors.New("choose one text or 1 to 1024 chapters")
	}
	switch req.Format {
	case "txt", "plain", "md":
		return nil
	}
	return req.validateXML()
}

func (req exportRequest) validateXML() error {
	if !validXMLText(req.Title) || !validXMLText(req.Text) {
		return errors.New("unsupported control character in document")
	}
	for i, c := range req.Chapters {
		if !validXMLText(c.Title) || !validXMLText(c.Text) {
			return fmt.Errorf("unsupported control character in chapter %d", i+1)
		}
	}
	return nil
}

func validXMLText(text string) bool {
	for _, r := range text {
		if r == 0xfffe || r == 0xffff || r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return false
		}
	}
	return true
}

func (req exportRequest) render(ctx context.Context) ([]byte, error) {
	switch req.Format {
	case "txt", "md":
		return req.source(), nil
	case "plain":
		return req.plain(), nil
	case "epub":
		if req.Chapters == nil {
			req.Chapters = []chapter{{Text: req.Text}}
		}
		return req.epub()
	default:
		var data []byte
		var err error
		if req.Chapters == nil {
			data, err = makeDOCX(req.Text, req.Style, req.Title)
		} else {
			data, err = req.publicationDOCX()
		}
		if err != nil || req.Format == "docx" {
			return data, err
		}
		return convertDOCX(ctx, data)
	}
}

// Preserve every line of source in text and Markdown, including explicit
// links, indentation and the final newline. Titles are optional for letters.
func (req exportRequest) source() []byte {
	if req.Chapters == nil {
		return []byte(req.Text)
	}
	var b strings.Builder
	title, separator := "", "\n\n⁂\n\n"
	if req.Format == "md" {
		title, separator = "# ", "\n\n---\n\n"
	}
	for i, c := range req.Chapters {
		if i > 0 {
			b.WriteString(separator)
		}
		if c.Title != "" {
			b.WriteString(title + c.Title + "\n\n")
		}
		b.WriteString(c.Text)
	}
	return []byte(b.String())
}

func validLanguage(tag string) bool { return len(tag) <= 64 && languageTag.MatchString(tag) }
