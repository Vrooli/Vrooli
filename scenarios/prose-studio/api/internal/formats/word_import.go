package formats

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

func docxText(data []byte, reader bool) (string, error) {
	var doc importedDocument
	err := importWord(data, reader, &doc)
	return doc.Text, err
}

// Resolve only referenced local parts. Older edits can leave unrelated,
// potentially private header files in a Word archive.
func importWord(data []byte, reader bool, doc *importedDocument) error {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("invalid DOCX archive: %w", err)
	}
	parts := map[string]*zip.File{}
	for _, f := range z.File {
		parts[f.Name] = f
	}
	refs := map[string]string{}
	links, bullets, err := documentReferences(z, refs)
	if err != nil {
		return err
	}
	remaining := uint64(maxUpload)
	read := func(name string, plain bool, ref func(xml.StartElement)) (string, error) {
		f := parts[name]
		if f == nil || f.UncompressedSize64 > remaining {
			return "", fmt.Errorf("missing or oversized DOCX part %s", name)
		}
		remaining -= f.UncompressedSize64
		return wordPart(f, plain, links, bullets, ref)
	}
	var order []string
	seen := map[string]bool{}
	doc.Text, err = read("word/document.xml", reader, func(t xml.StartElement) {
		key := t.Name.Local + ":" + attribute(t, "id")
		if part := refs[key]; part != "" && !seen[part] {
			order = append(order, key)
			seen[part] = true
		}
	})
	if err != nil {
		return err
	}
	return readMargins(doc, order, refs, read)
}

type partReader func(name string, plain bool, ref func(xml.StartElement)) (string, error)

func readMargins(doc *importedDocument, order []string, refs map[string]string, read partReader) error {
	var headers, footers []string
	for _, key := range order {
		text, err := read(refs[key], true, nil)
		if err != nil {
			return err
		}
		if text == "" {
			continue
		}
		if strings.HasPrefix(key, "headerReference:") {
			headers = append(headers, text)
		} else {
			footers = append(footers, text)
		}
	}
	doc.Header = strings.Join(headers, "\n")
	doc.Footer = strings.Join(footers, "\n")
	return nil
}

// A part keeps its own paragraph and run state. Only the outermost table
// collects rows. Nested cell text belongs to the enclosing cell.
type wordParser struct {
	reader                   bool
	links                    map[string]string
	bullets                  map[string]bool
	ref                      func(xml.StartElement)
	body, cell               strings.Builder
	row                      []string
	depth                    int
	out                      *strings.Builder
	inText, inRun            bool
	emphasis, target, prefix string
	paragraphStart           int
}

func wordPart(f *zip.File, reader bool, links map[string]string, bullets map[string]bool, ref func(xml.StartElement)) (string, error) {
	r, err := f.Open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	dec := xml.NewDecoder(io.LimitReader(r, maxUpload))
	p := wordParser{reader: reader, links: links, bullets: bullets, ref: ref}
	p.out = &p.body
	for {
		token, err := dec.Token()
		if err == io.EOF {
			return strings.TrimSpace(p.body.String()), nil
		}
		if err != nil {
			return "", fmt.Errorf("invalid DOCX document XML: %w", err)
		}
		switch t := token.(type) {
		case xml.StartElement:
			if err := p.start(dec, t); err != nil {
				return "", err
			}
		case xml.EndElement:
			p.end(t.Name.Local)
		case xml.CharData:
			if p.inText {
				p.out.Write(t)
			}
		}
	}
}

func (p *wordParser) start(dec *xml.Decoder, t xml.StartElement) error {
	switch t.Name.Local {
	case "pPrChange", "rPrChange", "sectPrChange", "del", "moveFrom":
		// Skip entire historical subtrees, including references to old contact details.
		return dec.Skip()
	case "headerReference", "footerReference":
		if p.ref != nil {
			p.ref(t)
		}
	case "tbl":
		p.depth++
	case "tc":
		if p.depth == 1 {
			p.cell.Reset()
			p.out = &p.cell
		}
	case "pStyle":
		p.heading(t)
	case "p", "pageBreakBefore", "numId":
		p.paragraph(t)
	default:
		p.inline(t)
	}
	return nil
}

