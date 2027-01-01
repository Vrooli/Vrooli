package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const technicalSourcedBody = `### Managing Manuscript State Transitions in Local Drafts

When maintaining local drafting workflows, you must distinguish an ` + "`accepted`" + ` event, a ` + "`checkpoint`" + ` and an ` + "`assembled`" + ` manuscript. An ` + "`accepted`" + ` event reports the saved revision, including on replay. A ` + "`checkpoint`" + ` means the limit was reached. Only ` + "`assembled`" + ` confirms a complete ordered snapshot. Read each signal as a separate report about the revision and the manuscript instead of treating any server response as proof that the book is complete.

#### Handling Timeouts and Retries

A timeout leaves the server request running. To resume after a lost response or timeout, repeat the same command with the original key and plan. Keeping the original key connects the replay to the existing project state. The saved revision and the server request both matter while the operation remains in progress.

` + "`prose-studio write manuscript --plan \"$PLAN\" --key \"$BOOK_KEY\" --out \"$NEW_FILE\"`" + `

An ` + "`accepted`" + ` event on replay reports the saved revision for that operation. A ` + "`checkpoint`" + ` means the limit was reached during the operation.

#### Handling Revised Plans

When a plan needs correction, keep the original project and use a new key for the revised plan so the corrected plan does not overwrite the earlier work. The original project remains the shared container for the manuscript.

#### Execution and Verification

Before telling a writer the book is complete, confirm the evidence for the entire manuscript:

* The saved revision has an ` + "`accepted`" + ` event.
* The limit did not reach a ` + "`checkpoint`" + `.
* The final status is ` + "`assembled`" + ` for a complete ordered snapshot.

Use this checklist after the command finishes and after any replay of the same command so the final state reflects the entire book before any writer receives it complete.`

const technicalSourcedContext = "An `accepted` event reports the saved revision, including on replay. A `checkpoint` means the limit was reached. Only `assembled` confirms a complete ordered snapshot. Repeat the same command with the original key and plan. A timeout leaves the server request running. Plan needs correction: Keep the original project and use a new key for the revised plan. `prose-studio write manuscript --plan \"$PLAN\" --key \"$BOOK_KEY\" --out \"$NEW_FILE\"`"

const technicalSourcedBrief = "Write a practical technical article of roughly 500 words for developers maintaining local drafting workflows. Explain how to distinguish an accepted event, a checkpoint and an assembled manuscript; how to resume after a lost response or timeout using the original key and plan; and why a revised plan needs a new key while keeping the original project. Include the supported resume command and a short bulleted checklist of evidence to confirm the entire book is complete before telling a writer it is done."

func technicalSourcedAdditions() []string {
	return []string{
		"An `accepted` event reports the saved revision, including on replay, so a reader can match the returned revision to the earlier attempt. A `checkpoint` means the limit was reached during the operation, not that the manuscript is finished. Only `assembled` confirms a complete ordered snapshot for the whole book. Treat these three reports as separate signals so a saved revision is not mistaken for a completed manuscript, and use each signal to decide whether another command is needed.",
		"After a lost response or timeout, the request may still be running with the original key and plan. Repeat the same command with the original key and plan instead of starting a new operation. Run `prose-studio write manuscript` with the `--plan`, `--key` and `--out` flags using the original plan, key and output file to reconnect to that request. The original key lets the server match the saved revision with the replay, while a new operation would not connect to the existing manuscript state.",
		"Where a plan needs correction, preserve the original project and assign a new key to the revised plan. The revised plan carries the corrected instructions while the original project keeps its existing manuscript state and saved revisions. Before telling a writer the book is complete, inspect the saved revision for an `accepted` event, confirm the limit did not reach a `checkpoint`, and check that the final status is `assembled` for a complete ordered snapshot of the whole book.",
	}
}

