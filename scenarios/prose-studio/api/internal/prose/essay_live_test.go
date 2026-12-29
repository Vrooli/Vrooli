package prose

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Hold the sources fixed to distinguish writing failures from search failures.
// A passing receipt check still needs a reader to examine each attribution.
func TestLocalResearchEssay(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_EDITORIAL_TEST") != "1" {
		t.Skip("opt in to local model execution")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	const one = "https://github.com/stanford-oval/storm"
	const two = "https://aclanthology.org/2023.emnlp-main.398/"
	ctx := t.Context()
	r, err := studio.Submit(ctx, Brief{
		Message:   "Write a 750–1050 word research essay for the Prose Studio team. Does finding multiple perspectives establish that an essay's cited claims are supported? Design a repeatable experiment for comparing our research and writing process. Address the strongest objection. Cite both sources by number in the text and include their exact URLs at the end. Propose a study, never invent results.",
		Context:   "[1] STORM uses simulated conversations with different perspectives to gather information before outlining and writing. " + one + "\n[2] ALCE evaluates citation quality separately from fluency and correctness. " + two,
		LocalOnly: true, Model: "write.default", Situation: "research-essay", Count: 1, Mode: "agent",
	}, false)
	require.NoError(t, err)
	require.NoError(t, studio.next(ctx))
	r, err = studio.Run(ctx, r.ID)
	require.NoError(t, err)
	if r.Status != "done" {
		t.Log(r.Drafts)
	}
	require.Equal(t, "done", r.Status, r.Error)
	require.Len(t, r.Drafts, 1)
	body := r.Drafts[0]
	t.Log(r.Model, body)
	require.Len(t, r.Grounding, 1)
	require.NotEmpty(t, r.Grounding[0])
	require.NotRegexp(t, "(?i)(?:the lack of correlation|(?:our|the) (?:results|findings|data) (?:show|indicate|suggest|confirm)|we (?:found|observed|measured) that)", body)
	require.NotRegexp(t, escapedBreak, body)
	for _, s := range []string{one, two, "STORM", "ALCE"} {
		require.Contains(t, body, s)
	}
	require.Equal(t, 2, strings.Count(body, "https://"))
	for _, s := range []string{"[1]", "[2]"} {
		require.GreaterOrEqual(t, strings.Count(body, s), 2)
	}
}

// The repair may add analysis but must preserve the bibliography and
// every character after the insertion point, including the final newline.
func TestArgumentExpansionBeforeClosing(t *testing.T) {
	service, _ := newTestService(t)
	g := &lengthWriter{sizes: []int{92}}
	service.gateway = g
	const tail = "## Conclusion\n\nCheck the comparison.\n\n## References\n\n[1] https://example.org/doc\n"
	intro := strings.Repeat("observation ", 430) + "\n\n"
	r := Run{Request: Brief{Message: "500 to 600 words", LocalOnly: true}, Situation: &Situation{ID: "research-essay"}, Drafts: []string{intro + tail}}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{}))
	require.True(t, strings.HasSuffix(r.Drafts[0], tail))
	require.Equal(t, 430, strings.Count(r.Drafts[0], "observation"))
	require.Equal(t, 1, strings.Count(r.Drafts[0], "https://"))
}

func TestEchoedEssayLineBreak(t *testing.T) {
	r := Run{Situation: &Situation{ID: "research-essay"}}
	raw := "Unverifiable.\\n\n\nNext paragraph."
	require.Equal(t, "Unverifiable.\n\nNext paragraph.", r.cleanEssayBreaks(raw))
	r.Request.Draft = raw
	require.Equal(t, raw, r.cleanEssayBreaks(raw))
}

func TestExpansionDoesNotRequestASecondManuscript(t *testing.T) {
	r := Run{Situation: &Situation{ID: "research-essay", NamedDraft: true}}
	for _, name := range []string{"develop argument", "explain example"} {
		req, named := r.writingRequest(name, "write.default", "Expand", "context", 1, nil)
		require.True(t, named)
		require.Contains(t, req.Instruction, "only the new passage")
		require.NotContains(t, req.Instruction, completeDraftContract)
	}
}

func TestEssayDoesNotRestartAnInterruptedParagraph(t *testing.T) {
	const repeated = "The same number of reviewers could read each version if"
	const intro = "Keep the experiment paired."
	raw := intro + " " + repeated + "\n\n" + repeated + " titles were hidden.\\n* Alternate the order."
	r := Run{Situation: &Situation{ID: "research-essay"}}
	require.Equal(t, intro+"\n\n"+repeated+" titles were hidden.\n* Alternate the order.", r.cleanEssayBreaks(raw))
	r.Request.Draft = raw
	require.Equal(t, raw, r.cleanEssayBreaks(raw))
}