func (p *wordParser) paragraph(t xml.StartElement) {
	switch t.Name.Local {
	case "p":
		p.paragraphStart = p.out.Len()
		p.prefix = ""
	case "numId":
		if p.bullets[attribute(t, "val")] {
			p.prefix += "• "
		}
	case "pageBreakBefore":
		if !p.reader && p.depth == 0 && wordEnabled(attribute(t, "val")) {
			p.out.WriteString(pageBreak + "\n")
		}
	}
}

func wordEnabled(value string) bool {
	return value != "0" && value != "false" && value != "off"
}

func (p *wordParser) flushPrefix() {
	p.out.WriteString(p.prefix)
	p.prefix = ""
}

func (p *wordParser) inline(t xml.StartElement) {
	switch t.Name.Local {
	case "hyperlink":
		p.flushPrefix()
		if !p.reader {
			p.target = p.links[attribute(t, "id")]
			if p.target != "" {
				p.out.WriteByte('[')
			}
		}
	case "r":
		p.flushPrefix()
		p.inRun = true
		p.emphasis = ""
	case "b", "i":
		p.style(t)
	case "tab":
		p.out.WriteByte('\t')
	case "br", "cr":
		p.lineBreak(t)
	case "t":
		p.flushPrefix()
		p.inText = true
		p.out.WriteString(p.emphasis)
	}
}

func (p *wordParser) style(t xml.StartElement) {
	if p.reader || !p.inRun {
		return
	}
	for _, a := range t.Attr {
		if a.Name.Local == "val" && !wordEnabled(a.Value) {
			return
		}
	}
	if t.Name.Local == "b" && len(p.emphasis) < 2 {
		p.emphasis += "**"
	}
	if t.Name.Local == "i" && len(p.emphasis)%2 == 0 {
		p.emphasis += "*"
	}
}

func (p *wordParser) lineBreak(t xml.StartElement) {
	if t.Name.Local != "br" || attribute(t, "type") != "page" || p.depth != 0 {
		p.out.WriteByte('\n')
		return
	}
	if p.out.Len() > p.paragraphStart && !strings.HasSuffix(p.out.String(), "\n") {
		p.out.WriteByte('\n')
	}
	if !p.reader {
		p.out.WriteString(pageBreak + "\n")
	}
}

func (p *wordParser) end(name string) {
	switch name {
	case "tbl", "tc", "tr":
		p.endTable(name)
	case "hyperlink":
		if p.target != "" {
			p.out.WriteString("](" + p.target + ")")
			p.target = ""
		}
	case "r":
		p.inRun = false
		p.emphasis = ""
	case "t":
		p.out.WriteString(p.emphasis)
		p.inText = false
	case "p":
		p.flushPrefix()
		if p.out.Len() == p.paragraphStart || !strings.HasSuffix(p.out.String(), "\n") {
			p.out.WriteByte('\n')
		}
	}
}

func (p *wordParser) endTable(name string) {
	if name == "tbl" {
		p.depth--
		return
	}
	if p.depth != 1 {
		return
	}
	if name == "tc" {
		p.out = &p.body
		p.row = append(p.row, strings.ReplaceAll(strings.TrimSpace(p.cell.String()), "\n", " "))
		return
	}
	if len(p.row) == 0 {
		return
	}
	if p.reader || len(p.row) < 2 || len(p.row) > 16 {
		p.body.WriteString(strings.Join(p.row, "\t") + "\n")
	} else {
		for i, v := range p.row {
			p.row[i] = cellEncode.Replace(v)
		}
		p.body.WriteString("| " + strings.Join(p.row, " | ") + " |\n")
	}
	p.row = nil
}

func (p *wordParser) heading(t xml.StartElement) {
	for _, a := range t.Attr {
		if !p.reader && a.Name.Local == "val" && a.Value == "Heading1" {
			p.prefix += "# "
		}
	}
}
