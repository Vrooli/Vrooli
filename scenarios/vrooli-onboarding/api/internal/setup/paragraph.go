package setup

import (
	"regexp"
	"strings"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
)

var marked = regexp.MustCompile(`\{([a-z-]+)\}`)

// Paragraph writes sentences with marked parts. A sentence whose marked part has
// no rule is left out, so what is left always reads as whole sentences. A rule
// that nobody can change here becomes plain words.
func Paragraph(sentences []string, rules map[string]*setupv1.Rule) (pieces []*setupv1.Piece, used map[string]bool) {
	used = map[string]bool{}
	text := func(more string) {
		if last := len(pieces) - 1; last >= 0 && pieces[last].GetRuleId() == "" {
			pieces[last] = &setupv1.Piece{Piece: &setupv1.Piece_Text{Text: pieces[last].GetText() + more}}
		} else if more != "" {
			pieces = append(pieces, &setupv1.Piece{Piece: &setupv1.Piece_Text{Text: more}})
		}
	}
	for _, sentence := range sentences {
		if !whole(sentence, rules) {
			continue
		}
		if len(pieces) > 0 {
			text(" ")
		}
		at := 0
		for _, match := range marked.FindAllStringSubmatchIndex(sentence, -1) {
			text(sentence[at:match[0]])
			rule := rules[sentence[match[2]:match[3]]]
			if len(rule.GetChoices()) == 0 && rule.GetHref() == "" {
				text(rule.GetLabel())
			} else {
				pieces = append(pieces, &setupv1.Piece{Piece: &setupv1.Piece_RuleId{RuleId: rule.GetId()}})
			}
			used[rule.GetId()] = true
			at = match[1]
		}
		text(sentence[at:])
	}
	return pieces, used
}

func whole(sentence string, rules map[string]*setupv1.Rule) bool {
	for _, match := range marked.FindAllStringSubmatch(sentence, -1) {
		if rules[match[1]] == nil {
			return false
		}
	}
	return true
}

// Read says a paragraph the way a person reads it.
func Read(pieces []*setupv1.Piece, rules []*setupv1.Rule) string {
	var said strings.Builder
	for _, piece := range pieces {
		if id := piece.GetRuleId(); id != "" {
			for _, rule := range rules {
				if rule.GetId() == id {
					said.WriteString(rule.GetLabel())
				}
			}
			continue
		}
		said.WriteString(piece.GetText())
	}
	return said.String()
}
