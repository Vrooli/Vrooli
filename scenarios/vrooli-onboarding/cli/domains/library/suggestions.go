package library

import (
	"regexp"
	"strings"

	"github.com/vrooli/cli-core/cliapp"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
)

// Paragraph writes the pieces as one text.
func Paragraph(pieces []*setupv1.Piece, rules []*setupv1.Rule) string {
	labels := map[string]string{}
	for _, rule := range rules {
		labels[rule.GetId()] = rule.GetLabel()
	}
	var text strings.Builder
	for _, piece := range pieces {
		if id := piece.GetRuleId(); id != "" {
			text.WriteString(labels[id])
		} else {
			text.WriteString(piece.GetText())
		}
	}
	return text.String()
}

var simpleArgument = regexp.MustCompile(`^[A-Za-z0-9_=@./-]+$`)

// Quote makes a choice containing spaces or shell punctuation one argument.
func Quote(value string) string {
	if simpleArgument.MatchString(value) {
		return value
	}
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

// TargetFlag keeps a suggested command on the same computer.
func TargetFlag(ctx cliapp.OperationContext) string {
	if id := Target(ctx); id != "local" {
		return " --target " + Quote(id)
	}
	return ""
}
