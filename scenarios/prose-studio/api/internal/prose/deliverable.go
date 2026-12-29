package prose

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/storage"
)

// Deliverable names the bytes a reader should open for one rendered document.
// It mirrors the wire message and is always about files that exist on disk.
type Deliverable struct {
	DeliverableID string   `json:"deliverable_id"`
	Title         string   `json:"title"`
	Words         int      `json:"words"`
	HTML          string   `json:"html"`
	Markdown      string   `json:"markdown"`
	PDF           string   `json:"pdf,omitempty"`
	Assets        []string `json:"assets,omitempty"`
	CreatedAt     string   `json:"created_at"`
}

// RenderOptions are the choices a render makes that the document does not carry.
type RenderOptions struct {
	// PDF also writes a PDF beside the HTML when a renderer is available.
	PDF bool
	// TitleOverride replaces the document title on the cover when set.
	TitleOverride string
	Byline        string
}

// pdfRenderers are the headless browsers tried, in order, when a PDF is asked
// for. Absence is not a failure: the HTML and Markdown are still written.
var pdfRenderers = []string{"google-chrome", "chromium", "chromium-browser"}

// RenderDeliverable turns an assembled document and its figures into a durable
// deliverable under the scenario's declared storage: a self-contained HTML (its
// charts and images embedded, so it opens anywhere), its Markdown, an optional
// PDF, and the copied asset files. It never writes to a source tree or a
// temporary directory.
func (s *Service) RenderDeliverable(ctx context.Context, documentID string, opts RenderOptions) (Deliverable, error) {
	if strings.TrimSpace(s.deliverablesDir) == "" {
		return Deliverable{}, ErrDeliverablesUnavailable
	}
	doc, err := s.GetDocument(ctx, documentID)
	if err != nil {
		return Deliverable{}, err
	}
	if strings.TrimSpace(doc.AssembledText) == "" {
		return Deliverable{}, fmt.Errorf("%w: %s", ErrDocumentNotAssembled, documentID)
	}
	title := doc.Title
	if strings.TrimSpace(opts.TitleOverride) != "" {
		title = opts.TitleOverride
	}
	if strings.TrimSpace(title) == "" {
		title = doc.ID
	}

	outdir := filepath.Join(s.deliverablesDir, doc.ID)
	deliverable, err := s.writeDeliverable(doc, opts, title, outdir)
	if err != nil {
		return Deliverable{}, err
	}
	manifest, err := json.MarshalIndent(deliverable, "", " ")
	if err != nil {
		return Deliverable{}, err
	}
	if err := storage.WriteFileAtomic(filepath.Join(outdir, "deliverable.json"), manifest, storage.DefaultFilePerm); err != nil {
		return Deliverable{}, fmt.Errorf("write deliverable manifest: %w", err)
	}
	return deliverable, nil
}

func (s *Service) writeDeliverable(doc Document, opts RenderOptions, title, outdir string) (Deliverable, error) {
	assetsDir := filepath.Join(outdir, "assets")
	if err := storage.EnsureDirectory(assetsDir, storage.DefaultDirPerm); err != nil {
		return Deliverable{}, fmt.Errorf("create deliverable directory: %w", err)
	}

	figures, err := writeFigures(doc.Assets, assetsDir)
	if err != nil {
		return Deliverable{}, err
	}

	htmlPath := filepath.Join(outdir, "index.html")
	mdPath := filepath.Join(outdir, "index.md")
	if err := storage.WriteFileAtomic(htmlPath, []byte(renderHTML(title, opts.Byline, doc.AssembledText, figures)), storage.DefaultFilePerm); err != nil {
		return Deliverable{}, fmt.Errorf("write deliverable html: %w", err)
	}
	if err := storage.WriteFileAtomic(mdPath, []byte(renderMarkdown(title, opts.Byline, doc.AssembledText, figures)), storage.DefaultFilePerm); err != nil {
		return Deliverable{}, fmt.Errorf("write deliverable markdown: %w", err)
	}

	deliverable := Deliverable{
		DeliverableID: doc.ID,
		Title:         title,
		Words:         len(strings.Fields(doc.AssembledText)),
		HTML:          htmlPath,
		Markdown:      mdPath,
		CreatedAt:     s.now().UTC().Format(time.RFC3339),
	}
	for _, f := range figures {
		if f.File != "" {
			deliverable.Assets = append(deliverable.Assets, filepath.Base(f.File))
		}
	}
	if opts.PDF {
		if pdfPath, ok := renderPDF(htmlPath, outdir); ok {
			deliverable.PDF = pdfPath
		}
	}
	return deliverable, nil
}

// figure is one asset prepared for rendering: the inline body for HTML, the
// file it was written to for Markdown, and its caption.
type figure struct {
	HTML    string
	File    string
	Caption string
}

