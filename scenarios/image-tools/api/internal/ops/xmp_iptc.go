package ops

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

type xmpValue struct {
	text string
	lang string
}

func stripXMP(payload []byte) ([]byte, error) {
	const sig = "http://ns.adobe.com/xap/1.0/\x00"
	raw := payload[len(sig):]
	type prop struct {
		name, ns string
		values   []xmpValue
	}
	props := []prop{{"creator", dcNS, nil}, {"rights", dcNS, nil}, {"UsageTerms", xmpRightsNS, nil}, {"Credit", photoshopNS, nil}}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	active := -1
	depth := 0
	propertyDepth := -1
	listDepth := -1
	containerSeen := false
	propertyLang := ""
	var simpleText strings.Builder
	var listText strings.Builder
	listLang := ""
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: malformed XMP XML: %v", errMalformedJPEGMetadata, err)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			depth++
			if active < 0 {
				for i, p := range props {
					if v.Name.Space == p.ns && v.Name.Local == p.name {
						active = i
						propertyDepth = depth
						containerSeen = false
						propertyLang = xmlLang(v.Attr)
						simpleText.Reset()
						break
					}
				}
			} else if v.Name.Space == rdfNS && (v.Name.Local == "Alt" || v.Name.Local == "Seq") {
				containerSeen = true
			} else if v.Name.Space == rdfNS && v.Name.Local == "li" && containerSeen {
				listDepth = depth
				listLang = xmlLang(v.Attr)
				listText.Reset()
			}
		case xml.CharData:
			if active >= 0 {
				if listDepth >= 0 {
					listText.Write([]byte(v))
				} else if !containerSeen {
					simpleText.Write([]byte(v))
				}
			}
		case xml.EndElement:
			if active >= 0 && listDepth == depth && v.Name.Space == rdfNS && v.Name.Local == "li" {
				value := strings.TrimSpace(listText.String())
				if value != "" {
					props[active].values = append(props[active].values, xmpValue{text: value, lang: listLang})
				}
				listDepth = -1
				listLang = ""
				listText.Reset()
			}
			if active >= 0 && propertyDepth == depth && v.Name.Space == props[active].ns && v.Name.Local == props[active].name {
				if !containerSeen {
					value := strings.TrimSpace(simpleText.String())
					if value != "" {
						props[active].values = append(props[active].values, xmpValue{text: value, lang: propertyLang})
					}
				}
				active = -1
				propertyDepth = -1
				propertyLang = ""
				containerSeen = false
				simpleText.Reset()
			}
			depth--
		}
	}
	var b bytes.Buffer
	b.WriteString("http://ns.adobe.com/xap/1.0/\x00<x:xmpmeta xmlns:x=\"adobe:ns:meta/\" xmlns:rdf=\"http://www.w3.org/1999/02/22-rdf-syntax-ns#\" xmlns:dc=\"" + dcNS + "\" xmlns:xmpRights=\"" + xmpRightsNS + "\" xmlns:photoshop=\"" + photoshopNS + "\"><rdf:RDF><rdf:Description>")
	for _, p := range props {
		if len(p.values) == 0 {
			continue
		}
		prefix := map[string]string{dcNS: "dc", xmpRightsNS: "xmpRights", photoshopNS: "photoshop"}[p.ns]
		if p.name == "creator" || p.name == "rights" || p.name == "UsageTerms" {
			container := "Seq"
			values := p.values
			if p.name != "creator" {
				container = "Alt"
				values = normalizedAltValues(values)
			}
			b.WriteString("<" + prefix + ":" + p.name + "><rdf:" + container + ">")
			for _, value := range values {
				b.WriteString("<rdf:li")
				if value.lang != "" {
					b.WriteString(" xml:lang=\"")
					_ = xml.EscapeText(&b, []byte(value.lang))
					b.WriteString("\"")
				}
				b.WriteString(">")
				_ = xml.EscapeText(&b, []byte(value.text))
				b.WriteString("</rdf:li>")
			}
			b.WriteString("</rdf:" + container + "></" + prefix + ":" + p.name + ">")
			continue
		}
		for _, value := range p.values {
			b.WriteString("<" + prefix + ":" + p.name + ">")
			_ = xml.EscapeText(&b, []byte(value.text))
			b.WriteString("</" + prefix + ":" + p.name + ">")
		}
	}
	b.WriteString("</rdf:Description></rdf:RDF></x:xmpmeta>")
	if len(props[0].values)+len(props[1].values)+len(props[2].values)+len(props[3].values) == 0 {
		return nil, nil
	}
	return b.Bytes(), nil
}

func xmlLang(attrs []xml.Attr) string {
	for _, attr := range attrs {
		if attr.Name.Space == xmlNS && attr.Name.Local == "lang" {
			return strings.TrimSpace(attr.Value)
		}
	}
	return ""
}

