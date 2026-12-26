package library

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	exif "github.com/dsoprea/go-exif/v3"
)

const photoMetadataExtractorVersion = "image-tools-library/1"

type extractedPhotoMetadata struct {
	BasicJSON   string
	Orientation int
}

type photoMetadataProvenance struct {
	SchemaVersion int                 `json:"schema_version"`
	Policy        string              `json:"policy"`
	Extractor     string              `json:"extractor"`
	Parser        string              `json:"parser,omitempty"`
	Fields        map[string][]string `json:"fields"`
}

// Only these fields may enter the searchable catalog. Orientation is
// structural and stays available even if the folder declines all metadata.
var exifFields = map[string]string{
	"DateTimeOriginal": "capture_time", "Make": "camera_make", "Model": "camera_model",
	"LensModel": "lens", "ExposureTime": "exposure", "FNumber": "f_number",
	"ISOSpeedRatings": "iso", "PhotographicSensitivity": "iso", "FocalLength": "focal_length",
}

func readBasicEXIF(data []byte, timezone string) (map[string]any, int) {
	raw, err := exif.SearchAndExtractExif(data)
	if err != nil {
		return map[string]any{}, 1
	}
	tags, _, err := exif.GetFlatExifData(raw, nil)
	if err != nil {
		return map[string]any{}, 1
	}
	return allowedEXIF(tags, timezone)
}

func allowedEXIF(tags []exif.ExifTag, timezone string) (map[string]any, int) {
	fields := map[string]any{}
	orientation, offset := 1, ""
	for _, tag := range tags {
		value := strings.TrimSpace(tag.Formatted)
		if !allowedEXIFValue(tag, value) {
			continue
		}
		switch tag.TagName {
		case "Orientation":
			if n, _ := strconv.Atoi(value); n >= 1 && n <= 8 {
				orientation = n
			}
		case "OffsetTimeOriginal":
			offset = value
		default:
			if k := exifFields[tag.TagName]; k != "" {
				fields[k] = value
			}
		}
	}
	captured, _ := fields["capture_time"].(string)
	if stamp := normalizeExifCaptureTime(captured, offset, timezone); stamp != "" {
		fields["capture_time_utc"] = stamp
	}
	return fields, orientation
}

func allowedEXIFValue(tag exif.ExifTag, value string) bool {
	return tag.ChildIfdPath == "" && !strings.Contains(strings.ToLower(tag.IfdPath), "gps") && value != "" && len(value) <= 256
}

func extractPhotoMetadata(data []byte, timezone, policy, format string) extractedPhotoMetadata {
	fields, orientation := readBasicEXIF(data, timezone)
	out := extractedPhotoMetadata{BasicJSON: "{}", Orientation: orientation}
	if policy != "basic" && policy != "descriptive" {
		return out
	}
	provenance := photoMetadataProvenance{SchemaVersion: 1, Policy: policy, Extractor: photoMetadataExtractorVersion, Fields: map[string][]string{}}
	for name := range fields {
		provenance.Fields[name] = []string{"exif"}
	}
	if policy == "descriptive" {
		provenance.Parser = "github.com/bep/imagemeta@v1.2.1"
		desc := extractDescriptivePhotoMetadata(data, format)
		if len(desc.Fields) > 0 {
			fields["descriptive_metadata"] = desc
			for name, values := range desc.Fields {
				for _, value := range values {
					provenance.Fields[name], _ = appendDistinct(provenance.Fields[name], value.Source)
				}
			}
		}
	}
	fields["metadata_policy"], fields["metadata_provenance"] = policy, provenance
	encoded, _ := json.Marshal(fields) // Only strings, slices and version numbers.
	out.BasicJSON = string(encoded)
	return out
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
	var old, next map[string]json.RawMessage
	if json.Unmarshal([]byte(existingJSON), &old) != nil || json.Unmarshal([]byte(incomingJSON), &next) != nil {
		return existingJSON, false
	}
	if old == nil {
		old = map[string]json.RawMessage{}
	}
	// A later file timestamp cannot become the source of an earlier capture.
	if metadataString(old["capture_time_utc"]) != "" || metadataString(next["capture_time_utc"]) == "" {
		delete(next, "date_source")
	}
	changed := false
	for key, value := range next {
		if updated, ok := mergeMetadataField(key, old[key], value); ok {
			old[key] = updated
			changed = true
		}
	}
	if !changed {
		return existingJSON, false
	}
	encoded, err := json.Marshal(old)
	if err != nil {
		return existingJSON, false
	}
	return string(encoded), true
}

func metadataString(raw json.RawMessage) string {
	var value string
	_ = json.Unmarshal(raw, &value)
	return value
}

var metadataPolicyRank = map[string]int{"basic": 1, "descriptive": 2}

func mergeMetadataField(key string, old, next json.RawMessage) (json.RawMessage, bool) {
	switch key {
	case "metadata_policy":
		return next, metadataPolicyRank[metadataString(next)] > metadataPolicyRank[metadataString(old)]
	case "descriptive_metadata":
		return mergeMetadataDocument(old, next, (*descriptivePhotoMetadata).merge)
	case "metadata_provenance":
		return mergeMetadataDocument(old, next, (*photoMetadataProvenance).merge)
	}
	return next, metadataString(old) == "" && metadataString(next) != ""
}

func mergeMetadataDocument[T any](old, next json.RawMessage, merge func(*T, T) bool) (json.RawMessage, bool) {
	var current, incoming T
	if len(old) > 0 && json.Unmarshal(old, &current) != nil {
		return old, false
	}
	if json.Unmarshal(next, &incoming) != nil || !merge(&current, incoming) {
		return old, false
	}
	raw, err := json.Marshal(current)
	return raw, err == nil
}

func (d *descriptivePhotoMetadata) merge(next descriptivePhotoMetadata) bool {
	if len(next.Fields) == 0 {
		return false
	}
	if d.Fields == nil {
		d.Fields = map[string][]descriptivePhotoMetadataValue{}
	}
	changed := next.SchemaVersion > d.SchemaVersion
	d.SchemaVersion = max(d.SchemaVersion, next.SchemaVersion)
	for name, items := range next.Fields {
		before := len(d.Fields[name])
		for _, v := range items {
			appendDescriptiveMetadataValue(d, name, v)
		}
		changed = changed || len(d.Fields[name]) != before
	}
	return changed
}

func (p *photoMetadataProvenance) merge(next photoMetadataProvenance) bool {
	if p.Fields == nil {
		p.Fields = map[string][]string{}
	}
	changed := next.SchemaVersion > p.SchemaVersion
	p.SchemaVersion = max(p.SchemaVersion, next.SchemaVersion)
	if metadataPolicyRank[next.Policy] > metadataPolicyRank[p.Policy] {
		p.Policy = next.Policy
		changed = true
	}
	if p.Extractor == "" && next.Extractor != "" {
		p.Extractor = next.Extractor
		changed = true
	}
	if p.Parser == "" && next.Parser != "" {
		p.Parser = next.Parser
		changed = true
	}
	for name, sources := range next.Fields {
		for _, src := range sources {
			var added bool
			p.Fields[name], added = appendDistinct(p.Fields[name], src)
			changed = changed || added
		}
	}
	return changed
}

func appendDistinct[T comparable](items []T, v T) ([]T, bool) {
	if slices.Contains(items, v) {
		return items, false
	}
	return append(items, v), true
}
