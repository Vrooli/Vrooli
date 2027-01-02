package main

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// titleWords capitalizes the first letter of each punctuation-delimited word.
func titleWords(value string) string {
	var output strings.Builder
	output.Grow(len(value))
	startWord := true
	for len(value) > 0 {
		r, size := utf8.DecodeRuneInString(value)
		value = value[size:]
		if startWord && unicode.IsLetter(r) {
			r = unicode.ToTitle(r)
		}
		output.WriteRune(r)
		startWord = unicode.IsPunct(r) || unicode.IsSpace(r)
	}
	return output.String()
}
