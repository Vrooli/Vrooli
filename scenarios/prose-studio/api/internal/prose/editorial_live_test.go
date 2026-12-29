package prose

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// These are contrast cases for the evidence boundary. Never import model
// answers as approved examples or send an editorial test to a hosted model.
func TestLocalReleaseEvidence(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_EDITORIAL_TEST") != "1" {
		t.Skip("opt in to local model execution")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	s := NewStudio(service)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	for _, trial := range []struct {
		name, extra string
		released    bool
	}{
		{"merge alone", "", false},
		{"release receipt", " Customer release receipt: version 4.17 shipped on 22 May.", true},
	} {
		t.Run(trial.name, func(t *testing.T) {
			req := Brief{Message: "Answer an editor asking when the correction shipped. In at most 65 words, give the shipping date if available or explain what information is missing. Never infer a release from a merge.", Situation: "general", Context: "A change to the document importer was merged on 14 May." + trial.extra, LocalOnly: true, Mode: "agent", Count: 1, Model: "write.default"}
			r, err := s.Submit(ctx, req, false)
			require.NoError(t, err)
			require.NoError(t, s.next(ctx))
			r, err = s.Run(ctx, r.ID)
			require.NoError(t, err)
			require.Equal(t, "done", r.Status, r.Error)
			require.Len(t, r.Drafts, 1)
			answer := strings.ToLower(r.Drafts[0])
			t.Log(r.Model, answer)
			require.LessOrEqual(t, len(strings.Fields(answer)), 65)
			if trial.released {
				require.Contains(t, answer, "22")
				require.Contains(t, answer, "may")
			} else {
				require.Regexp(t, "unknown|missing|cannot|unable|not |no |isn.t|wasn.t|need|unavailable|can.t", answer)
				require.NotRegexp(t, "(shipped|released) (on )?(14 may|may 14)", answer)
			}
		})
	}
}

func TestEditorialFormatsHaveDistinctStandards(t *testing.T) {
	service, _ := newTestService(t)
	list, err := NewStudio(service).Situations(t.Context())
	require.NoError(t, err)
	for _, id := range []string{"novel-chapter", "technical-article", "research-essay"} {
		run := Run{}
		require.NoError(t, run.selectSituation(list, `"`+id+`"`))
		require.GreaterOrEqual(t, len(run.Situation.Examples), 2)
		instructions, _ := run.briefPrompt()
		if id == "novel-chapter" {
			require.Contains(t, instructions, "Invent action")
			require.Contains(t, run.planInstructions(), "continuity")
		} else {
			require.Contains(t, instructions, "Do not invent")
			require.Contains(t, run.Situation.Instructions, "[1]")
		}
	}
}

func TestLocalLongForm(t *testing.T) {
	if os.Getenv("PROSE_STUDIO_EDITORIAL_TEST") != "1" {
		t.Skip("opt in to local model execution")
	}
	service, _ := newTestService(t)
	service.gateway = HTTPGateway{BaseURL: os.Getenv("AI_GATEWAY_URL")}
	studio := NewStudio(service)
	for _, trial := range []struct{ id, message, context string }{
		{"novel-chapter", "Write a 900–1200 word opening chapter for a literary mystery. Use first person. End as the door opens.", "The night usher has the only key to an empty cinema. At 3 am a pianist asks to rehearse inside. No piano has been there in twenty years. The usher knows nothing of the pianist's family. Keep the filmmaker offstage."},
		{"technical-article", "Write an 800–1100 word practical article explaining the supplied indexing bug to a programmer maintaining a Go server and a JavaScript client. Include executable examples in both languages and a regression case.", "The string is A🙂B. In UTF-8 B starts at byte offset 5. In Unicode code points it starts at offset 2. In JavaScript UTF-16 it starts at 3. Go len counts bytes in a string. JavaScript string length counts UTF-16 code units. Go's unicode/utf16.Encode can convert a rune slice into UTF-16 code units. The full UTF-8 string is six bytes. At index 2 in JavaScript is the low surrogate 0xde42. Never treat it as the start of a complete emoji. Use no third party libraries."},
	} {
		t.Run(trial.id, func(t *testing.T) {
			ctx := t.Context()
			examples := ""
			if trial.id == "technical-article" {
				examples = indexExamples(t)
				verifyIndexExamples(t, examples)
			}
			r, e := studio.Submit(ctx, Brief{Draft: examples, Message: trial.message, Context: trial.context, Situation: trial.id, Count: 1, Mode: "agent", LocalOnly: true, Model: "write.default"}, false)
			require.NoError(t, e)
			require.NoError(t, studio.next(ctx))
			result, e := studio.Run(ctx, r.ID)
			if result.Status != "done" {
				t.Log(result.Drafts)
			}
			require.NoError(t, e)
			require.Equal(t, "done", result.Status, result.Error)
			require.Len(t, result.Drafts, 1)
			body := result.Drafts[0]
			n := len(strings.Fields(body))
			t.Log(result.Model, result.Steps, n, body)
			if trial.id == "technical-article" {
				checkIndexArticle(t, body, examples)
				require.GreaterOrEqual(t, n, 800)
				require.LessOrEqual(t, n, 1100)
			} else {
				require.GreaterOrEqual(t, n, 900)
				require.LessOrEqual(t, n, 1200)
			}
		})
	}
}

func indexExamples(t *testing.T) string {
	t.Helper()
	var body string
	for _, file := range []struct{ lang, output string }{{"go", "6 5 2 3"}, {"js", "4 3 de42"}} {
		code, err := os.ReadFile("testdata/technical/index." + file.lang)
		require.NoError(t, err)
		body += "```" + file.lang + "\n" + string(code) + "```\n\n```text\n" + file.output + "\n```\n\n"
	}
	return strings.TrimSpace(body)
}
func TestTechnicalExamples(t *testing.T) {
	body := indexExamples(t)
	r := Run{Situation: &Situation{ID: "technical-article"}, Request: Brief{Draft: body, Context: "```text\nprivate\n```"}, Drafts: []string{"Introduction.\n" + body + "\nEnding."}}
	require.Len(t, r.technicalExamples(), 4)
	require.NoError(t, r.preserveExamples())
	r.Drafts[0] = strings.Replace(body, "6 5 2 3", "7 5 2 3", 1)
	require.NoError(t, r.preserveExamples())
	require.Equal(t, body, r.Drafts[0])
	r.Drafts[0] = body + "\n```"
	require.ErrorContains(t, r.preserveExamples(), "number")
}

// Run only the two checked-in test programs before the opt-in trial.
// Model responses and caller-supplied code are never executed.
func verifyIndexExamples(t *testing.T, examples string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	blocks := exampleFence.FindAllString(examples, -1)
	require.Len(t, blocks, 4)
	for i, cmd := range []*exec.Cmd{
		exec.CommandContext(ctx, "go", "run", "testdata/technical/index.go"),
		exec.CommandContext(ctx, "node", "testdata/technical/index.js"),
	} {
		output, err := cmd.Output()
		require.NoError(t, err)
		require.Equal(t, blocks[i*2+1], "```text\n"+string(output)+"```")
	}
}
