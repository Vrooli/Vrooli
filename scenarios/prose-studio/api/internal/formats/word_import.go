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

func wordPart(f *zip.File, reader bool, links map[string]string, bullets map[string]bool, ref func(xml.StartElement)) (string, error) {
	r, e := f.Open()
	if e != nil {
		return "", e
	}
	defer r.Close()
	dec := xml.NewDecoder(io.LimitReader(r, maxUpload))
	var body, cell strings.Builder
	b := &body
	var row []string
	depth := 0
	inText, inRun := false, false
	var emphasis, target, prefix string
	paragraphStart := 0
	flushPrefix := func() { b.WriteString(prefix); prefix = "" }
	for {
		tok, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", fmt.Errorf("invalid DOCX document XML: %w", e)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "p":
				paragraphStart = b.Len()
				prefix = ""
			case "pPrChange", "rPrChange", "sectPrChange", "del", "moveFrom":
				// Revision history can reference a previous section's contact
				// details. Only review the current document.
				if err := dec.Skip(); err != nil {
					return "", err
				}
			case "headerReference", "footerReference":
				if ref != nil {
					ref(t)
				}
			case "tbl":
				depth++
			case "tc":
				if depth == 1 {
					cell.Reset()
					b = &cell
				}
			case "hyperlink":
				flushPrefix()
				if !reader {
					target = links[attribute(t, "id")]
					if target != "" {
						b.WriteString("[")
					}
				}
			case "numId":
				if bullets[attribute(t, "val")] {
					prefix += "• "
				}
			case "pStyle":
				for _, attr := range t.Attr {
					if !reader && attr.Name.Local == "val" && attr.Value == "Heading1" {
						prefix += "# "
					}
				}
			case "pageBreakBefore":
				if !reader && depth == 0 {
					switch attribute(t, "val") {
					case "0", "false", "off":
					default:
						b.WriteString(pageBreak + "\n")
					}
				}
			case "r":
				flushPrefix()
				inRun = true
				emphasis = ""
			case "b", "i":
				if !reader && inRun {
					enabled := true
					for _, attr := range t.Attr {
						if attr.Name.Local == "val" && (attr.Value == "false" || attr.Value == "0" || attr.Value == "off") {
							enabled = false
						}
					}
					if enabled {
						if t.Name.Local == "b" && len(emphasis) < 2 {
							emphasis += "**"
						}
						if t.Name.Local == "i" && len(emphasis)%2 == 0 {
							emphasis += "*"
						}
					}
				}
			case "tab":
				b.WriteByte('\t')
			case "br", "cr":
				if t.Name.Local == "br" && attribute(t, "type") == "page" && depth == 0 {
					if b.Len() > paragraphStart && !strings.HasSuffix(b.String(), "\n") {
						b.WriteByte('\n')
					}
					if !reader {
						b.WriteString(pageBreak + "\n")
					}
				} else {
					b.WriteByte('\n')
				}
			case "t":
				flushPrefix()
				inText = true
				b.WriteString(emphasis)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "tbl":
				depth--
			case "tc":
				if depth == 1 {
					b = &body
					row = append(row, strings.ReplaceAll(strings.TrimSpace(cell.String()), "\n", " "))
				}
			case "tr":
				if depth == 1 && len(row) > 0 {
					if reader || len(row) < 2 || len(row) > 16 {
						body.WriteString(strings.Join(row, "\t") + "\n")
					} else {
						for i, v := range row {
							row[i] = cellEncode.Replace(v)
						}
						body.WriteString("| " + strings.Join(row, " | ") + " |\n")
					}
					row = nil
				}
			case "hyperlink":
				if target != "" {
					b.WriteString("](" + target + ")")
					target = ""
				}
			case "r":
				inRun = false
				emphasis = ""
			case "t":
				b.WriteString(emphasis)
				inText = false
			case "p":
				flushPrefix()
				if b.Len() == paragraphStart || !strings.HasSuffix(b.String(), "\n") {
					b.WriteString("\n")
				}
			}
		case xml.CharData:
			if inText {
				b.Write([]byte(t))
			}
		}
	}
	return strings.TrimSpace(body.String()), nil
}
