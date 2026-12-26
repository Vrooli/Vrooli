package assistance

import (
	"bytes"
	"encoding/json"
	"errors"
	"html"
	"mime"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxRecipeFetchBytes bounds the fetched page. Real recipe pages routinely
// exceed half a megabyte once theme markup, styles, and scripts are included
// even though the structured recipe data is a few kilobytes, so the ceiling
// matches the URL fetcher's own 2 MiB default. Only the extracted recipe text
// (MaxSourceBytes) is retained.
const MaxRecipeFetchBytes = 2 << 20

var (
	ErrInvalidImportSource = errors.New("invalid meal import source")
	ErrInvalidAttachment   = errors.New("unsupported attachment format")
	ErrInvalidImage        = errors.New("unsupported image data or size")
)

func TextSource(text string) (ImportSource, error) {
	if len(text) > MaxSourceBytes || strings.TrimSpace(strings.TrimPrefix(text, "\ufeff")) == "" || !isUTF8Text(text) {
		return ImportSource{}, ErrInvalidImportSource
	}
	return ImportSource{Kind: "notes", Name: "Pasted notes", Text: text}, nil
}

func AttachmentSource(name string, data []byte) (ImportSource, error) {
	name = filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	ext := strings.ToLower(filepath.Ext(name))
	if len(name) > 180 || strings.ContainsAny(name, "\r\n\t") || !isUTF8Text(name) {
		return ImportSource{}, ErrInvalidAttachment
	}
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" {
		if !imageMatches(name, data) {
			return ImportSource{}, ErrInvalidImage
		}
		return ImportSource{Kind: "image", Name: name, Image: data}, nil
	}
	if ext != ".txt" && ext != ".md" && ext != ".markdown" {
		return ImportSource{}, ErrInvalidAttachment
	}
	if !strings.HasPrefix(http.DetectContentType(data), "text/plain") {
		return ImportSource{}, ErrInvalidAttachment
	}
	source, err := TextSource(string(data))
	if err != nil {
		return ImportSource{}, err
	}
	return ImportSource{Kind: "attachment", Name: name, Text: source.Text}, nil
}

func isUTF8Text(text string) bool {
	if !utf8.ValidString(text) {
		return false
	}
	for _, char := range text {
		if unicode.IsControl(char) && char != '\n' && char != '\r' && char != '\t' {
			return false
		}
	}
	return true
}

func parseTextRecipe(text string) ImportedRecipe {
	result := ImportedRecipe{OriginalText: text}
	section := ""
	for _, raw := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		content := strings.TrimSpace(strings.TrimLeft(line, "#"))
		switch strings.ToLower(strings.TrimSuffix(content, ":")) {
		case "ingredients", "ingredient list":
			section = "ingredients"
			continue
		case "instructions", "directions", "method", "steps":
			section = "instructions"
			continue
		}
		if content != line {
			if strings.HasPrefix(line, "# ") && result.Proposal.Name == "" && len(content) <= 200 {
				result.Proposal.Name = content
			}
			section = ""
			continue
		}
		switch section {
		case "ingredients":
			addIngredient(&result.Proposal, stripBullet(line))
		case "instructions":
			if len(line) <= 600 && len(result.Instructions) < 40 {
				result.Instructions = append(result.Instructions, stripBullet(line))
			}
		default:
			if result.Proposal.Name == "" {
				label, value, found := strings.Cut(line, ":")
				name := strings.TrimSpace(value)
				if found && (strings.EqualFold(label, "recipe") || strings.EqualFold(label, "title")) && len(name) <= 200 {
					result.Proposal.Name = name
				}
			}
		}
	}
	if result.Proposal.Name == "" {
		result.Proposal.Questions = append(result.Proposal.Questions, "What name should this meal use?")
	}
	if len(result.Proposal.Ingredients) == 0 {
		result.Proposal.Questions = append(result.Proposal.Questions, "Which lines are ingredients? You can add them by hand.")
	}
	return result
}

func stripBullet(line string) string {
	for _, prefix := range []string{"- ", "* ", "• "} {
		if value, ok := strings.CutPrefix(line, prefix); ok {
			return strings.TrimSpace(value)
		}
	}
	return line
}

func addIngredient(proposal *MealProposal, line string) {
	if line == "" || len(line) > 300 {
		return
	}
	if slices.Contains(proposal.Ingredients, line) {
		const duplicateNotice = "The source repeats an ingredient line. Check whether the repeat belongs in the recipe."
		if !slices.Contains(proposal.Questions, duplicateNotice) {
			proposal.Questions = append(proposal.Questions, duplicateNotice)
		}
		return
	}
	if len(proposal.Ingredients) < 35 {
		proposal.Ingredients = append(proposal.Ingredients, line)
	}
}

