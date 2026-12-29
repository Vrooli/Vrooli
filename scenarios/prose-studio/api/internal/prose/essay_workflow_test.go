package prose

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEssayCleansEscapedParagraphBreaks(t *testing.T) {
	r := Run{Situation: &Situation{ID: "research-essay"}}
	raw := "First claim.\\n\\nSecond claim.\\n\\n[1] Source https://example.org/one"
	require.Equal(t, "First claim.\n\nSecond claim.\n\n[1] Source https://example.org/one", r.cleanEssayBreaks(raw))
}

func TestEssayClosingIndexFindsBibliographyWithoutHeading(t *testing.T) {
	body := strings.Repeat("argument ", 40) + "\n\n[1] Source one https://example.org/one\n[2] Source two https://example.org/two\n"
	point := essayClosingIndex(body)
	require.Greater(t, point, len(body)/2)
	require.True(t, strings.HasPrefix(body[point:], "[1] "))
}

type argumentWriter struct {
	replies []string
	seen    []string
}

func (w *argumentWriter) Generate(_ context.Context, req GatewayRequest) ([]GatewayCandidate, error) {
	w.seen = append(w.seen, req.Instruction)
	next := w.replies[0]
	w.replies = w.replies[1:]
	return []GatewayCandidate{{Text: next}}, nil
}

func TestDevelopArgumentRetriesARejectedPassageAndPreservesBibliography(t *testing.T) {
	service, _ := newTestService(t)
	writer := &argumentWriter{replies: []string{
		"## Heading\n" + strings.Repeat("heading prose ", 20),
		strings.Repeat("new analysis ", 30),
	}}
	service.gateway = writer
	r := Run{Request: Brief{Message: "Write 500 to 600 words", LocalOnly: true}, Situation: &Situation{ID: "research-essay"}}
	body := strings.Repeat("argument ", 40) + "\n\n[1] Source one https://example.org/one\n"
	point := essayClosingIndex(body)
	require.GreaterOrEqual(t, point, 0)
	out, err := NewStudio(service).developArgument(t.Context(), &r, writingPrompt{role: "write.default", input: "[1] Source one"}, body, point, 80)
	require.NoError(t, err)
	require.Len(t, writer.seen, 2)
	require.Contains(t, writer.seen[1], "previous attempt was rejected")
	require.Contains(t, out, "new analysis")
	require.True(t, strings.HasSuffix(out, "\n\n[1] Source one https://example.org/one\n"))
}
