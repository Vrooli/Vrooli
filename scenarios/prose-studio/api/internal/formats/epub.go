package formats

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"time"
)

const epubContainer = `<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
 <rootfiles><rootfile full-path="EPUB/book.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`

const epubStyle = `body{font-family:serif;line-height:1.45;margin:5%}p{margin:0 0 .6em;white-space:pre-wrap}h1,h2,h3,h4,h5,h6{line-height:1.17;break-after:avoid;margin:1.6em 0 .65em}h1{font-size:1.8em}blockquote{margin:1em 1.5em;font-style:italic}code,pre{white-space:pre-wrap;overflow-wrap:anywhere}pre{margin:0;font-size:.9em}li{margin:.25em 0}.scene{text-align:center;white-space:pre-wrap;letter-spacing:.125em;margin:.75em 0;break-after:avoid;page-break-after:avoid}.break{break-after:page;page-break-after:always}td{vertical-align:top;border-bottom:1px solid;padding:.4em}table{border-collapse:collapse;width:100%}a{overflow-wrap:anywhere}`

type epubBook struct {
	language             string
	manifest, spine, nav strings.Builder
	size                 int
}

func (req exportRequest) epub() ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	// OCF requires the first file to be uncompressed with no extra fields.
	if err := putEntry(z, "mimetype", media["epub"], zip.Store); err != nil {
		return nil, err
	}
	book := epubBook{language: req.Language}
	for i, c := range req.Chapters {
		title := c.Title
		if title == "" {
			title = req.Title
		}
		if title == "" {
			title = fmt.Sprintf("%d", i+1)
		}
		if err := book.add(z, c, title, i+1); err != nil {
			return nil, err
		}
	}
	title := req.Title
	if title == "" {
		title = "Manuscript"
	}
	files := []struct{ name, text string }{
		{"META-INF/container.xml", epubContainer},
		{"EPUB/style.css", epubStyle},
		{"EPUB/nav.xhtml", book.page(title, `<nav epub:type="toc"><h1>`+xmlEscape(title)+`</h1><ol>`+book.nav.String()+"</ol></nav>")},
		{"EPUB/book.opf", book.packageXML(title, req.source())},
	}
	for _, f := range files {
		if err := putEntry(z, f.name, f.text, zip.Deflate); err != nil {
			return nil, err
		}
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func putEntry(z *zip.Writer, name, content string, method uint16) error {
	w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: method})
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, content)
	return err
}

func (b *epubBook) page(title, body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="` + b.language + `" lang="` + b.language + `">
<head><title>` + xmlEscape(title) + `</title><link href="style.css" rel="stylesheet" type="text/css"/></head>
<body dir="auto">` + body + "</body></html>"
}

func (b *epubBook) add(z *zip.Writer, c chapter, title string, n int) error {
	var out reflow
	if err := walkChapter(c, out.write); err != nil {
		return err
	}
	out.group("")
	name := fmt.Sprintf("chapter-%d.xhtml", n)
	page := b.page(title, out.String())
	b.size += len(page)
	if err := checkSize(b.size); err != nil {
		return err
	}
	fmt.Fprintf(&b.manifest, `<item id="c%d" href="%s" media-type="application/xhtml+xml"/>`, n, name)
	fmt.Fprintf(&b.spine, `<itemref idref="c%d"/>`, n)
	fmt.Fprintf(&b.nav, `<li><a href="%s">%s</a></li>`, name, xmlEscape(title))
	return putEntry(z, "EPUB/"+name, page, zip.Deflate)
}

func (b *epubBook) packageXML(title string, source []byte) string {
	id := fmt.Sprintf("urn:sha256:%x", sha256.Sum256(source))
	return `<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="book">
 <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
 <dc:identifier id="book">` + id + `</dc:identifier><dc:title>` + xmlEscape(title) + `</dc:title><dc:language>` + b.language + `</dc:language>
 <meta property="dcterms:modified">` + time.Now().UTC().Format("2006-01-02T15:04:05Z") + `</meta></metadata>
 <manifest><item id="navigation" properties="nav" href="nav.xhtml" media-type="application/xhtml+xml"/>
 <item id="css" href="style.css" media-type="text/css"/>` + b.manifest.String() + `</manifest>
 <spine>` + b.spine.String() + `</spine></package>`
}

type reflow struct {
	strings.Builder
	container string
}

func (r *reflow) group(name string) {
	if name == r.container {
		return
	}
	if r.container != "" {
		r.WriteString("</" + r.container + ">")
	}
	if name != "" {
		r.WriteString("<" + name + ">")
	}
	r.container = name
}

func (r *reflow) write(b block) error {
	r.group(map[string]string{"bullet": "ul", "row": "table"}[b.kind])
	switch b.kind {
	case "chapter":
		r.WriteString("<h1>" + xmlEscape(b.text) + "</h1>")
	case "heading":
		fmt.Fprintf(r, "<h%d>%s</h%d>", b.level, inlineHTML(b.text), b.level)
	case "code":
		r.WriteString("<pre><code>" + xmlEscape(b.text) + "\n</code></pre>")
	case "quote":
		r.WriteString("<blockquote><p>" + inlineHTML(b.text) + "</p></blockquote>")
	case "bullet":
		r.WriteString("<li>" + inlineHTML(b.text) + "</li>")
	case "row":
		r.row(tableCells(b.text))
	case "scene":
		r.WriteString(`<div class="scene" role="separator">` + xmlEscape(b.text) + "</div>")
	case "break":
		r.WriteString(`<div class="break"></div>`)
	default:
		r.WriteString("<p>" + inlineHTML(b.text) + "</p>")
	}
	return checkSize(r.Len())
}
func (r *reflow) row(cells []string) {
	if tableDivider(cells) {
		return
	}
	r.WriteString("<tr>")
	for _, cell := range cells {
		r.WriteString("<td>" + inlineHTML(cell) + "</td>")
	}
	r.WriteString("</tr>")
}

func inlineHTML(source string) string {
	var out strings.Builder
	start := 0
	for _, m := range inline.FindAllStringSubmatchIndex(source, -1) {
		out.WriteString(xmlEscape(source[start:m[0]]))
		token := source[m[0]:m[1]]
		start = m[1]
		if m[2] >= 0 {
			target := linkTarget(source[m[4]:m[5]])
			if target == "" {
				out.WriteString(xmlEscape(token))
				continue
			}
			out.WriteString(`<a href="` + xmlEscape(target) + `">` + xmlEscape(source[m[2]:m[3]]) + "</a>")
			continue
		}
		n := len(token) - len(strings.TrimLeft(token, "*"))
		text := xmlEscape(token[n : len(token)-n])
		if n%2 == 1 {
			text = "<em>" + text + "</em>"
		}
		if n >= 2 {
			text = "<strong>" + text + "</strong>"
		}
		out.WriteString(text)
	}
	out.WriteString(xmlEscape(source[start:]))
	return out.String()
}