func TestTechnicalArticleTargetedAdditionsReachRangeWithoutRewrites(t *testing.T) {
	service, _ := newTestService(t)
	additions := technicalSourcedAdditions()
	replies := make([]string, 0, len(additions))
	for _, addition := range additions {
		replies = append(replies, jsonDraft(addition))
	}
	g := &expansionWriter{replies: replies}
	service.gateway = g
	body := technicalSourcedBody
	require.Equal(t, 280, len(strings.Fields(body)))
	r := Run{
		Request:   Brief{Message: technicalSourcedBrief, Context: technicalSourcedContext, LocalOnly: true},
		Situation: &Situation{ID: "technical-article", NamedDraft: true},
		Drafts:    []string{body},
	}
	require.NoError(t, NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default", input: "unverified plan must not become evidence"}))
	got := r.Drafts[0]
	count := len(strings.Fields(got))
	require.GreaterOrEqual(t, count, 450)
	require.LessOrEqual(t, count, 550)
	require.Len(t, g.calls, 3)
	facts := []string{
		"An `accepted` event reports the saved revision, including on replay.",
		"A timeout leaves the server request running.",
		"`prose-studio write manuscript --plan \"$PLAN\" --key \"$BOOK_KEY\" --out \"$NEW_FILE\"`",
		"* The saved revision has an `accepted` event.",
		"* The limit did not reach a `checkpoint`.",
		"* The final status is `assembled` for a complete ordered snapshot.",
	}
	for _, fact := range facts {
		require.Contains(t, got, fact)
	}
	for _, addition := range additions {
		require.Equal(t, 1, strings.Count(got, strings.TrimSpace(addition)))
	}
	require.Equal(t, 1, strings.Count(got, "#### Handling Timeouts and Retries"))
	require.Equal(t, 1, strings.Count(got, "#### Execution and Verification"))
	for i, call := range g.calls {
		require.Equal(t, "local_only", call.Locality)
		require.NotContains(t, call.Instruction, "Rewrite the complete piece")
		require.NotContains(t, call.Query, "unverified plan")
		if i == 0 {
			require.Contains(t, call.Instruction, "Aim for 74 words")
			require.Contains(t, call.Instruction, "Develop the existing section")
		}
	}
}

func TestTechnicalTargetedExpansionTargetsSingleHeadingParagraphs(t *testing.T) {
	body := "### Managing Manuscript State Transitions\n\n" +
		"An `accepted` event reports the saved revision, including on replay. A `checkpoint` means the limit was reached during the operation.\n\n" +
		"A timeout leaves the server request running. Repeat the same command with the original key and plan to resume the operation.\n\n" +
		"`prose-studio write manuscript --plan \"$PLAN\" --key \"$BOOK_KEY\" --out \"$NEW_FILE\"`\n\n" +
		"Before telling a writer the book is complete, confirm the checklist:\n\n* The final status is `assembled`.\n"
	targets := technicalSectionTargets(body)
	require.GreaterOrEqual(t, len(targets), 2)
	for _, target := range targets {
		require.NotEqual(t, len(body), target.Point)
		require.False(t, strings.HasPrefix(strings.TrimSpace(body[target.Point:]), "* "))
	}
	require.NotEmpty(t, technicalParagraphTargets(body, nil))
}

func TestTechnicalTargetedExpansionStopsOnFillerAndPreservesBody(t *testing.T) {
	service, _ := newTestService(t)
	filler := "In summary, " + strings.Repeat("vague filler ", 60)
	g := &expansionWriter{replies: []string{filler, filler, filler, filler}}
	service.gateway = g
	body := technicalSourcedBody
	require.Equal(t, 280, len(strings.Fields(body)))
	r := Run{
		Request:   Brief{Message: technicalSourcedBrief, Context: technicalSourcedContext, LocalOnly: true},
		Situation: &Situation{ID: "technical-article"},
		Drafts:    []string{body},
	}
	err := NewStudio(service).checkLength(t.Context(), &r, writingPrompt{role: "write.default"})
	require.ErrorContains(t, err, "received 280 words, requested 450–550")
	require.Equal(t, body, r.Drafts[0])
	require.Len(t, g.calls, 2)
	for _, call := range g.calls {
		require.Equal(t, "local_only", call.Locality)
		require.NotContains(t, call.Instruction, "Rewrite the complete piece")
	}
	rejected := false
	for _, event := range r.LengthRepair.Events {
		if event.Kind == "expand" && event.Outcome == "rejected" && strings.Contains(event.Reason, "generic filler") {
			rejected = true
		}
	}
	require.True(t, rejected)
}
