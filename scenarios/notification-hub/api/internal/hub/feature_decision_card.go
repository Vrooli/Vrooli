package hub

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"regexp"
	"strings"

	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

const (
	WarnFeatureCardInvalid          = "feature_card_invalid"
	WarnFeatureCardIncomplete       = "feature_card_incomplete"
	featureCardReadLimit      int64 = 4 << 20
)

var (
	featureHiddenStyle = regexp.MustCompile(`(?i)(^|;)\s*(display\s*:\s*none|visibility\s*:\s*(hidden|collapse))\s*(!important\s*)?(;|$)`)
	featureCardImage   = regexp.MustCompile(`^data:image/(png|jpeg|webp);base64,([A-Za-z0-9+/=]+)$`)
	featureCardID      = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_-]{0,127}$`)
	featureBuildID     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

type featureCard struct {
	Schema    string `json:"schema"`
	ID        string `json:"id"`
	FeatureID string `json:"feature_id"`
	Title     string `json:"title"`
	Location  struct {
		Screen    string   `json:"screen"`
		Taps      []string `json:"taps"`
		Component string   `json:"component"`
		Source    string   `json:"source"`
	} `json:"location"`
	Summary  string `json:"summary"`
	Evidence []struct {
		Alt   string `json:"alt"`
		Image string `json:"image"`
	} `json:"evidence"`
	Options []struct {
		Key    string `json:"key"`
		Label  string `json:"label"`
		Effect string `json:"effect"`
	} `json:"options"`
	Recommendation       string `json:"recommendation"`
	RecommendationReason string `json:"recommendation_reason"`
	SubjectKey           string `json:"subject_key"`
	Status               string `json:"status"`
	Answer               string `json:"answer"`
	Terms                []struct {
		Word    string `json:"word"`
		Meaning string `json:"meaning"`
	} `json:"terms"`
	Finding struct {
		Version     string `json:"version"`
		BeforeBuild string `json:"before_build"`
		AfterBuild  string `json:"after_build"`
		Kind        string `json:"kind"`
		Component   string `json:"component"`
		Source      string `json:"source"`
	} `json:"finding"`
}

// checkFeatureDecisionCards validates attached feature decision cards at the
// Hub packet boundary. Ordinary JSON evidence is ignored. V1 cards remain
// readable but receive an explicit warning because they do not bind an answer
// to the exact finding and served build pair; v2 carries that binding.
func checkFeatureDecisionCards(ctx context.Context, spec AskSpec, explainer *PacketExplainer, read BlobReader) []PacketWarning {
	var warnings []PacketWarning
	foundCard := false
	for index, attachment := range spec.Attachments {
		if attachment.Kind != AttachmentFile || !(strings.HasSuffix(strings.ToLower(attachment.Name), ".json") || strings.EqualFold(attachment.MediaType, "application/json")) {
			continue
		}
		data, err := read(ctx, attachment.SHA256, featureCardReadLimit)
		if err != nil {
			if err == ErrBlobTooLarge {
				warnings = append(warnings, advice(WarnFeatureCardInvalid, fmt.Sprintf("attachments[%d]", index), "the feature decision card exceeds 4 MiB; reduce embedded evidence so the Hub can check the card"))
			}
			continue
		}
		var header struct {
			Schema string `json:"schema"`
		}
		if json.Unmarshal(data, &header) != nil || !strings.HasPrefix(header.Schema, "research-feature-decision/") {
			continue
		}
		foundCard = true
		field := fmt.Sprintf("attachments[%d]", index)
		var card featureCard
		if err := json.Unmarshal(data, &card); err != nil {
			warnings = append(warnings, advice(WarnFeatureCardInvalid, field, "the feature decision card is not valid JSON; attach the complete card file"))
			continue
		}
		var rawCard map[string]json.RawMessage
		_ = json.Unmarshal(data, &rawCard)
		terms, hasTerms := rawCard["terms"]
		if !hasTerms || strings.TrimSpace(string(terms)) == "null" || !strings.HasPrefix(strings.TrimSpace(string(terms)), "[") {
			warnings = append(warnings, advice(WarnFeatureCardInvalid, field, "the feature decision card must include a terms list, using [] when there are no technical words to define"))
		}
		if problems := validateFeatureCard(card); len(problems) > 0 {
			warnings = append(warnings, advice(WarnFeatureCardInvalid, field, "the feature decision card is incomplete: "+strings.Join(problems, "; ")+"."))
		}
		if card.Schema == "research-feature-decision/v1" {
			warnings = append(warnings, advice(WarnFeatureCardIncomplete, field, "this card does not bind the answer to the exact before/after build and finding version; use research-feature-decision/v2 with finding evidence"))
		} else if card.Schema == "research-feature-decision/v2" {
			if problems := validateFeatureCardPage(card, explainer); len(problems) > 0 {
				warnings = append(warnings, advice(WarnFeatureCardIncomplete, field, "the Hub page does not show the complete feature decision: "+strings.Join(problems, "; ")+"."))
			}
			if problems := validateFeatureCardAsk(card, spec); len(problems) > 0 {
				warnings = append(warnings, advice(WarnFeatureCardIncomplete, field, "the Hub answer is not bound to the feature finding: "+strings.Join(problems, "; ")+"."))
			}
		}
	}
	if !foundCard && strings.HasPrefix(spec.SubjectKey, "feature-loss:") {
		warnings = append(warnings, advice(WarnFeatureCardIncomplete, "attachments", "Attach the readable feature decision JSON that binds this question to its before and after builds."))
	}
	return warnings
}

func featureCardSubjectKey(card featureCard) string {
	sum := sha256.Sum256([]byte(card.ID + "\x00" + card.FeatureID + "\x00" + card.Finding.Version))
	return "feature-loss:" + hex.EncodeToString(sum[:])
}

func validateFeatureCardAsk(card featureCard, spec AskSpec) []string {
	var out []string
	if card.Status != "pending" {
		out = append(out, "only a pending feature decision card can be sent for an answer")
	}
	if spec.SubjectKey != featureCardSubjectKey(card) {
		out = append(out, "subject_key must bind this exact card and finding version")
	}
	if len(spec.Options) != 2 {
		out = append(out, "ask must offer exactly keep and drop as its answers")
	} else {
		options := map[string]string{}
		for _, option := range spec.Options {
			options[option.Key] = option.Label
		}
		cardOptions := map[string]string{}
		for _, option := range card.Options {
			cardOptions[option.Key] = option.Label
		}
		if options["keep"] == "" || options["drop"] == "" || options["keep"] != cardOptions["keep"] || options["drop"] != cardOptions["drop"] {
			out = append(out, "ask answer labels must match the card's keep and drop choices")
		}
	}
	if spec.Recommended != card.Recommendation {
		out = append(out, "ask recommendation must match the card")
	}
	if strings.TrimSpace(spec.RecommendationReason) != strings.TrimSpace(card.RecommendationReason) {
		out = append(out, "ask must carry the card's recommendation reason")
	}
	if !strings.Contains(strings.ToLower(spec.Question), strings.ToLower(card.Title)) {
		out = append(out, "ask question must name the feature shown on the card")
	}
	return out
}

// validateFeatureCardPage binds the phone-rendered page to the checked card.
// The producer supplies the explainer HTML; the Hub verifies it shows the
// exact finding, both answer actions and the same embedded evidence.
func validateFeatureCardPage(card featureCard, explainer *PacketExplainer) []string {
	var out []string
	if explainer == nil || len(explainer.HTML) == 0 {
		return []string{"attach the rendered decision page as the ask explainer"}
	}
	doc, err := html.Parse(bytes.NewReader(explainer.HTML))
	if err != nil {
		return []string{"attach a readable HTML decision page"}
	}
	var root map[string]string
	answers := map[string]bool{}
	type picture struct{ src, alt string }
	images := map[picture]int{}
	var text strings.Builder
	// Inspect only the displayed card subtree. Comments and script contents
	// are not evidence, and a control outside the card cannot answer it.
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, inside bool) {
		if n.Type == html.TextNode && inside {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "script", "style", "template", "noscript", "head":
				return
			}
			attrs := map[string]string{}
			for _, a := range n.Attr {
				attrs[a.Key] = a.Val
			}
			for _, key := range []string{"hidden", "inert", "disabled"} {
				if _, present := attrs[key]; present {
					return
				}
			}
			if strings.EqualFold(attrs["aria-hidden"], "true") || strings.EqualFold(attrs["aria-disabled"], "true") || featureHiddenStyle.MatchString(attrs["style"]) {
				return
			}
			if _, ok := attrs["data-research-feature-card"]; ok {
				if root != nil {
					out = append(out, "page must show a single decision card")
					return
				}
				root = attrs
				inside = true
			}
			if inside {
				switch n.Data {
				case "button":
					answers[attrs["data-od-answer"]] = true
				case "img":
					images[picture{attrs["src"], attrs["alt"]}]++
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			visit(child, inside)
		}
	}
	visit(doc, false)
	if root == nil {
		return []string{"page needs a data-research-feature-card root with the card identity"}
	}
	for key, value := range map[string]string{
		"data-research-feature-card": "v2", "data-card-id": card.ID,
		"data-feature-id": card.FeatureID, "data-finding-version": card.Finding.Version,
		"data-before-build": card.Finding.BeforeBuild, "data-after-build": card.Finding.AfterBuild,
	} {
		if root[key] != value {
			out = append(out, key+" must match the checked card")
		}
	}
	if !answers["keep"] || !answers["drop"] {
		out = append(out, "page must offer both keep and drop buttons that prefill the Hub answer")
	}
	for _, evidence := range card.Evidence {
		key := picture{evidence.Image, evidence.Alt}
		if images[key] == 0 {
			out = append(out, "page must show every checked image with its matching alternative text")
		} else {
			images[key]--
		}
	}
	normalize := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	visible := normalize(text.String())
	for _, location := range append([]string{card.Location.Screen}, card.Location.Taps...) {
		if !strings.Contains(visible, normalize(location)) {
			out = append(out, "show the screen and the steps to reach this feature")
			break
		}
	}
	for _, text := range []string{card.Title, card.Summary, card.Recommendation, card.RecommendationReason} {
		if !strings.Contains(visible, normalize(text)) {
			out = append(out, "page must show the title, summary and recommendation reason")
			break
		}
	}
	for _, option := range card.Options {
		if !strings.Contains(visible, normalize(option.Label)) || !strings.Contains(visible, normalize(option.Effect)) {
			out = append(out, "page must explain both choices and what each one does")
			break
		}
	}
	for _, term := range card.Terms {
		if !strings.Contains(visible, normalize(term.Word)) || !strings.Contains(visible, normalize(term.Meaning)) {
			out = append(out, "page must define each technical term in plain language")
			break
		}
	}
	return out
}

func validateFeatureCard(card featureCard) []string {
	var out []string
	add := func(ok bool, message string) {
		if !ok {
			out = append(out, message)
		}
	}
	add(card.Schema == "research-feature-decision/v1" || card.Schema == "research-feature-decision/v2", "schema must be research-feature-decision/v1 or v2")
	add(featureCardID.MatchString(card.ID), "id must use uppercase letters, digits, underscores or hyphens")
	add(strings.TrimSpace(card.FeatureID) != "", "feature_id is required")
	add(strings.TrimSpace(card.Title) != "", "title is required")
	add(strings.TrimSpace(card.Location.Screen) != "", "location.screen must name the screen")
	add(len(card.Location.Taps) > 0, "location.taps must list the taps to reach the feature")
	for _, tap := range card.Location.Taps {
		add(strings.TrimSpace(tap) != "", "location.taps cannot contain blank steps")
	}
	add(strings.TrimSpace(card.Summary) != "", "summary must be a plain-language sentence")
	words := strings.Fields(card.Summary)
	add(len(words) <= 28, "summary must use 28 words or fewer")
	trimmedSummary := strings.TrimSpace(card.Summary)
	add(regexp.MustCompile(`[.!?]$`).MatchString(trimmedSummary), "summary must end with a sentence mark")
	add(len(regexp.MustCompile(`[.!?](?:\s|$)`).FindAllStringIndex(trimmedSummary, -1)) <= 1, "summary must be one sentence")
	if len(card.Evidence) == 0 {
		out = append(out, "at least one embedded before/after or component/crawl image is required")
	}
	if card.Schema == "research-feature-decision/v2" && len(card.Evidence) == 1 {
		out = append(out, "show both before and after or component and crawl evidence")
	}
	// Bound the decoded work independently of the compressed attachment size.
	pixelsLeft := 16_000_000
	for index, evidence := range card.Evidence {
		add(strings.TrimSpace(evidence.Alt) != "", fmt.Sprintf("evidence %d needs plain-language alt text", index+1))
		match := featureCardImage.FindStringSubmatch(evidence.Image)
		if match == nil {
			out = append(out, fmt.Sprintf("evidence %d must embed a PNG, JPEG or WebP image", index+1))
			continue
		}
		decoded, err := base64.StdEncoding.DecodeString(match[2])
		if err != nil || len(decoded) == 0 || len(decoded) > 1<<20 {
			out = append(out, fmt.Sprintf("evidence %d image must decode to 1 byte through 1 MiB", index+1))
			continue
		}
		config, format, err := image.DecodeConfig(bytes.NewReader(decoded))
		if err != nil || format != match[1] || config.Width <= 0 || config.Height <= 0 {
			out = append(out, fmt.Sprintf("evidence %d must be a readable %s image", index+1, match[1]))
			continue
		}
		if config.Width > pixelsLeft/config.Height {
			out = append(out, "crop the evidence to a combined 16 megapixels or less")
			break
		}
		pixelsLeft -= config.Width * config.Height
		if _, _, err := image.Decode(bytes.NewReader(decoded)); err != nil {
			out = append(out, fmt.Sprintf("evidence %d cannot be decoded; attach a complete image", index+1))
		}
	}
	keys := map[string]bool{}
	for _, option := range card.Options {
		keys[option.Key] = true
	}
	add(len(card.Options) == 2 && keys["keep"] && keys["drop"], "options must be exactly keep and drop")
	for _, option := range card.Options {
		add(strings.TrimSpace(option.Label) != "", "both choices need plain-language labels")
		add(strings.TrimSpace(option.Effect) != "", "both choices must explain what will happen")
		if option.Key == "keep" {
			add(containsOneOf(option.Effect, "restore", "retain", "keep"), "keep must say the feature will be restored or retained")
		}
		if option.Key == "drop" {
			add(containsOneOf(option.Effect, "delete", "remove"), "drop must say the code will be deleted or removed")
		}
	}
	add(card.Recommendation == "keep" || card.Recommendation == "drop", "recommendation must be keep or drop")
	add(strings.TrimSpace(card.RecommendationReason) != "", "recommendation_reason must explain the recommended choice")
	add(card.Status == "pending" || card.Status == "resolved", "status must be pending or resolved")
	add(card.Status != "pending" || card.Answer == "", "a pending card cannot claim an answer")
	add(card.Status != "resolved" || card.Answer == "keep" || card.Answer == "drop", "a resolved card must record keep or drop")
	for _, term := range card.Terms {
		add(strings.TrimSpace(term.Word) != "" && strings.TrimSpace(term.Meaning) != "", "each technical term needs a plain-language meaning")
	}
	if card.Schema == "research-feature-decision/v2" {
		add(strings.TrimSpace(card.Location.Component+card.Location.Source) != "" || strings.TrimSpace(card.Finding.Component+card.Finding.Source) != "", "location must name the component or source when available")
		add(featureBuildID.MatchString(card.Finding.Version), "finding.version must be a full sha256 identity")
		add(featureBuildID.MatchString(card.Finding.BeforeBuild) && featureBuildID.MatchString(card.Finding.AfterBuild), "finding must bind full measured before_build and after_build identities")
		add(card.Finding.BeforeBuild != card.Finding.AfterBuild, "before_build and after_build must differ")
		add(strings.TrimSpace(card.Finding.Kind) != "", "finding.kind must name the served feature or component type")
		add(card.SubjectKey == featureCardSubjectKey(card), "subject_key must bind this card and finding version")
	}
	return out
}

func containsOneOf(value string, words ...string) bool {
	value = strings.ToLower(value)
	for _, word := range words {
		if strings.Contains(value, word) {
			return true
		}
	}
	return false
}
