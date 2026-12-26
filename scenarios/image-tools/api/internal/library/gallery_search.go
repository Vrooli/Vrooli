package library

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Capture dates are indexed strings. The final four-digit year has no valid
// upper bound, since a five-digit year would sort before it in SQLite.
func (q *galleryQuery) captureWindow(start time.Time, months int) {
	q.where(captureSQL+">=?", start.Format(timestampFormat))
	if end := start.AddDate(0, months, 0); end.Year() <= 9999 {
		q.where(captureSQL+"<?", end.Format(timestampFormat))
	}
}

func (q *galleryQuery) calendar(year, month int) {
	switch {
	case year > 0 && month > 0:
		q.captureWindow(time.Date(year, time.Month(month), 1, 0, 0, 0, 0, time.UTC), 1)
	case year > 0:
		q.captureWindow(time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC), 12)
	case month > 0:
		q.where("substr("+captureSQL+",6,2)=?", fmt.Sprintf("%02d", month))
	}
}

var seasons = map[string]time.Month{"spring": time.March, "summer": time.June, "autumn": time.September, "winter": time.December}
var connective = map[string]bool{"at": true, "the": true, "in": true, "on": true, "with": true, "and": true}

func (q *galleryQuery) phrase(first, second string, now time.Time) bool {
	if first == "made" && second == "here" {
		q.where(`json_extract(a.facts_json,'$."picture.made"') NOT IN ('taken','unknown')`)
		return true
	}
	month, ok := seasons[second]
	if first != "last" || !ok {
		return false
	}
	start := time.Date(now.Year(), month, 1, 0, 0, 0, 0, time.UTC)
	if start.AddDate(0, 3, 0).After(now) {
		start = start.AddDate(-1, 0, 0)
	}
	q.captureWindow(start, 3)
	return true
}

func (f *StructuralAssetFilter) dateWord(word string) bool {
	if year, err := strconv.Atoi(word); err == nil && len(word) == 4 && year >= 1800 && year <= 2200 {
		f.Year = year
		return true
	}
	for _, layout := range []string{"January", "Jan"} {
		if month, err := time.Parse(layout, word); err == nil {
			f.Month = int(month.Month())
			return true
		}
	}
	return false
}

// Quoted prefixes let people search punctuation and FTS keywords as text.
// Match special phrases at word boundaries so "made hereafter" stays text.
func (q *galleryQuery) search(raw string, f *StructuralAssetFilter, now time.Time) {
	words := strings.FieldsFunc(strings.ToLower(raw), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	})
	var terms []string
	for i := 0; i < len(words); i++ {
		word := words[i]
		if i+1 < len(words) && q.phrase(word, words[i+1], now) {
			i++
			continue
		}
		if len(words) > 1 && connective[word] || f.dateWord(word) {
			continue
		}
		terms = append(terms, `"`+word+`"*`)
	}
	if len(terms) > 0 {
		q.where("a.seq IN (SELECT rowid FROM photo_search WHERE photo_search MATCH ?)", strings.Join(terms, " AND "))
	}
}
