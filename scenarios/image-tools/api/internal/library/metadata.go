package library

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bep/imagemeta"
	exif "github.com/dsoprea/go-exif/v3"
)

const photoMetadataExtractorVersion = "image-tools-library/1"

const (
	iptcNamespace     = "IPTC-IIM"
	dcNamespace       = "http://purl.org/dc/elements/1.1/"
	photoshopNS       = "http://ns.adobe.com/photoshop/1.0/"
	rdfNamespace      = "http://www.w3.org/1999/02/22-rdf-syntax-ns#"
	xmlNamespace      = "http://www.w3.org/XML/1998/namespace"
	maxXMPPacketBytes = 1 << 20
)

// basicPhotoMetadata is deliberately an allowlist. GPS, serial numbers,
// ownership fields, and unknown EXIF tags are never copied into the catalog.
type basicPhotoMetadata struct {
	CaptureTime    string `json:"capture_time,omitempty"`
	CaptureTimeUTC string `json:"capture_time_utc,omitempty"`
	CameraMake     string `json:"camera_make,omitempty"`
	CameraModel    string `json:"camera_model,omitempty"`
	Lens           string `json:"lens,omitempty"`
	Exposure       string `json:"exposure,omitempty"`
	FNumber        string `json:"f_number,omitempty"`
	ISO            string `json:"iso,omitempty"`
	FocalLength    string `json:"focal_length,omitempty"`
}

type extractedPhotoMetadata struct {
	BasicJSON   string
	Orientation int
}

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

type photoMetadataProvenance struct {
	SchemaVersion int                 `json:"schema_version"`
	Policy        string              `json:"policy"`
	Extractor     string              `json:"extractor"`
	Parser        string              `json:"parser,omitempty"`
	Fields        map[string][]string `json:"fields"`
}

func extractPhotoMetadata(data []byte, timezone, policy, format string) extractedPhotoMetadata {
	metadata := basicPhotoMetadata{}
	offset := ""
	orientation := 1
	raw, err := exif.SearchAndExtractExif(data)
	if err == nil {
		tags, _, tagErr := exif.GetFlatExifData(raw, nil)
		if tagErr == nil {
			for _, tag := range tags {
				if tag.ChildIfdPath != "" || strings.Contains(strings.ToLower(tag.IfdPath), "gps") {
					continue
				}
				value := strings.TrimSpace(tag.Formatted)
				if value == "" || len(value) > 256 {
					continue
				}
				if tag.TagName == "Orientation" {
					if parsed, parseErr := strconv.Atoi(value); parseErr == nil && parsed >= 1 && parsed <= 8 {
						orientation = parsed
					}
					continue
				}
				if policy == "none" || policy == "" {
					continue
				}
				switch tag.TagName {
				case "DateTimeOriginal":
					metadata.CaptureTime = value
				case "OffsetTimeOriginal":
					offset = value
				case "Make":
					metadata.CameraMake = value
				case "Model":
					metadata.CameraModel = value
				case "LensModel":
					metadata.Lens = value
				case "ExposureTime":
					metadata.Exposure = value
				case "FNumber":
					metadata.FNumber = value
				case "ISOSpeedRatings", "PhotographicSensitivity":
					metadata.ISO = value
				case "FocalLength":
					metadata.FocalLength = value
				}
			}
		}
	}
	if policy == "none" || policy == "" {
		return extractedPhotoMetadata{BasicJSON: "{}", Orientation: orientation}
	}
	metadata.CaptureTimeUTC = normalizeExifCaptureTime(metadata.CaptureTime, offset, timezone)
	var document map[string]json.RawMessage
	encoded, err := json.Marshal(metadata)
	if err != nil {
		return extractedPhotoMetadata{BasicJSON: "{}", Orientation: orientation}
	}
	if err := json.Unmarshal(encoded, &document); err != nil {
		return extractedPhotoMetadata{BasicJSON: "{}", Orientation: orientation}
	}
	provenance := photoMetadataProvenance{
		SchemaVersion: 1,
		Policy:        policy,
		Extractor:     photoMetadataExtractorVersion,
		Fields:        make(map[string][]string),
	}
	if policy == "descriptive" {
		provenance.Parser = "github.com/bep/imagemeta@v1.2.1"
	}
	for _, field := range []string{"capture_time", "capture_time_utc", "camera_make", "camera_model", "lens", "exposure", "f_number", "iso", "focal_length"} {
		var value string
		if raw, ok := document[field]; ok {
			_ = json.Unmarshal(raw, &value)
		}
		if value != "" {
			provenance.Fields[field] = []string{"exif"}
		}
	}
	if policy == "descriptive" {
		descriptive := extractDescriptivePhotoMetadata(data, format)
		if len(descriptive.Fields) > 0 {
			descriptiveJSON, marshalErr := json.Marshal(descriptive)
			if marshalErr == nil {
				document["descriptive_metadata"] = descriptiveJSON
				for field, values := range descriptive.Fields {
					for _, value := range values {
						provenance.Fields[field] = appendUnique(provenance.Fields[field], value.Source)
					}
				}
			}
		}
	}
	document["metadata_policy"], _ = json.Marshal(policy)
	document["metadata_provenance"], _ = json.Marshal(provenance)
	encoded, err = json.Marshal(document)
	if err != nil {
		return extractedPhotoMetadata{BasicJSON: "{}", Orientation: orientation}
	}
	return extractedPhotoMetadata{BasicJSON: string(encoded), Orientation: orientation}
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

func allowedDescriptiveMetadataTag(tag imagemeta.TagInfo) bool {
	if tag.Source == imagemeta.IPTC {
		if tag.Namespace != "" && tag.Namespace != iptcNamespace && tag.Namespace != "IPTCApplication" {
			return false
		}
		switch tag.Tag {
		case "ObjectName", "Caption-Abstract", "Headline", "Keywords":
			return true
		default:
			return false
		}
	}
	if tag.Source != imagemeta.XMP {
		return false
	}
	if tag.Namespace == dcNamespace {
		switch tag.Tag {
		case "Title", "Description", "Subject":
			return true
		}
	}
	return tag.Namespace == photoshopNS && tag.Tag == "Headline"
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
			appendAllowlistedXMPValue(result, attr.Name.Space, attr.Name.Local, attr.Value, "")
		}
		for _, property := range description.Properties {
			if property.Alt != nil || property.Bag != nil || property.Seq != nil {
				list := property.Alt
				if list == nil {
					list = property.Bag
				}
				if list == nil {
					list = property.Seq
				}
				for _, item := range list.Items {
					language := ""
					for _, attr := range item.Attrs {
						if attr.Name.Space == xmlNamespace && attr.Name.Local == "lang" {
							language = attr.Value
						}
					}
					appendAllowlistedXMPValue(result, property.XMLName.Space, property.XMLName.Local, item.Text, language)
				}
				continue
			}
			value := strings.TrimSpace(property.Text)
			if value == "" {
				for _, attr := range property.Attrs {
					if attr.Name.Space == rdfNamespace && attr.Name.Local == "resource" {
						value = attr.Value
						break
					}
				}
			}
			appendAllowlistedXMPValue(result, property.XMLName.Space, property.XMLName.Local, value, "")
		}
	}
	return nil
}

