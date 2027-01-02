package prosedetect

import (
	"bytes"
	"compress/gzip"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// FeatureVersion is the frozen identity of the feature set below. A calibration
// records the version it was fit against; if a feature formula changes, the
// version must change and every fitted calibration is invalidated on purpose.
// features_golden_test.json pins the exact values so a change here fails loudly
// instead of silently drifting a shipped calibration.
//
// The feature math is self-contained on purpose. A detector must not inherit a
// dependency's live contract: the numbers here are frozen per FeatureVersion,
// so adding a module dependency (and the transitive replace it forces on every
// consumer) is not worth the coupling.
const FeatureVersion = "prosedetect-features/v1"

// featureNames is the ordered, closed feature set of FeatureVersion.
var featureNames = []string{
	"mean_sentence_len",
	"sentence_len_cv",
	"compression_ratio",
	"type_token_ratio",
	"mattr50",
	"self_repetition",
	"distinct2",
	"slop_rate",
	"hedge_rate",
	"contraction_rate",
	"list_marker_rate",
	"long_word_rate",
	"function_word_rate",
	"repeated_opener_rate",
}

// Feature is one named scalar reading.
type Feature struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

// FeatureVector is every reading for one text, in the frozen order.
type FeatureVector struct {
	Version   string    `json:"version"`
	Words     int       `json:"words"`
	Sentences int       `json:"sentences"`
	Features  []Feature `json:"features"`
}

// Value returns a feature by name.
func (v FeatureVector) Value(name string) (float64, bool) {
	for _, feature := range v.Features {
		if feature.Name == name {
			return feature.Value, true
		}
	}
	return 0, false
}

// Names returns the frozen feature names in order.
func Names() []string { return append([]string(nil), featureNames...) }

// Features computes the versioned feature vector for a text. It is pure and
// deterministic: the same bytes always produce the same vector.
func Features(text string) FeatureVector {
	wordTokens := words(text)
	wordCount := len(wordTokens)
	sentences := sentenceList(text)
	lengths := sentenceWordLengths(text)

	mean := 0.0
	cv := 0.0
	if len(lengths) > 0 {
		mean = float64(wordCount) / float64(len(lengths))
		if mean > 0 {
			cv = math.Sqrt(variance(lengths)) / mean
		}
	}

	values := map[string]float64{
		"mean_sentence_len":    mean,
		"sentence_len_cv":      cv,
		"compression_ratio":    compressionRatio(text),
		"type_token_ratio":     ratio(float64(uniqueStrings(wordTokens)), float64(wordCount)),
		"mattr50":              mattr(wordTokens, 50),
		"self_repetition":      selfRepetition(wordTokens),
		"distinct2":            distinctN(wordTokens, 2),
		"slop_rate":            per100(countRE(slopRE, text), wordCount),
		"hedge_rate":           per100(countRE(hedgeRE, text), wordCount),
		"contraction_rate":     per100(countRE(contractionRE, text), wordCount),
		"list_marker_rate":     perSentence(len(listMarkerRE.FindAllString(text, -1)), len(sentences)),
		"long_word_rate":       per100(countLongWords(wordTokens, 8), wordCount),
		"function_word_rate":   per100(countFunctionWords(wordTokens), wordCount),
		"repeated_opener_rate": repeatedOpenerRate(sentences),
	}

	out := FeatureVector{Version: FeatureVersion, Words: wordCount, Sentences: len(sentences)}
	for _, name := range featureNames {
		out.Features = append(out.Features, Feature{Name: name, Value: round(values[name], 6)})
	}
	return out
}

func per100(count, words int) float64 {
	if words == 0 {
		return 0
	}
	return float64(count) * 100 / float64(words)
}

func perSentence(count, sentences int) float64 {
	if sentences == 0 {
		return 0
	}
	return float64(count) / float64(sentences)
}

func countRE(re *regexp.Regexp, text string) int { return len(re.FindAllString(strings.ToLower(text), -1)) }

func countLongWords(words []string, minLen int) int {
	count := 0
	for _, word := range words {
		if len([]rune(word)) >= minLen {
			count++
		}
	}
	return count
}

func countFunctionWords(words []string) int {
	count := 0
	for _, word := range words {
		if functionWords[word] {
			count++
		}
	}
	return count
}

// repeatedOpenerRate is the share of sentences whose first word already opened
// an earlier sentence. Formulaic AI prose reopens with the same connectors.
func repeatedOpenerRate(sentences []string) float64 {
	if len(sentences) < 2 {
		return 0
	}
	seen := map[string]bool{}
	repeated := 0
	for _, sentence := range sentences {
		opener := firstWord(sentence)
		if opener == "" {
			continue
		}
		if seen[opener] {
			repeated++
		}
		seen[opener] = true
	}
	return float64(repeated) / float64(len(sentences))
}

func firstWord(sentence string) string {
	for _, field := range strings.Fields(sentence) {
		cleaned := strings.TrimFunc(field, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
		})
		if cleaned != "" {
			return strings.ToLower(cleaned)
		}
	}
	return ""
}

