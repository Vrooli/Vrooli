package library

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/bep/imagemeta"
)

const (
	iptcNamespace     = "IPTC-IIM"
	dcNamespace       = "http://purl.org/dc/elements/1.1/"
	photoshopNS       = "http://ns.adobe.com/photoshop/1.0/"
	rdfNamespace      = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	xmlNamespace      = "http://www.w3.org/XML/1998/namespace"
	maxXMPPacketBytes = 1 << 20
)

type descriptivePhotoMetadata struct {
	SchemaVersion int                                        `json:"schema_version"`
	Fields        map[string][]descriptivePhotoMetadataValue `json:"fields"`
}

type descriptivePhotoMetadataValue struct {
	Value     string `json:"value"`
	Source    string `json:"source"`
	Tag       string `json:"tag"`
	Namespace string `json:"namespace,omitempty"`
	Language  string `json:"language,omitempty"`
}

type xmpPacket struct {
	XMLName      xml.Name
	RDF          xmpRDF           `xml:"RDF"`
	Descriptions []xmpDescription `xml:"Description"`
}

type xmpRDF struct {
	Descriptions []xmpDescription `xml:"Description"`
}

type xmpDescription struct {
	Attrs      []xml.Attr    `xml:",any,attr"`
	Properties []xmpProperty `xml:",any"`
}

type xmpProperty struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Text    string     `xml:",chardata"`
	Alt     *xmpList   `xml:"Alt"`
	Bag     *xmpList   `xml:"Bag"`
	Seq     *xmpList   `xml:"Seq"`
}

type xmpList struct {
	Items []xmpListItem `xml:"li"`
}

type xmpListItem struct {
	Attrs []xml.Attr `xml:",any,attr"`
	Text  string     `xml:",chardata"`
}

func extractDescriptivePhotoMetadata(data []byte, format string) descriptivePhotoMetadata {
	result := descriptivePhotoMetadata{SchemaVersion: 1, Fields: make(map[string][]descriptivePhotoMetadataValue)}
	imageFormat, ok := imagemetaFormat(format)
	if !ok {
		return result
	}
	_, err := imagemeta.Decode(imagemeta.Options{
		R:               bytes.NewReader(data),
		ImageFormat:     imageFormat,
		Sources:         imagemeta.IPTC | imagemeta.XMP,
		LimitNumTags:    256,
		LimitTagSize:    2048,
		ShouldHandleTag: allowedDescriptiveMetadataTag,
		HandleTag:       func(tag imagemeta.TagInfo) error { addDescriptiveMetadataTag(&result, tag); return nil },
		HandleXMP:       func(reader io.Reader) error { return decodeAllowlistedXMP(&result, reader) },
	})
	if err != nil {
		// Descriptive metadata is optional. A malformed packet must not block an
		// otherwise valid photo import or replace its structural orientation.
		return descriptivePhotoMetadata{SchemaVersion: 1, Fields: make(map[string][]descriptivePhotoMetadataValue)}
	}
	return result
}

func imagemetaFormat(format string) (imagemeta.ImageFormat, bool) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "jpeg":
		return imagemeta.JPEG, true
	case "tiff":
		return imagemeta.TIFF, true
	case "png":
		return imagemeta.PNG, true
	case "webp":
		return imagemeta.WebP, true
	case "heic":
		return imagemeta.HEIF, true
	case "avif":
		return imagemeta.AVIF, true
	case "gif":
		return imagemeta.GIF, true
	default:
		return imagemeta.ImageFormatAuto, false
	}
}

func decodeAllowlistedXMP(result *descriptivePhotoMetadata, reader io.Reader) error {
	packetBytes, err := io.ReadAll(io.LimitReader(reader, maxXMPPacketBytes+1))
	if err != nil {
		return err
	}
	if len(packetBytes) > maxXMPPacketBytes {
		return fmt.Errorf("XMP packet exceeds the %d-byte metadata limit", maxXMPPacketBytes)
	}
	var packet xmpPacket
	if err := xml.Unmarshal(packetBytes, &packet); err != nil {
		return err
	}
	descriptions := packet.RDF.Descriptions
	if packet.XMLName.Local == "RDF" {
		descriptions = packet.Descriptions
	}
	for _, description := range descriptions {
		for _, attr := range description.Attrs {
			appendXMP(result, attr.Name, attr.Value, "")
		}
		for _, property := range description.Properties {
			property.appendTo(result)
		}
	}
	return nil
}

// Reader callbacks and raw XMP packets use the same qualified field names.
var iptcFields = map[string]string{"ObjectName": "title", "Caption-Abstract": "description", "Headline": "headline", "Keywords": "keywords"}
var xmpFields = map[string]map[string]string{
	dcNamespace: {"title": "title", "description": "description", "subject": "keywords"},
	photoshopNS: {"headline": "headline"},
}

func descriptiveField(t imagemeta.TagInfo) (field, source string) {
	switch t.Source {
	case imagemeta.IPTC:
		switch t.Namespace {
		case "", iptcNamespace, "IPTCApplication":
			return iptcFields[t.Tag], "iptc_iim"
		}
	case imagemeta.XMP:
		return xmpFields[t.Namespace][strings.ToLower(t.Tag)], "xmp"
	}
	return "", ""
}

func allowedDescriptiveMetadataTag(t imagemeta.TagInfo) bool {
	field, _ := descriptiveField(t)
	return field != ""
}

func addDescriptiveMetadataTag(result *descriptivePhotoMetadata, tag imagemeta.TagInfo) {
	field, source := descriptiveField(tag)
	if field == "" {
		return
	}
	var values []string
	switch v := tag.Value.(type) {
	case []string:
		values = v
	case string:
		values = []string{v}
	}
	for _, value := range values {
		appendDescriptiveMetadataValue(result, field, descriptivePhotoMetadataValue{Value: value, Source: source, Tag: tag.Tag, Namespace: tag.Namespace})
	}
}

func (prop xmpProperty) appendTo(result *descriptivePhotoMetadata) {
	for _, list := range []*xmpList{prop.Alt, prop.Bag, prop.Seq} {
		if list == nil {
			continue
		}
		for _, item := range list.Items {
			appendXMP(result, prop.XMLName, item.Text, xmlAttribute(item.Attrs, xmlNamespace, "lang"))
		}
		return
	}
	value := strings.TrimSpace(prop.Text)
	if value == "" {
		value = xmlAttribute(prop.Attrs, rdfNamespace, "resource")
	}
	appendXMP(result, prop.XMLName, value, "")
}

func xmlAttribute(attrs []xml.Attr, namespace, local string) string {
	for _, a := range attrs {
		if a.Name.Space == namespace && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func appendXMP(result *descriptivePhotoMetadata, name xml.Name, value, language string) {
	field := xmpFields[name.Space][strings.ToLower(name.Local)]
	if field != "" {
		appendDescriptiveMetadataValue(result, field, descriptivePhotoMetadataValue{
			Value: value, Source: "xmp", Tag: name.Local, Namespace: name.Space, Language: language,
		})
	}
}

func appendDescriptiveMetadataValue(result *descriptivePhotoMetadata, field string, value descriptivePhotoMetadataValue) {
	value.Value = strings.TrimSpace(value.Value)
	if value.Value == "" || !utf8.ValidString(value.Value) || len(value.Value) > 512 || len(result.Fields[field]) >= 32 {
		return
	}
	result.Fields[field], _ = appendDistinct(result.Fields[field], value)
}