func appendAllowlistedXMPValue(result *descriptivePhotoMetadata, namespace, tag, value, language string) {
	if namespace != dcNamespace && !(namespace == photoshopNS && strings.EqualFold(tag, "Headline")) {
		return
	}
	field := ""
	switch {
	case namespace == dcNamespace && strings.EqualFold(tag, "Title"):
		field = "title"
	case namespace == dcNamespace && strings.EqualFold(tag, "Description"):
		field = "description"
	case namespace == dcNamespace && strings.EqualFold(tag, "Subject"):
		field = "keywords"
	case namespace == photoshopNS && strings.EqualFold(tag, "Headline"):
		field = "headline"
	}
	if field != "" {
		appendDescriptiveMetadataValue(result, field, descriptivePhotoMetadataValue{
			Value: value, Source: "xmp", Tag: tag, Namespace: namespace, Language: language,
		})
	}
}

func addDescriptiveMetadataTag(result *descriptivePhotoMetadata, tag imagemeta.TagInfo) {
	field := ""
	source := ""
	switch tag.Source {
	case imagemeta.IPTC:
		source = "iptc_iim"
		switch tag.Tag {
		case "ObjectName":
			field = "title"
		case "Caption-Abstract":
			field = "description"
		case "Headline":
			field = "headline"
		case "Keywords":
			field = "keywords"
		}
	case imagemeta.XMP:
		source = "xmp"
		switch tag.Tag {
		case "Title":
			field = "title"
		case "Description":
			field = "description"
		case "Headline":
			field = "headline"
		case "Subject":
			field = "keywords"
		}
	}
	if field == "" {
		return
	}
	values := []string{}
	switch value := tag.Value.(type) {
	case string:
		values = append(values, value)
	case []string:
		values = append(values, value...)
	}
	for _, value := range values {
		appendDescriptiveMetadataValue(result, field, descriptivePhotoMetadataValue{
			Value: value, Source: source, Tag: tag.Tag, Namespace: tag.Namespace,
		})
	}
}

func appendDescriptiveMetadataValue(result *descriptivePhotoMetadata, field string, value descriptivePhotoMetadataValue) {
	value.Value = strings.TrimSpace(value.Value)
	if value.Value == "" || !utf8.ValidString(value.Value) || len(value.Value) > 512 || len(result.Fields[field]) >= 32 {
		return
	}
	for _, existing := range result.Fields[field] {
		if existing == value {
			return
		}
	}
	result.Fields[field] = append(result.Fields[field], value)
}

func appendUnique(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}

