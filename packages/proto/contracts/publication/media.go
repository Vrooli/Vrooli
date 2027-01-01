// Package publication defines the shared shape of a reviewed manual transfer.
// Content Desk and Channel Manager independently recheck bytes and permissions.
package publication

import (
	"errors"
	"regexp"
	"strings"
)

type Media struct {
	Role, Language, MediaType, ProducingScenario, ProducerVersion string
}

var languageTag = regexp.MustCompile("^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$")

// ValidCaptionLanguage recognizes the language tags accepted for WebVTT.
func ValidCaptionLanguage(tag string) bool { return languageTag.MatchString(tag) }

// CheckVideoPackage accepts one video followed by its optional cover and
// WebVTT captions. Neither orientation nor origin can change across the set.
// Existing solo videos need no new role to remain usable.
func CheckVideoPackage(items []Media) error {
	if len(items) == 0 || !strings.HasPrefix(items[0].MediaType, "video/") {
		return errors.New("place the released video first")
	}
	cut := items[0]
	if len(items) == 1 {
		return nil
	}
	prefix := ""
	switch cut.Role {
	case "film", "hero":
	case "portrait", "feed":
		prefix = cut.Role + "-"
	default:
		return errors.New("identify the selected cut before adding a thumbnail or captions")
	}
	var thumbnail, captions bool
	for _, item := range items[1:] {
		if cut.ProducerVersion == "" || cut.ProducingScenario == "" || item.ProducerVersion != cut.ProducerVersion || item.ProducingScenario != cut.ProducingScenario {
			return errors.New("choose files from the same producer and exact version as the video")
		}
		switch {
		case !thumbnail && !captions && item.Role == prefix+"thumbnail" && (item.MediaType == "image/jpeg" || item.MediaType == "image/png"):
			thumbnail = true
		case !captions && item.Role == prefix+"captions" && item.MediaType == "text/vtt" && ValidCaptionLanguage(item.Language):
			captions = true
		default:
			return errors.New("choose a matching thumbnail and WebVTT captions with a language tag, in that order")
		}
	}
	return nil
}