// writeFigures renders every asset into an HTML body (inline SVG or a data URI)
// and, for the Markdown copy, a file under assetsDir.
func writeFigures(assets []Asset, assetsDir string) ([]figure, error) {
	figures := make([]figure, 0, len(assets))
	for _, a := range assets {
		caption := a.Caption
		if caption == "" {
			caption = a.Alt
		}
		switch a.Kind {
		case AssetKindChart:
			if a.Chart == nil {
				continue
			}
			svg := ChartSVG(*a.Chart)
			name := a.ID + ".svg"
			if err := storage.WriteFileAtomic(filepath.Join(assetsDir, name), []byte(svg), storage.DefaultFilePerm); err != nil {
				return nil, fmt.Errorf("write chart asset: %w", err)
			}
			figures = append(figures, figure{HTML: svg, File: name, Caption: caption})
		case AssetKindImage:
			name := a.ID + imageExt(a.MediaType)
			if err := storage.WriteFileAtomic(filepath.Join(assetsDir, name), a.Content, storage.DefaultFilePerm); err != nil {
				return nil, fmt.Errorf("write image asset: %w", err)
			}
			var body string
			if a.MediaType == "image/svg+xml" {
				body = string(a.Content)
			} else {
				body = fmt.Sprintf(`<img src="data:%s;base64,%s" alt="%s">`,
					a.MediaType, base64.StdEncoding.EncodeToString(a.Content), html.EscapeString(altOr(a, caption)))
			}
			figures = append(figures, figure{HTML: body, File: name, Caption: caption})
		}
	}
	return figures, nil
}

func altOr(a Asset, caption string) string {
	if strings.TrimSpace(a.Alt) != "" {
		return a.Alt
	}
	return caption
}

func imageExt(mediaType string) string {
	switch mediaType {
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	case "image/svg+xml":
		return ".svg"
	default:
		return ".png"
	}
}

func paragraphs(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, p := range strings.Split(text, "\n\n") {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

const deliverableStyle = `body{max-width:44rem;margin:3rem auto;padding:0 1rem;font:18px/1.6 Georgia,serif;color:#1a1a1a}` +
	`h1{font-size:2rem;line-height:1.2}.byline{color:#666;margin:.2rem 0 2rem}` +
	`figure{margin:2rem 0}figure svg,figure img{max-width:100%;height:auto}` +
	`figcaption{color:#666;font-size:.9rem;margin-top:.4rem}`

func renderHTML(title, byline, text string, figures []figure) string {
	var b strings.Builder
	b.WriteString("<!doctype html>\n<html lang=\"en\"><head><meta charset=\"utf-8\">\n")
	b.WriteString("<title>" + html.EscapeString(title) + "</title>\n")
	b.WriteString("<style>" + deliverableStyle + "</style>\n</head><body>\n")
	b.WriteString("<h1>" + html.EscapeString(title) + "</h1>\n")
	if strings.TrimSpace(byline) != "" {
		b.WriteString("<p class=\"byline\">" + html.EscapeString(byline) + "</p>\n")
	}
	for _, p := range paragraphs(text) {
		b.WriteString("<p>" + html.EscapeString(p) + "</p>\n")
	}
	for _, f := range figures {
		b.WriteString("<figure>" + f.HTML)
		if f.Caption != "" {
			b.WriteString("<figcaption>" + html.EscapeString(f.Caption) + "</figcaption>")
		}
		b.WriteString("</figure>\n")
	}
	b.WriteString("</body></html>\n")
	return b.String()
}

func renderMarkdown(title, byline, text string, figures []figure) string {
	var b strings.Builder
	b.WriteString("# " + title + "\n\n")
	if strings.TrimSpace(byline) != "" {
		b.WriteString("*" + byline + "*\n\n")
	}
	b.WriteString(strings.TrimSpace(text) + "\n\n")
	for _, f := range figures {
		if f.File == "" {
			continue
		}
		b.WriteString(fmt.Sprintf("![%s](assets/%s)\n\n", f.Caption, f.File))
		if f.Caption != "" {
			b.WriteString("*" + f.Caption + "*\n\n")
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// renderPDF prints the HTML with a headless browser when one is installed. It
// reports whether a PDF was written; a missing browser is not an error, because
// the HTML and Markdown are already durable deliverables on their own.
func renderPDF(htmlPath, outdir string) (string, bool) {
	chrome := ""
	for _, candidate := range pdfRenderers {
		if path, err := exec.LookPath(candidate); err == nil {
			chrome = path
			break
		}
	}
	if chrome == "" {
		return "", false
	}
	pdfPath := filepath.Join(outdir, "index.pdf")
	profile, err := storage.CreateTempDir("", "prose-pdf-")
	if err != nil {
		return "", false
	}
	defer func() { _ = storage.RemoveTree(profile) }()
	cmd := exec.Command(chrome, "--headless", "--no-sandbox", "--disable-gpu",
		"--user-data-dir="+profile, "--no-pdf-header-footer",
		"--print-to-pdf="+pdfPath, "file://"+htmlPath)
	if err := cmd.Run(); err != nil {
		return "", false
	}
	if _, err := os.Stat(pdfPath); err != nil {
		return "", false
	}
	return pdfPath, true
}
