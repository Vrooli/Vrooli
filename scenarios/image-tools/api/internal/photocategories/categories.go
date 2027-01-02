// Package photocategories owns the controlled photo-library category vocabulary
// shared by inference prompts and library persistence.
package photocategories

import (
	"sort"
	"strings"
)

type definition struct {
	key     string
	phrases []string
}

// definitions is the single source for category prompts, mapping and validation.
var definitions = []definition{
	{key: "documents", phrases: []string{"document", "paper", "text", "receipt", "invoice", "letter", "book", "form", "menu", "sign", "poster", "chart"}},
	{key: "people", phrases: []string{"person", "people", "portrait", "face", "man", "woman", "boy", "girl", "child", "adult", "human", "family", "crowd", "baby"}},
	{key: "animals", phrases: []string{"animal", "pet", "dog", "cat", "bird", "horse", "cow", "fish", "rabbit", "hamster", "guinea pig", "reptile", "insect"}},
	{key: "nature", phrases: []string{"nature", "landscape", "forest", "tree", "plant", "flower", "mountain", "ocean", "sea", "beach", "river", "lake", "sky", "sunset", "garden"}},
	{key: "food", phrases: []string{"food", "meal", "dish", "fruit", "vegetable", "dessert", "drink", "cooking", "restaurant"}},
	{key: "architecture", phrases: []string{"building", "architecture", "house", "home", "interior", "room", "bridge", "church", "skyscraper"}},
	{key: "travel", phrases: []string{"travel", "tourism", "vacation", "landmark", "cityscape", "destination"}},
	{key: "vehicles", phrases: []string{"vehicle", "car", "truck", "bus", "bicycle", "motorcycle", "train", "airplane", "boat", "ship"}},
	{key: "objects", phrases: []string{"object", "product", "tool", "furniture", "clothing", "equipment", "toy", "electronics"}},
	{key: "screenshots", phrases: []string{"screenshot", "screen capture", "computer screen", "phone screen", "interface"}},
}

// Keys returns the stable, prompt-ready category labels.
func Keys() []string {
	keys := make([]string, len(definitions))
	for i, item := range definitions {
		keys[i] = item.key
	}
	return keys
}

// Count reports the number of supported categories.
func Count() int { return len(definitions) }

// IsKnown reports whether key is in the controlled category vocabulary.
func IsKnown(key string) bool {
	for _, item := range definitions {
		if item.key == key {
			return true
		}
	}
	return false
}

// FromLabels maps tag phrases to broad photo-library categories. Token matching
// avoids accidental prefix hits such as "text" in "texture".
func FromLabels(labels []string) []string {
	tagTokens := make([][]string, 0, len(labels))
	for _, label := range labels {
		tagTokens = append(tagTokens, strings.FieldsFunc(strings.ToLower(label), func(r rune) bool {
			return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
		}))
	}
	containsPhrase := func(tokens []string, phrase string) bool {
		phraseTokens := strings.Fields(phrase)
		for start := 0; start+len(phraseTokens) <= len(tokens); start++ {
			matched := true
			for offset, token := range phraseTokens {
				if tokens[start+offset] != token {
					matched = false
					break
				}
			}
			if matched {
				return true
			}
		}
		return false
	}
	var categories []string
	for _, item := range definitions {
		matched := false
		for _, tokens := range tagTokens {
			if containsPhrase(tokens, item.key) {
				matched = true
				break
			}
		}
		if !matched {
			for _, phrase := range item.phrases {
				for _, tokens := range tagTokens {
					if containsPhrase(tokens, phrase) {
						matched = true
						break
					}
				}
				if matched {
					break
				}
			}
		}
		if matched {
			categories = append(categories, item.key)
		}
	}
	sort.Strings(categories)
	return categories
}

// EvidenceFromLabels returns the original model labels that support each
// mapped category. Labels are retained as evidence, not treated as confidence.
func EvidenceFromLabels(labels []string) map[string][]string {
	evidence := make(map[string][]string)
	seen := make(map[string]map[string]struct{})
	for _, raw := range labels {
		label := strings.TrimSpace(raw)
		if label == "" {
			continue
		}
		for _, category := range FromLabels([]string{label}) {
			if seen[category] == nil {
				seen[category] = make(map[string]struct{})
			}
			key := strings.ToLower(label)
			if _, exists := seen[category][key]; exists {
				continue
			}
			seen[category][key] = struct{}{}
			evidence[category] = append(evidence[category], label)
		}
	}
	return evidence
}
