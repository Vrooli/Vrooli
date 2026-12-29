package formats

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
)

const pageBreak = "[[page-break]]"

func makeDOCX(text, style, title string) ([]byte, error) {
	var body strings.Builder
	var doc wordDocument
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		if body.Len() > maxUpload {
			return nil, fmt.Errorf("formatted document exceeds 20 MB")
		}
		line := lines[i]
		if line == pageBreak {
			body.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="20" w:lineRule="exact"/></w:pPr><w:r><w:br w:type="page"/></w:r></w:p>`)
			continue
		}
		if cells := tableCells(line); cells != nil {
			i += doc.writeTable(&body, lines[i:], cells) - 1
			continue
		}
		doc.writeParagraph(&body, line, style == "resume" && i == 0)
	}
	if body.Len() > maxUpload {
		return nil, fmt.Errorf("formatted document exceeds 20 MB")
	}
	return archiveDOCX(doc.files(body.String(), classicLayout))
}

type wordLayout struct {
	styles, footerReference, footerType, margins string
}

const classicStyles = `<?xml version="1.0" encoding="UTF-8"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:rPr><w:rFonts w:ascii="Aptos" w:hAnsi="Aptos"/><w:sz w:val="20"/><w:color w:val="263746"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:pPr><w:spacing w:after="120"/></w:pPr><w:rPr><w:b/><w:sz w:val="40"/><w:color w:val="17334A"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Heading1"><w:name w:val="heading 1"/><w:pPr><w:keepNext/><w:spacing w:before="180" w:after="80"/></w:pPr><w:rPr><w:b/><w:sz w:val="28"/><w:color w:val="167D87"/></w:rPr></w:style></w:styles>`

var classicLayout = wordLayout{
	styles:  classicStyles,
	margins: `<w:pgMar w:top="1080" w:right="1080" w:bottom="1080" w:left="1080"/>`,
}

func (doc *wordDocument) files(body string, layout wordLayout) map[string]string {
	return map[string]string{
		"word/numbering.xml":           numbering,
		"[Content_Types].xml":          `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/><Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>` + layout.footerType + `</Types>`,
		"_rels/.rels":                  `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":            `<?xml version="1.0" encoding="UTF-8"?><w:document xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships" xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body + `<w:sectPr>` + layout.footerReference + `<w:pgSz w:w="12240" w:h="15840"/>` + layout.margins + `</w:sectPr></w:body></w:document>`,
		"word/styles.xml":              layout.styles,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>` + doc.rels.String() + `</Relationships>`,
	}
}

func archiveDOCX(files map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, e := zw.Create(name)
		if e != nil {
			return nil, e
		}
		if _, e = io.WriteString(w, content); e != nil {
			return nil, e
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (d *wordDocument) writeParagraph(body *strings.Builder, line string, resumeTitle bool) {
	pStyle := "<w:pPr><w:spacing w:after=\"100\"/></w:pPr>"
	if strings.HasPrefix(line, "• ") {
		pStyle = `<w:pPr><w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr></w:pPr>`
		line = strings.TrimPrefix(line, "• ")
	} else if resumeTitle && !strings.HasPrefix(line, "# ") {
		pStyle = `<w:pPr><w:pStyle w:val="Title"/><w:keepNext/></w:pPr>`
	} else if strings.HasPrefix(strings.TrimSpace(line), "# ") {
		pStyle = "<w:pPr><w:pStyle w:val=\"Heading1\"/></w:pPr>"
		line = strings.TrimSpace(line)[2:]
	}
	body.WriteString("<w:p>" + pStyle + d.runs(line) + "</w:p>")
}