func normalizeExifCaptureTime(value, offset, timezone string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if offset = strings.TrimSpace(offset); offset != "" {
		captured, err := time.Parse("2006:01:02 15:04:05Z07:00", value+offset)
		if err != nil {
			return ""
		}
		return captured.UTC().Format(timestampFormat)
	}
	location, err := time.LoadLocation(strings.TrimSpace(timezone))
	if err != nil {
		return ""
	}
	captured, err := time.ParseInLocation("2006:01:02 15:04:05", value, location)
	if err != nil {
		return ""
	}
	return captured.UTC().Format(timestampFormat)
}

func mergeBasicPhotoMetadata(existingJSON, incomingJSON string) (string, bool) {
	var existing, incoming map[string]json.RawMessage
	if json.Unmarshal([]byte(existingJSON), &existing) != nil || json.Unmarshal([]byte(incomingJSON), &incoming) != nil {
		return existingJSON, false
	}
	if existing == nil {
		existing = make(map[string]json.RawMessage)
	}
	changed := false
	for key, value := range incoming {
		switch key {
		case "descriptive_metadata":
			merged, didMerge := mergeDescriptivePhotoMetadata(existing[key], value)
			if didMerge {
				existing[key] = merged
				changed = true
			}
			continue
		case "metadata_provenance":
			merged, didMerge := mergePhotoMetadataProvenance(existing[key], value)
			if didMerge {
				existing[key] = merged
				changed = true
			}
			continue
		case "metadata_policy":
			var currentPolicy, incomingPolicy string
			_ = json.Unmarshal(existing[key], &currentPolicy)
			_ = json.Unmarshal(value, &incomingPolicy)
			if metadataPolicyRank(incomingPolicy) > metadataPolicyRank(currentPolicy) {
				existing[key] = value
				changed = true
			}
			continue
		}
		var current, next string
		_ = json.Unmarshal(existing[key], &current)
		_ = json.Unmarshal(value, &next)
		if current == "" && next != "" {
			existing[key] = value
			changed = true
		}
	}
	if !changed {
		return existingJSON, false
	}
	encoded, err := json.Marshal(existing)
	if err != nil {
		return existingJSON, false
	}
	return string(encoded), true
}

func metadataPolicyRank(policy string) int {
	switch policy {
	case "descriptive":
		return 2
	case "basic":
		return 1
	default:
		return 0
	}
}

func mergeDescriptivePhotoMetadata(existingJSON, incomingJSON json.RawMessage) (json.RawMessage, bool) {
	var existing, incoming descriptivePhotoMetadata
	if len(incomingJSON) == 0 || json.Unmarshal(incomingJSON, &incoming) != nil || len(incoming.Fields) == 0 {
		return existingJSON, false
	}
	if len(existingJSON) > 0 {
		_ = json.Unmarshal(existingJSON, &existing)
	}
	if existing.Fields == nil {
		existing.Fields = make(map[string][]descriptivePhotoMetadataValue)
	}
	changed := false
	if incoming.SchemaVersion > existing.SchemaVersion {
		existing.SchemaVersion = incoming.SchemaVersion
		changed = true
	}
	for field, values := range incoming.Fields {
		for _, value := range values {
			found := false
			for _, prior := range existing.Fields[field] {
				if prior == value {
					found = true
					break
				}
			}
			if !found {
				existing.Fields[field] = append(existing.Fields[field], value)
				changed = true
			}
		}
	}
	if !changed {
		return existingJSON, false
	}
	encoded, err := json.Marshal(existing)
	if err != nil {
		return existingJSON, false
	}
	return encoded, true
}

func mergePhotoMetadataProvenance(existingJSON, incomingJSON json.RawMessage) (json.RawMessage, bool) {
	var existing, incoming photoMetadataProvenance
	if len(incomingJSON) == 0 || json.Unmarshal(incomingJSON, &incoming) != nil {
		return existingJSON, false
	}
	if len(existingJSON) > 0 {
		_ = json.Unmarshal(existingJSON, &existing)
	}
	if existing.Fields == nil {
		existing.Fields = make(map[string][]string)
	}
	changed := false
	if incoming.SchemaVersion > existing.SchemaVersion {
		existing.SchemaVersion = incoming.SchemaVersion
		changed = true
	}
	if metadataPolicyRank(incoming.Policy) > metadataPolicyRank(existing.Policy) {
		existing.Policy = incoming.Policy
		changed = true
	}
	if incoming.Extractor != "" && existing.Extractor == "" {
		existing.Extractor = incoming.Extractor
		changed = true
	}
	if incoming.Parser != "" && existing.Parser == "" {
		existing.Parser = incoming.Parser
		changed = true
	}
	for field, sources := range incoming.Fields {
		for _, source := range sources {
			before := len(existing.Fields[field])
			existing.Fields[field] = appendUnique(existing.Fields[field], source)
			changed = changed || len(existing.Fields[field]) != before
		}
	}
	if !changed {
		return existingJSON, false
	}
	encoded, err := json.Marshal(existing)
	if err != nil {
		return existingJSON, false
	}
	return encoded, true
}