// normalizedAltValues preserves the first value for each language and emits
// x-default first as required by XMP. Untagged values use x-default only when
// no explicit default is present; duplicate language alternatives are dropped.
// If several untagged values have to be reduced to an Alt, the first is kept
// because no language distinction can be recovered from the input.
func normalizedAltValues(values []xmpValue) []xmpValue {
	var out []xmpValue
	var untagged []xmpValue
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		lang := strings.TrimSpace(value.lang)
		if lang == "" {
			untagged = append(untagged, value)
			continue
		}
		key := strings.ToLower(lang)
		if seen[key] {
			continue
		}
		seen[key] = true
		if key == "x-default" {
			lang = "x-default"
		}
		out = append(out, xmpValue{text: value.text, lang: lang})
	}
	if !seen["x-default"] && len(untagged) > 0 {
		out = append(out, xmpValue{text: untagged[0].text, lang: "x-default"})
	}
	for i, value := range out {
		if strings.EqualFold(value.lang, "x-default") {
			copy(out[1:i+1], out[0:i])
			out[0] = value
			break
		}
	}
	return out
}

func stripPhotoshopIPTC(payload []byte) ([]byte, error) {
	const header = "Photoshop 3.0\x00"
	data := payload[len(header):]
	var retained []byte
	for pos := 0; pos < len(data); {
		if pos+7 > len(data) || string(data[pos:pos+4]) != "8BIM" {
			return nil, fmt.Errorf("%w: malformed Photoshop resource header", errMalformedJPEGMetadata)
		}
		id := binary.BigEndian.Uint16(data[pos+4:])
		pos += 6
		nameLen := int(data[pos])
		pos++
		if pos+nameLen > len(data) {
			return nil, fmt.Errorf("%w: truncated Photoshop resource name", errMalformedJPEGMetadata)
		}
		pos += nameLen
		if (1+nameLen)%2 != 0 {
			if pos >= len(data) {
				return nil, fmt.Errorf("%w: missing Photoshop name padding", errMalformedJPEGMetadata)
			}
			pos++
		}
		if pos+4 > len(data) {
			return nil, fmt.Errorf("%w: missing Photoshop resource size", errMalformedJPEGMetadata)
		}
		n := uint64(binary.BigEndian.Uint32(data[pos:]))
		pos += 4
		if n > uint64(len(data)-pos) {
			return nil, fmt.Errorf("%w: truncated Photoshop resource", errMalformedJPEGMetadata)
		}
		body := data[pos : pos+int(n)]
		pos += int(n)
		if n%2 != 0 {
			if pos >= len(data) {
				return nil, fmt.Errorf("%w: missing Photoshop data padding", errMalformedJPEGMetadata)
			}
			pos++
		}
		if id != 0x0404 {
			continue
		}
		kept, err := filterIPTCIIM(body)
		if err != nil {
			return nil, err
		}
		if len(kept) > 0 {
			retained = append(retained, []byte("8BIM")...)
			retained = append(retained, 0x04, 0x04, 0, 0)
			retained = append(retained, 0, 0, 0, 0)
			binary.BigEndian.PutUint32(retained[len(retained)-4:], uint32(len(kept)))
			retained = append(retained, kept...)
			if len(kept)%2 != 0 {
				retained = append(retained, 0)
			}
		}
	}
	if len(retained) == 0 {
		return nil, nil
	}
	return append([]byte(header), retained...), nil
}

func filterIPTCIIM(data []byte) ([]byte, error) {
	var out []byte
	for pos := 0; pos < len(data); {
		start := pos
		if pos+5 > len(data) || data[pos] != 0x1c {
			return nil, fmt.Errorf("%w: malformed IPTC IIM dataset", errMalformedJPEGMetadata)
		}
		record, dataset := data[pos+1], data[pos+2]
		pos += 3
		length := int(binary.BigEndian.Uint16(data[pos:]))
		pos += 2
		if length&0x8000 != 0 {
			n := length & 0x7fff
			if n == 0 || n > 4 || pos+n > len(data) {
				return nil, fmt.Errorf("%w: invalid IPTC extended length", errMalformedJPEGMetadata)
			}
			length = 0
			for _, b := range data[pos : pos+n] {
				length = length<<8 | int(b)
			}
			pos += n
		}
		if length > len(data)-pos {
			return nil, fmt.Errorf("%w: truncated IPTC value", errMalformedJPEGMetadata)
		}
		pos += length
		if record == 2 && (dataset == 80 || dataset == 90 || dataset == 116) {
			out = append(out, data[start:pos]...)
		}
	}
	return out, nil
}
