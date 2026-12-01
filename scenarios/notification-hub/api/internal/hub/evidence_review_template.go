package hub

import (
	"bytes"
	"encoding/base64"
	"image/jpeg"
	"strings"
)

// The review template replaces its static fallback with these fields. Count
// the operator's actual view, including a decodable inline evidence image.
func evidenceReviewReading(spec AskSpec) (restateReading, bool) {
	if spec.TemplateName != "evidence-decision" {
		return restateReading{}, false
	}
	review, ok := spec.TemplateData["review"].(map[string]any)
	if !ok {
		return evidenceComparisonReading(spec)
	}
	text := []string{}
	appendField := func(object map[string]any, key string) {
		if value, ok := object[key].(string); ok {
			text = append(text, value)
		}
	}
	for _, key := range []string{"title", "prompt", "context", "version"} {
		appendField(review, key)
	}
	post, _ := review["post"].(map[string]any)
	for _, key := range []string{"channel", "destination", "author", "title", "body"} {
		appendField(post, key)
	}
	options, _ := spec.TemplateData["options"].([]any)
	for _, value := range options {
		option, _ := value.(map[string]any)
		appendField(option, "label")
		appendField(option, "effect")
	}
	reading := readRestating(&element{}, coverText(spec), text...)
	body, _ := post["body"].(string)
	channel, _ := post["channel"].(string)
	if strings.TrimSpace(channel) != "" && strings.TrimSpace(body) != "" && len(body) <= 48000 {
		reading.media = 1
	}
	preview, _ := review["preview"].(map[string]any)
	source, _ := preview["src"].(string)
	if encoded, ok := strings.CutPrefix(source, "data:image/jpeg;base64,"); ok && len(encoded) <= 160000 {
		if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			if _, err := jpeg.DecodeConfig(bytes.NewReader(decoded)); err == nil {
				reading.media = 1
			}
		}
	}
	return reading, true
}

func evidenceComparisonReading(spec AskSpec) (restateReading, bool) {
	comparison, ok := spec.TemplateData["comparison"].(map[string]any)
	record, hasRecord := spec.TemplateData["record"].(map[string]any)
	if !ok || !hasRecord {
		return restateReading{}, false
	}
	text := []string{}
	for _, key := range []string{"question", "context", "noAnswer"} {
		if value, ok := comparison[key].(string); ok {
			text = append(text, value)
		}
	}
	files := map[string]bool{}
	for _, attachment := range spec.Attachments {
		for _, entry := range attachment.Entries {
			files[attachment.Name+"/"+entry.Path] = true
		}
	}
	sides, _ := record["sides"].(map[string]any)
	media := 0
	for _, key := range []string{"a", "b"} {
		side, _ := sides[key].(map[string]any)
		for _, name := range []string{"label", "text"} {
			if value, ok := side[name].(string); ok {
				text = append(text, value)
			}
		}
		if path, _ := side["src"].(string); files[path] {
			media++
		}
	}
	reading := readRestating(&element{}, coverText(spec), text...)
	reading.media = media
	return reading, true
}
