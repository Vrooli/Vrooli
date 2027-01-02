package prose

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Specific to the two checked-in programs. These catch known mistakes without
// pretending to validate arbitrary user claims or executing generated code.
var indexMistakes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(?:string is a byte slice|base64 encoded string|only (?:strip|remove)s? the first byte|resulting in "🙂B"|unique characters \(runes\)|3 for ['" ]*🙂)`),
	regexp.MustCompile(`(?i)\b(three|3)[ -]+bytes?\b`),
	regexp.MustCompile(`(?i)(low surrogate.{0,32}d83d|high surrogate.{0,32}de42|de42.{0,32}high surrogate)`),
	regexp.MustCompile(`(?i)\.slice\(5\)[^.\n]{0,105}\b(throws?|errors?|exceptions?|undefined)\b`),
	regexp.MustCompile(`(?i)\b(emoji|🙂).{0,35}(one|1|three|3)[ -]+(utf-16 )?code units?\b`),
}

func invalidIndexClaim(text string) string {
	text = exampleFence.ReplaceAllString(text, "")
	text = strings.NewReplacer("*", "", "`", "", "_", "").Replace(text)
	for _, test := range indexMistakes {
		if claim := test.FindString(text); claim != "" {
			return claim
		}
	}
	return ""
}

func checkIndexArticle(t *testing.T, body, examples string) {
	t.Helper()
	require.Equal(t, exampleFence.FindAllString(examples, -1), exampleFence.FindAllString(body, -1), "keep the checked-in programs and console output byte-for-byte")
	require.Empty(t, invalidIndexClaim(body))
	text := strings.ToLower(exampleFence.ReplaceAllString(body, ""))
	require.Contains(t, text, "low surrogate")
	require.Contains(t, text, "utf16.encode")
	require.Contains(t, text, "slice(")
	require.Contains(t, text, "utf-16")
	require.Contains(t, text, "utf-8")
	require.Regexp(t, `(four|4)[ -]+(utf-8 )?bytes?`, strings.ReplaceAll(text, "*", ""))
	require.NotContains(t, text, `\n\n`)
}

func TestTechnicalClaimRegressions(t *testing.T) {
	for _, bad := range []string{
		"Because 🙂 is encoded as three bytes in UTF-8, it occupies positions 1, 2, and 3.",
		"The emoji occupies **3 bytes**. Total length: 6 bytes.",
		".slice(5) on a length-4 JS string returns an empty string or errors.",
		"At index 2 is a high surrogate 0xde42.",
		"Go's string is a byte slice.",
		"The Go backend would only strip the first byte of the UTF-8 sequence.",
		"Slices at index 3, resulting in \"🙂B\".",
		"6 bytes (1 for 'A', 3 for '🙂', and 1 for 'B').",
	} {
		require.NotEmpty(t, invalidIndexClaim(bad), bad)
	}
	require.Empty(t, invalidIndexClaim("The four bytes encode one code point. JavaScript sees two code units. Unit 2 is a low surrogate, 0xde42."))
}

func TestTechnicalReviewIsLocalAndSourceBound(t *testing.T) {
	service, g := newTestService(t)
	s := NewStudio(service)
	r := &Run{Request: Brief{Mode: "agent", Message: "Explain the cache eviction.", Context: "The read returned 12 records, not 12 pages."}, Situation: &Situation{ID: "technical-article", NamedDraft: true}, Drafts: []string{"The read returned 12 pages."}}
	prompt := writingPrompt{role: "write.default", input: "unverified plan about disk pressure"}
	for _, mode := range []struct {
		local   bool
		mode    string
		passage *string
	}{{false, "agent", nil}, {true, "completion", nil}, {true, "agent", new(string)}} {
		r.Request.LocalOnly, r.Request.Mode, r.Request.Passage = mode.local, mode.mode, mode.passage
		require.NoError(t, s.checkTechnicalClaims(t.Context(), r, &prompt, "original voice references"))
		require.Empty(t, g.calls)
	}
	r.Request.Passage = nil
	require.NoError(t, s.checkTechnicalClaims(t.Context(), r, &prompt, "original voice references"))
	require.Len(t, g.calls, 1)
	q := g.calls[0]
	require.Equal(t, "local_only", q.Locality)
	require.Empty(t, q.SchemaJSON)
	require.Contains(t, q.Query, "12 records")
	require.Contains(t, q.Query, "returned 12 pages")
	require.NotContains(t, q.Query, "disk pressure")
	require.Contains(t, prompt.input, "original voice references")
	require.NotContains(t, prompt.input, "disk pressure")
	require.NotContains(t, q.Query, "original voice references")
	require.Contains(t, prompt.input, "never evidence")
	require.Equal(t, "The read returned 12 pages.", r.Drafts[0])
}

func TestLengthRepairDoesNotEchoExistingExplanation(t *testing.T) {
	old := "Subtract the number of completed requests from the number received during the same period to count the outstanding requests."
	require.True(t, repeatsExplanation(old, "Inspect the log.\n"+strings.Replace(old, "requests from", "requests, from", 1)+"\nNow try again."))
	require.False(t, repeatsExplanation(old, "If the log begins after the first request, the counts will not cover the same period. Reset both counters before replaying the test."))
}

func TestTechnicalFenceIdentity(t *testing.T) {
	const one = "```text\n10 ms\n```"
	const two = "```text\n8 ms\n```"
	r := Run{Situation: &Situation{ID: "technical-article"}, Request: Brief{Draft: one + "\n" + two}}
	_, err := r.withExamples(two + "\n" + one)
	require.ErrorContains(t, err, "order")
	_, err = r.withExamples(strings.Replace(one, "text", "go", 1) + "\n" + two)
	require.ErrorContains(t, err, "language")
	restored, err := r.withExamples("Cold read.\n" + one + "\nWarm read.\n" + two)
	require.NoError(t, err)
	require.Equal(t, "Cold read.\n"+one+"\nWarm read.\n"+two, restored)
}

func TestLiteralMeasurementsComeOnlyFromReaderCode(t *testing.T) {
	r := Run{Request: Brief{Message: "Compare Unicode offsets.", Draft: "```go\nconst name = \"é界𐐷\"\n```\n```text\n\"ß\"\n```", Context: "```js\nconst token = 'Å'\n```"}, Situation: &Situation{ID: "technical-article"}}
	got := r.withExampleEvidence("source")
	require.Contains(t, got, "2 + 3 + 4 = 9 UTF-8 bytes, 3 code points, 4 UTF-16 code units")
	require.Contains(t, got, "U+10437")
	require.Contains(t, got, "byte offset 5")
	require.Contains(t, got, "Unit 3 is inside it (low surrogate 0xdc37)")
	require.NotContains(t, got, "U+00DF")
	require.NotContains(t, got, "U+00C5")
	require.Empty(t, measuredLiterals(`var literal = "é\u0099"`))
	require.Empty(t, measuredLiterals(`let value = "plain"`))
	r.Request.Message = "Explain naming conventions."
	require.Equal(t, "source", r.withExampleEvidence("source"))
	r.Request.Message = "Compare UTF-16 positions."
	r.Request.Passage = new(string)
	require.Equal(t, "source", r.withExampleEvidence("source"))
}

func TestLiteralMeasurementBudgetAndDecomposedText(t *testing.T) {
	r := Run{Request: Brief{Message: "Compare UTF-8 lengths.", Draft: "```js\nconst a = ['é','é','é','界','ß']\n```"}, Situation: &Situation{ID: "technical-article"}}
	notes := r.withExampleEvidence("source")
	require.Equal(t, 1, strings.Count(notes, "U+0301"))
	require.Contains(t, notes, "1 + 2 = 3 UTF-8 bytes, 2 code points, 2 UTF-16 code units")
	require.Contains(t, notes, "U+00E9")
	require.Contains(t, notes, "U+754C")
	require.NotContains(t, notes, "U+00DF")
}

func TestContractWalkthroughNeedsAPairAndAnAssertion(t *testing.T) {
	r := Run{Request: Brief{Message: "Explain this data exchange between the client and server.", Draft: indexExamples(t)}, Situation: &Situation{ID: "technical-article"}}
	require.True(t, r.contractExamples())
	r.Request.Message = "Compare two tutorials."
	require.False(t, r.contractExamples())
	r.Request.Message = "Explain this data exchange between the consumer and producer."
	r.Request.Draft = strings.ReplaceAll(r.Request.Draft, "throw", "return")
	require.False(t, r.contractExamples())
	r.Request.Draft = "```js\nassert(x)\n```"
	require.False(t, r.contractExamples())
}

func TestContractReviewMatchesObservedFieldsWithoutAssumingIdentity(t *testing.T) {
	const pair = "```go\nfmt.Println(total, count)\n```\n```text\n100 29\n```\n```js\nassert(items.length === 29)\n```\n```text\n29 1\n```"
	r := Run{Request: Brief{Message: "Explain the producer and consumer.", Draft: pair, LocalOnly: true, Mode: "agent"}, Situation: &Situation{ID: "technical-article"}}
	require.True(t, r.plainContractReview())
	note := r.contractReview()
	require.Contains(t, note, "assert(items.length === 29)")
	require.Contains(t, note, "field 2 of the first output against field 1")
	require.Contains(t, note, "Equal numbers alone prove nothing")
	r.Request.RevisionOf = "existing-article"
	require.False(t, r.plainContractReview())
}

func TestContractReviewKeepsGeneratedSuggestionsAwayFromPrimaryEvidence(t *testing.T) {
	service, _ := newTestService(t)
	g := &namedDraftGateway{}
	service.gateway = g
	r := &Run{Request: Brief{Message: "Explain the exchange between the producer and consumer.", Draft: indexExamples(t), Context: "fixture receipt", LocalOnly: true, Mode: "agent"}, Situation: &Situation{ID: "technical-article", NamedDraft: true}, Drafts: []string{"unverified candidate"}}
	s := NewStudio(service)
	prompt := writingPrompt{role: "write.default", input: "unverified plan"}
	require.NoError(t, s.checkTechnicalClaims(t.Context(), r, &prompt, "source for the writer"))
	require.NoError(t, s.reviewDrafts(t.Context(), r, &prompt))
	require.Len(t, g.calls, 2)
	review := g.calls[1]
	require.NotContains(t, review.Query, "unverified plan")
	require.Contains(t, review.Query, "unverified candidate")
	require.Contains(t, review.Query, "fixture receipt")
	require.Contains(t, review.Query, "text.slice(start)")
	require.NotContains(t, review.Instruction, "text.slice(start)")
	require.Equal(t, "local_only", review.Locality)
	require.Contains(t, review.SchemaJSON, "completeDraft")
}

func TestContractExpansionRetainsWalkthroughAndConclusion(t *testing.T) {
	service, _ := newTestService(t)
	g := &namedDraftGateway{}
	service.gateway = g
	r := &Run{Request: Brief{Message: "Explain the client and server contract.", Draft: indexExamples(t), LocalOnly: true, Mode: "agent"}, Situation: &Situation{ID: "technical-article", NamedDraft: true}}
	body := r.Request.Draft + "\n\nRead the values.\n\nRun both checks."
	expanded, err := NewStudio(service).explainExample(t.Context(), r, writingPrompt{role: "write.default", input: "unverified plan"}, body, 220)
	require.NoError(t, err)
	require.Equal(t, r.Request.Draft+"\n\nRead the values.\n\nFirst complete draft.\n\nRun both checks.", expanded)
	require.Len(t, g.calls, 1)
	require.NotContains(t, g.calls[0].Query, "unverified plan")
	require.Contains(t, g.calls[0].Query, "text.slice(start)")
	require.NotContains(t, g.calls[0].Instruction, "text.slice(start)")
}

func TestTechnicalLayoutPreservesProgramEscapes(t *testing.T) {
	const sample = "```text\nSample.\\n\n\nNext.\n```"
	r := Run{Request: Brief{Draft: sample}, Situation: &Situation{ID: "technical-article"}}
	out, err := r.withExamples(sample)
	require.NoError(t, err)
	require.Equal(t, sample, out)
	r.Request.Draft = indexExamples(t)
	out, err = r.withExamples("Check the field.\\n\n\n" + r.Request.Draft + "\n\nUse `\\n` here.")
	require.NoError(t, err)
	require.Equal(t, "Check the field.\n\n"+r.Request.Draft+"\n\nUse `\\n` here.", out)
}
