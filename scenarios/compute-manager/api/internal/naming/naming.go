// Package naming says what a computer is and where it stands, in the words of
// the person reading: "8 cores, 32 GB, RTX 4090 24 GB" in "Nuremberg,
// Germany". The words come from what the provider says about a size, never from
// a list of product names, and what is not known keeps the provider's own name.
package naming

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Machine is what a name is made of.
type Machine struct {
	Cores          float64
	MemoryBytes    int64
	GPUName        string
	GPUMemoryBytes int64
}

// Language is how to write for one reader.
type Language struct {
	words *words
	// digits replaces 0 to 9 where the reader's numbers are written otherwise.
	digits []rune
}

// English is for the command line and for records other apps keep.
var English = Language{words: &english}

// LanguageOf reads an Accept-Language value. Only its first tag counts, and its
// "-u-nu-" part says which digits the reader's pages use.
func LanguageOf(header string) Language {
	tag, _, _ := strings.Cut(header, ",")
	tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ";")
	out := English
	switch primary, _, _ := strings.Cut(tag, "-"); primary {
	case "ja":
		out.words = &japanese
	case "ar":
		out.words = &arabic
	}
	switch _, numbers, _ := strings.Cut(tag, "-nu-"); numbers {
	case "arab":
		out.digits = []rune("٠١٢٣٤٥٦٧٨٩٫")
	case "arabext":
		out.digits = []rune("۰۱۲۳۴۵۶۷۸۹٫")
	}
	return out
}

// Hardware is the name of a size. It is empty when the provider does not say
// how many cores or how much memory it has.
func (l Language) Hardware(m Machine) string {
	if m.Cores <= 0 || m.MemoryBytes <= 0 {
		return ""
	}
	parts := []string{l.words.cores(m.Cores, l.number(m.Cores)), l.bytes(m.MemoryBytes)}
	if card := l.card(m); card != "" {
		parts = append(parts, card)
	}
	return strings.Join(parts, l.words.separator)
}

var (
	howMany  = regexp.MustCompile(`^(\d+)x[ _]+(.+)$`)
	sizeTail = regexp.MustCompile(`(?i)[ _](\d+) ?gb?$`)
	vendor   = regexp.MustCompile(`(?i)^(nvidia[ _]+)?(geforce[ _]+)?`)
)

// card is the graphics card as the provider names it, without the maker, with
// the memory of one card.
func (l Language) card(m Machine) string {
	name, count := strings.TrimSpace(m.GPUName), int64(1)
	if found := howMany.FindStringSubmatch(name); found != nil {
		count, _ = strconv.ParseInt(found[1], 10, 64)
		name = found[2]
	}
	name = vendor.ReplaceAllString(name, "")
	if count <= 0 || name == "" {
		return ""
	}
	each := m.GPUMemoryBytes / count
	// "A100_80G" already says its memory, which is written below.
	if tail := sizeTail.FindStringSubmatch(name); tail != nil && tail[1] == strconv.FormatInt(each>>30, 10) {
		name = strings.TrimSuffix(name, tail[0])
	}
	name = strings.ReplaceAll(name, "_", " ")
	if name == strings.ToLower(name) {
		name = capitals(name)
	}
	name = l.words.isolate(name)
	if count > 1 {
		name = l.number(float64(count)) + "× " + name
	}
	if each > 0 {
		name += " " + l.bytes(each)
	}
	return name
}

// capitals writes a name a provider sends in small letters only: "rtx4000 ada"
// is "RTX4000 Ada".
func capitals(name string) string {
	all := strings.Fields(name)
	for i, word := range all {
		if len(word) <= 3 && word != "ada" || strings.ContainsFunc(word, unicode.IsDigit) {
			all[i] = strings.ToUpper(word)
		} else {
			all[i] = strings.ToUpper(word[:1]) + word[1:]
		}
	}
	return strings.Join(all, " ")
}

// bytes rounds as the pages do, so that a name and the page agree.
func (l Language) bytes(value int64) string {
	size := float64(value) / (1 << 30)
	switch {
	case size >= 1000:
		return l.number(math.Round(size/10.24)/100) + " " + l.words.terabytes
	case size >= 10:
		return l.number(math.Round(size)) + " " + l.words.gigabytes
	case size >= 0.1:
		return l.number(math.Round(size*10)/10) + " " + l.words.gigabytes
	}
	return l.number(math.Max(1, math.Round(size*1024))) + " " + l.words.megabytes
}

func (l Language) number(value float64) string {
	out := strconv.FormatFloat(math.Round(value*100)/100, 'f', -1, 64)
	if l.digits == nil {
		return out
	}
	return strings.Map(func(r rune) rune {
		if r == '.' {
			return l.digits[10]
		}
		return l.digits[r-'0']
	}, out)
}

// Plain takes out the marks that only keep right-to-left text in order, for a
// name that is kept as a record.
func Plain(name string) string {
	return strings.NewReplacer("\u2068", "", "\u2069", "").Replace(name)
}

// Given reports whether a name is one this package makes for this size, in any
// of its languages or digits.
func Given(name string, m Machine) bool {
	for _, header := range []string{"en", "ja", "ar", "ar-u-nu-arab", "ar-u-nu-arabext"} {
		if made := LanguageOf(header).Hardware(m); made != "" && Plain(made) == Plain(name) {
			return true
		}
	}
	return false
}
