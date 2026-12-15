package formats

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
)

const numbering = `<?xml version="1.0" encoding="UTF-8"?><w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="singleLevel"/><w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="•"/><w:lvlJc w:val="left"/><w:pPr><w:tabs><w:tab w:val="num" w:pos="360"/></w:tabs><w:ind w:left="360" w:hanging="360"/></w:pPr></w:lvl></w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num></w:numbering>`

func linkTarget(raw string) string {
	if strings.ContainsAny(raw, " \t\r\n\\") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil {
		return ""
	}
	switch u.Scheme {
	case "http", "https":
		if u.Hostname() == "" {
			return ""
		}
	case "mailto":
		if !strings.Contains(u.Opaque, "@") || u.RawQuery != "" || strings.Contains(u.Opaque, "%") {
			return ""
		}
	default:
		return ""
	}
	return strings.NewReplacer("(", "%28", ")", "%29").Replace(raw)
}

func attribute(t xml.StartElement, key string) string {
	for _, a := range t.Attr {
		if a.Name.Local == key {
			return a.Value
		}
	}
	return ""
}

// Inspect local parts only. Imported relationships are never dereferenced.
func documentReferences(z *zip.Reader, margins map[string]string) (map[string]string, map[string]bool, error) {
	links := map[string]string{}
	bullets := map[string]bool{}
	for _, part := range []string{"word/_rels/document.xml.rels", "word/numbering.xml"} {
		var file *zip.File
		for _, f := range z.File {
			if f.Name == part {
				file = f
				break
			}
		}
		if file == nil {
			continue
		}
		if file.UncompressedSize64 > maxUpload {
			return nil, nil, fmt.Errorf("oversized DOCX part %s", part)
		}
		r, err := file.Open()
		if err != nil {
			return nil, nil, err
		}
		defer r.Close()
		dec := xml.NewDecoder(io.LimitReader(r, maxUpload))
		abstract := map[string]bool{}
		var id, num string
		for {
			tok, err := dec.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, nil, err
			}
			t, ok := tok.(xml.StartElement)
			if !ok {
				continue
			}
			switch t.Name.Local {
			case "Relationship":
				kind := path.Base(attribute(t, "Type"))
				if (kind == "header" || kind == "footer") && attribute(t, "TargetMode") != "External" {
					target := attribute(t, "Target")
					if !path.IsAbs(target) {
						target = path.Join("/word", target)
					}
					if path.Dir(target) == "/word" && strings.HasSuffix(target, ".xml") {
						margins[kind+"Reference:"+attribute(t, "Id")] = strings.TrimPrefix(target, "/")
					}
				}
				if strings.HasSuffix(attribute(t, "Type"), "/hyperlink") && attribute(t, "TargetMode") == "External" {
					links[attribute(t, "Id")] = linkTarget(attribute(t, "Target"))
				}
			case "abstractNum":
				id = attribute(t, "abstractNumId")
			case "numFmt":
				if _, seen := abstract[id]; !seen {
					abstract[id] = attribute(t, "val") == "bullet"
				}
			case "num":
				num = attribute(t, "numId")
			case "abstractNumId":
				bullets[num] = abstract[attribute(t, "val")]
			}
		}
	}
	return links, bullets, nil
}

type wordDocument struct {
	rels  strings.Builder
	count int
}

var inline = regexp.MustCompile(`\[([^\[\]\n]+)\]\(([^()\s]+)\)|\*\*\*[^*]+\*\*\*|\*\*[^*]+\*\*|\*[^*]+\*`)

func wordRuns(line string) string { return new(wordDocument).runs(line) }
func (d *wordDocument) runs(line string) string {
	var runs strings.Builder
	write := func(text, properties string) {
		if text == "" {
			return
		}
		runs.WriteString("<w:r>")
		if properties != "" {
			runs.WriteString("<w:rPr>" + properties + "</w:rPr>")
		}
		for i, chunk := range strings.Split(text, "\t") {
			if i > 0 {
				runs.WriteString("<w:tab/>")
			}
			if chunk != "" {
				runs.WriteString(`<w:t xml:space="preserve">` + xmlEscape(chunk) + "</w:t>")
			}
		}
		runs.WriteString("</w:r>")
	}
	start := 0
	for _, m := range inline.FindAllStringSubmatchIndex(line, -1) {
		write(line[start:m[0]], "")
		token := line[m[0]:m[1]]
		start = m[1]
		if m[2] >= 0 {
			target := linkTarget(line[m[4]:m[5]])
			if target == "" {
				write(token, "")
				continue
			}
			d.count++
			id := fmt.Sprintf("link%d", d.count)
			d.rels.WriteString(`<Relationship Id="` + id + `" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="` + xmlEscape(target) + `" TargetMode="External"/>`)
			runs.WriteString(`<w:hyperlink r:id="` + id + `">`)
			write(line[m[2]:m[3]], `<w:color w:val="136875"/><w:u w:val="single"/>`)
			runs.WriteString("</w:hyperlink>")
			continue
		}
		n := len(token) - len(strings.TrimLeft(token, "*"))
		props := ""
		if n >= 2 {
			props += "<w:b/>"
		}
		if n%2 == 1 {
			props += "<w:i/>"
		}
		write(token[n:len(token)-n], props)
	}
	write(line[start:], "")
	return runs.String()
}
