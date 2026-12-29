package formats

import (
	"fmt"
	"strings"
)

// Use the same styles and generated relationships for the editable document
// and the print PDF. No imported package or external template reaches Office.
func (req exportRequest) publicationDOCX() ([]byte, error) {
	var out printLayout
	for i, c := range req.Chapters {
		out.newPage = i > 0
		if err := walkChapter(c, out.write); err != nil {
			return nil, err
		}
		out.endTable()
	}
	if err := checkSize(out.body.Len() + out.doc.rels.Len()); err != nil {
		return nil, err
	}
	out.doc.rels.WriteString(`<Relationship Id="folio" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footer" Target="footer.xml"/>`)
	files := out.doc.files(out.body.String(), wordLayout{
		styles:          printStyles(),
		margins:         `<w:pgMar w:top="1260" w:right="1440" w:bottom="1260" w:left="1440" w:footer="640"/>`,
		footerReference: `<w:footerReference w:type="default" r:id="folio"/>`,
		footerType:      `<Override PartName="/word/footer.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footer+xml"/>`,
	})
	files["word/footer.xml"] = pageNumber
	return archiveDOCX(files)
}

const pageNumber = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:ftr xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:p><w:pPr><w:jc w:val="center"/></w:pPr><w:fldSimple w:instr="PAGE"><w:r><w:rPr><w:color w:val="555555"/><w:sz w:val="18"/></w:rPr><w:t>1</w:t></w:r></w:fldSimple></w:p>
</w:ftr>`

type printLayout struct {
	doc     wordDocument
	body    strings.Builder
	newPage bool
	table   []string
}

func (out *printLayout) endTable() {
	for len(out.table) > 0 {
		n := out.doc.writeTable(&out.body, out.table, tableCells(out.table[0]))
		if n == 0 {
			break
		}
		out.table = out.table[n:]
	}
	out.table = nil
}

func (out *printLayout) write(b block) error {
	if b.kind == "row" {
		out.table = append(out.table, b.text)
		return nil
	}
	out.endTable()
	style, props := b.style()
	if out.newPage {
		props += "<w:pageBreakBefore/>"
		out.newPage = false
	}
	fmt.Fprintf(&out.body, `<w:p><w:pPr><w:pStyle w:val="%s"/>%s</w:pPr>`, style, props)
	switch b.kind {
	case "chapter", "code", "scene":
		writeRun(&out.body, b.text, "")
	case "break":
		out.body.WriteString(`<w:r><w:br w:type="page"/></w:r>`)
	default:
		out.body.WriteString(out.doc.runs(b.text))
	}
	out.body.WriteString("</w:p>")
	return checkSize(out.body.Len() + out.doc.rels.Len())
}

func (b block) style() (string, string) {
	if b.kind == "paragraph" && b.text == "" {
		return "Space", ""
	}
	switch b.kind {
	case "chapter":
		return "Chapter", ""
	case "heading":
		return fmt.Sprintf("Heading%d", b.level), ""
	case "code":
		return "Source", ""
	case "scene":
		return "SceneBreak", ""
	case "quote":
		return "Quote", ""
	case "bullet":
		return "Normal", `<w:numPr><w:ilvl w:val="0"/><w:numId w:val="1"/></w:numPr>`
	default:
		return "Normal", ""
	}
}

func printStyles() string {
	var xml strings.Builder
	xml.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
<w:style w:type="paragraph" w:default="1" w:styleId="Normal">
 <w:name w:val="Normal"/>
 <w:pPr><w:widowControl/><w:spacing w:after="80" w:line="330" w:lineRule="auto"/></w:pPr>
 <w:rPr><w:rFonts w:ascii="Liberation Serif" w:hAnsi="Liberation Serif"/><w:color w:val="202321"/><w:sz w:val="24"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Space">
 <w:name w:val="Paragraph space"/><w:basedOn w:val="Normal"/>
 <w:pPr><w:spacing w:after="0" w:line="110" w:lineRule="exact"/></w:pPr>
</w:style>
<w:style w:type="paragraph" w:styleId="SceneBreak">
 <w:name w:val="Scene break"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/>
 <w:pPr><w:keepNext/><w:spacing w:before="120" w:after="120"/><w:jc w:val="center"/></w:pPr>
 <w:rPr><w:spacing w:val="30"/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Quote">
 <w:name w:val="Quote"/><w:basedOn w:val="Normal"/>
 <w:pPr><w:ind w:left="480" w:right="360"/></w:pPr><w:rPr><w:i/></w:rPr>
</w:style>
<w:style w:type="paragraph" w:styleId="Source">
 <w:name w:val="Source code"/><w:basedOn w:val="Normal"/>
 <w:pPr><w:shd w:fill="F2F4F3"/><w:spacing w:after="0" w:line="270" w:lineRule="auto"/><w:ind w:left="180" w:right="180"/></w:pPr>
 <w:rPr><w:rFonts w:ascii="Liberation Mono" w:hAnsi="Liberation Mono"/><w:sz w:val="19"/></w:rPr>
</w:style>`)
	for i, size := range []int{52, 40, 32, 28, 26, 25, 24} {
		id := fmt.Sprintf("Heading%d", i)
		if i == 0 {
			id = "Chapter"
		}
		fmt.Fprintf(&xml, `<w:style w:type="paragraph" w:styleId="%s">
 <w:name w:val="%s"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/>
 <w:pPr><w:keepNext/><w:keepLines/><w:spacing w:before="%d" w:after="%d" w:line="280" w:lineRule="auto"/><w:outlineLvl w:val="%d"/></w:pPr>
 <w:rPr><w:b/><w:color w:val="153E3B"/><w:sz w:val="%d"/></w:rPr>
</w:style>`, id, id, size*9, size*6, i, size)
	}
	xml.WriteString("</w:styles>")
	return xml.String()
}
