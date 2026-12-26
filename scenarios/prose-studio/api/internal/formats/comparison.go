package formats

import (
	"iter"
	"strings"
)

// Compare visible tokens in order. Line wrapping, page boundaries and
// standalone list markers can change when the same document is rendered.
type draftComparison struct {
	Matches  bool   `json:"matches"`
	Position int    `json:"position,omitempty"`
	Draft    string `json:"draft,omitempty"`
	Reader   string `json:"reader,omitempty"`
}

func readerWords(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for word := range strings.FieldsSeq(text) {
			if word != "•" && !yield(word) {
				return
			}
		}
	}
}

func compareDraft(draft, reader string) *draftComparison {
	next, stop := iter.Pull(readerWords(reader))
	defer stop()
	i := 1
	for expected := range readerWords(ReaderText(draft)) {
		actual, _ := next()
		if actual != expected {
			return &draftComparison{Position: i, Draft: excerptWord(expected), Reader: excerptWord(actual)}
		}
		i++
	}
	if extra, ok := next(); ok {
		return &draftComparison{Position: i, Reader: excerptWord(extra)}
	}
	return &draftComparison{Matches: true}
}

func excerptWord(word string) string {
	for i := range word {
		if i >= 160 {
			return word[:i] + "…"
		}
	}
	return word
}