// words returns lowercased word tokens: letters, digits and the apostrophe.
func words(text string) []string {
	var out []string
	start := -1
	for i, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
			if start < 0 {
				start = i
			}
			continue
		}
		if start >= 0 {
			out = append(out, strings.ToLower(text[start:i]))
			start = -1
		}
	}
	if start >= 0 {
		out = append(out, strings.ToLower(text[start:]))
	}
	return out
}

// sentenceList splits a text into non-empty sentences on the terminators below.
func sentenceList(text string) []string {
	var out []string
	for _, part := range sentenceSplitRE.Split(text, -1) {
		if strings.TrimSpace(part) != "" {
			out = append(out, part)
		}
	}
	return out
}

// sentenceWordLengths counts alphanumeric characters per sentence, the same
// cadence proxy the detector has always used.
func sentenceWordLengths(text string) []int {
	lengths := []int{}
	count := 0
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			count++
		}
		if r == '.' || r == '!' || r == '?' || r == '。' || r == '！' || r == '？' {
			if count > 0 {
				lengths = append(lengths, count)
				count = 0
			}
		}
	}
	if count > 0 {
		lengths = append(lengths, count)
	}
	return lengths
}

func variance(xs []int) float64 {
	if len(xs) == 0 {
		return 0
	}
	var mean float64
	for _, x := range xs {
		mean += float64(x)
	}
	mean /= float64(len(xs))
	var sum float64
	for _, x := range xs {
		d := float64(x) - mean
		sum += d * d
	}
	return sum / float64(len(xs))
}

func compressionRatio(text string) float64 {
	if text == "" {
		return 0
	}
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	_, _ = writer.Write([]byte(text))
	_ = writer.Close()
	return ratio(float64(buffer.Len()), float64(len([]byte(text))))
}

func distinctN(tokens []string, n int) float64 {
	if len(tokens) < n {
		return 0
	}
	seen := map[string]struct{}{}
	for i := 0; i+n <= len(tokens); i++ {
		seen[strings.Join(tokens[i:i+n], " ")] = struct{}{}
	}
	return ratio(float64(len(seen)), float64(len(tokens)-n+1))
}

func selfRepetition(tokens []string) float64 {
	if len(tokens) < 2 {
		return 0
	}
	seen := map[string]struct{}{}
	repeated := 0
	for i := 0; i+2 <= len(tokens); i++ {
		key := strings.Join(tokens[i:i+2], " ")
		if _, ok := seen[key]; ok {
			repeated++
		} else {
			seen[key] = struct{}{}
		}
	}
	return ratio(float64(repeated), float64(len(tokens)-1))
}

func mattr(tokens []string, window int) float64 {
	if len(tokens) == 0 {
		return 0
	}
	if len(tokens) < window {
		return ratio(float64(uniqueStrings(tokens)), float64(len(tokens)))
	}
	var total float64
	for i := 0; i+window <= len(tokens); i++ {
		total += ratio(float64(uniqueStrings(tokens[i:i+window])), float64(window))
	}
	return total / float64(len(tokens)-window+1)
}

func uniqueStrings(tokens []string) int {
	seen := map[string]struct{}{}
	for _, token := range tokens {
		seen[token] = struct{}{}
	}
	return len(seen)
}

func ratio(a, b float64) float64 {
	if b == 0 {
		return 0
	}
	return a / b
}

func round(value float64, places int) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0
	}
	factor := math.Pow(10, float64(places))
	return math.Round(value*factor) / factor
}