// Only structured Recipe data is read from HTML. HTML is never rendered,
// followed, or interpreted as commands. No external JSON-LD context is loaded.
var (
	jsonLDScripts = regexp.MustCompile(`(?is)<script\s+([^>]{1,1000})>(.*?)</script\s*>`)
	jsonLDType    = regexp.MustCompile(`(?i)(?:^|\s)type\s*=\s*(?:"application/ld\+json"|'application/ld\+json'|application/ld\+json(?:\s|$))`)
)

func parseFetchedRecipe(mediaType string, body []byte) (ImportedRecipe, string) {
	digest := sourceDigest(string(body))
	kind, _, _ := mime.ParseMediaType(mediaType)
	if kind == "" {
		kind, _, _ = mime.ParseMediaType(http.DetectContentType(body))
	}
	if kind == "text/plain" || kind == "text/markdown" {
		if len(body) > MaxSourceBytes {
			return ImportedRecipe{}, "source_too_large"
		}
		source, err := TextSource(string(body))
		if err != nil {
			return ImportedRecipe{}, "unsupported_source"
		}
		result := parseTextRecipe(source.Text)
		result.SourceDigest = digest
		return result, ""
	}
	var documents [][]byte
	switch kind {
	case "text/html", "application/xhtml+xml":
		for _, match := range jsonLDScripts.FindAllSubmatch(body, -1) {
			if jsonLDType.Match(match[1]) {
				documents = append(documents, match[2])
			}
		}
	case "application/ld+json", "application/json":
		documents = append(documents, body)
	default:
		return ImportedRecipe{}, "unsupported_source"
	}
	var recipes []json.RawMessage
	for _, raw := range documents {
		findRecipeObjects(bytes.TrimSpace(raw), 0, &recipes)
	}
	if len(recipes) != 1 {
		if len(recipes) > 1 {
			return ImportedRecipe{}, "multiple_recipes"
		}
		return ImportedRecipe{}, "no_recipe_data"
	}
	if len(recipes[0]) > MaxSourceBytes || !utf8.Valid(recipes[0]) {
		return ImportedRecipe{}, "source_too_large"
	}
	var card struct {
		Name         string          `json:"name"`
		Ingredients  []string        `json:"recipeIngredient"`
		Instructions json.RawMessage `json:"recipeInstructions"`
	}
	if json.Unmarshal(recipes[0], &card) != nil {
		return ImportedRecipe{}, "no_recipe_data"
	}
	result := ImportedRecipe{OriginalText: string(recipes[0]), SourceDigest: digest}
	name := strings.TrimSpace(html.UnescapeString(card.Name))
	if len(name) <= 200 && !strings.ContainsAny(name, "\n\r\t") && isUTF8Text(name) {
		result.Proposal.Name = name
	}
	for _, line := range card.Ingredients {
		line = strings.TrimSpace(html.UnescapeString(line))
		if !strings.ContainsAny(line, "\n\r\t") && isUTF8Text(line) {
			addIngredient(&result.Proposal, line)
		}
	}
	readInstructions(card.Instructions, 0, &result.Instructions)
	if result.Proposal.Name == "" && len(result.Proposal.Ingredients) == 0 && len(result.Instructions) == 0 {
		return ImportedRecipe{}, "no_recipe_data"
	}
	return result, ""
}

func findRecipeObjects(raw json.RawMessage, depth int, found *[]json.RawMessage) {
	if len(raw) == 0 || depth > 8 || len(*found) > 1 {
		return
	}
	if raw[0] == '[' {
		var items []json.RawMessage
		if json.Unmarshal(raw, &items) == nil {
			for _, item := range items {
				findRecipeObjects(item, depth+1, found)
			}
		}
		return
	}
	var object struct {
		Type  json.RawMessage `json:"@type"`
		Graph json.RawMessage `json:"@graph"`
	}
	if json.Unmarshal(raw, &object) != nil {
		return
	}
	var kinds []string
	if json.Unmarshal(object.Type, &kinds) != nil {
		var kind string
		if json.Unmarshal(object.Type, &kind) == nil {
			kinds = []string{kind}
		}
	}
	for _, kind := range kinds {
		if kind == "Recipe" || kind == "https://schema.org/Recipe" || kind == "http://schema.org/Recipe" {
			*found = append(*found, raw)
			return
		}
	}
	findRecipeObjects(object.Graph, depth+1, found)
}

func readInstructions(raw json.RawMessage, depth int, lines *[]string) {
	if len(raw) == 0 || depth > 8 || len(*lines) >= 40 {
		return
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		text = strings.TrimSpace(html.UnescapeString(text))
		if text != "" && len(text) <= 600 && isUTF8Text(text) {
			*lines = append(*lines, text)
		}
		return
	}
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) == nil {
		for _, item := range items {
			readInstructions(item, depth+1, lines)
		}
		return
	}
	var step struct {
		Text  json.RawMessage `json:"text"`
		Items json.RawMessage `json:"itemListElement"`
	}
	if json.Unmarshal(raw, &step) == nil {
		readInstructions(step.Text, depth+1, lines)
		readInstructions(step.Items, depth+1, lines)
	}
}
