package prose

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type revisionEditorialNotes map[string]string

func loadRevisionEditorialNotes(path string) (revisionEditorialNotes, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseRevisionEditorialNotes(raw)
}

func parseRevisionEditorialNotes(raw []byte) (revisionEditorialNotes, error) {
	var notes revisionEditorialNotes
	if err := json.Unmarshal(raw, &notes); err != nil {
		return nil, err
	}
	if notes == nil {
		return nil, &revisionNotesError{"revision notes must be a JSON object mapping case IDs to notes"}
	}
	if len(notes) == 0 {
		return nil, &revisionNotesError{"revision notes must request at least one case"}
	}
	for id, note := range notes {
		if strings.TrimSpace(id) == "" {
			return nil, &revisionNotesError{"revision notes contain an empty case ID"}
		}
		if strings.TrimSpace(note) == "" {
			return nil, &revisionNotesError{"revision notes contain an empty note"}
		}
	}
	return notes, nil
}

type revisionNotesError struct {
	message string
}

func (e *revisionNotesError) Error() string { return e.message }

func selectRevisionCases(cases []audienceCaseOutput, notes revisionEditorialNotes) ([]audienceCaseOutput, error) {
	if len(notes) == 0 {
		return nil, &revisionNotesError{"revision notes must request at least one case"}
	}
	present := make(map[string]bool, len(cases))
	rejected := make(map[string]bool, len(cases))
	for _, co := range cases {
		present[co.ID] = true
		for _, draft := range co.Drafts {
			if !draft.Accepted {
				rejected[co.ID] = true
				break
			}
		}
	}
	var missing, noRejected []string
	for id := range notes {
		if !present[id] {
			missing = append(missing, id)
			continue
		}
		if !rejected[id] {
			noRejected = append(noRejected, id)
		}
	}
	sort.Strings(missing)
	sort.Strings(noRejected)
	if len(missing) > 0 {
		return nil, &revisionNotesError{"requested revision cases are not in the input receipt: " + strings.Join(missing, ", ")}
	}
	if len(noRejected) > 0 {
		return nil, &revisionNotesError{"requested revision cases have no rejected drafts: " + strings.Join(noRejected, ", ")}
	}
	selected := make([]audienceCaseOutput, 0, len(notes))
	for _, co := range cases {
		if _, ok := notes[co.ID]; ok {
			selected = append(selected, co)
		}
	}
	return selected, nil
}

func verifyRevisionCaseSelection(notes revisionEditorialNotes, cases []revisionCaseOutput) error {
	if len(notes) == 0 {
		return &revisionNotesError{"revision notes must request at least one case"}
	}
	ran := make(map[string]bool, len(cases))
	for _, co := range cases {
		ran[co.ID] = true
	}
	var missing, unexpected []string
	for id := range notes {
		if !ran[id] {
			missing = append(missing, id)
		}
	}
	for id := range ran {
		if _, ok := notes[id]; !ok {
			unexpected = append(unexpected, id)
		}
	}
	sort.Strings(missing)
	sort.Strings(unexpected)
	if len(missing) > 0 {
		return &revisionNotesError{"requested revision cases did not run: " + strings.Join(missing, ", ")}
	}
	if len(unexpected) > 0 {
		return &revisionNotesError{"unrequested revision cases ran: " + strings.Join(unexpected, ", ")}
	}
	return nil
}

func TestParseRevisionEditorialNotes(t *testing.T) {
	const verbatim = "  Keep the voice.\nDo not trim this note.  "
	notes, err := parseRevisionEditorialNotes([]byte(`{"case-a": ` + mustJSONString(t, verbatim) + `, "case-b": "Tighten the close."}`))
	require.NoError(t, err)
	require.Equal(t, revisionEditorialNotes{"case-a": verbatim, "case-b": "Tighten the close."}, notes)

	path := t.TempDir() + "/notes.json"
	require.NoError(t, os.WriteFile(path, []byte(`{"case-a": "From file."}`), 0o600))
	loaded, err := loadRevisionEditorialNotes(path)
	require.NoError(t, err)
	require.Equal(t, revisionEditorialNotes{"case-a": "From file."}, loaded)

	invalid := []string{
		``,
		`null`,
		`[]`,
		`{}`,
		`{"": "note"}`,
		`{"case-a": "   "}`,
		`{"case-a": 12}`,
		`{"case-a": "TOP-SECRET-NOTE"`,
	}
	for _, raw := range invalid {
		_, err := parseRevisionEditorialNotes([]byte(raw))
		require.Error(t, err)
		require.NotContains(t, err.Error(), "TOP-SECRET-NOTE")
	}
}

func TestSelectRevisionCases(t *testing.T) {
	cases := []audienceCaseOutput{
		{ID: "a", Drafts: []audienceDraftOutput{{Version: 1, Accepted: false}, {Version: 2, Accepted: true}}},
		{ID: "b", Drafts: []audienceDraftOutput{{Version: 1, Accepted: false}}},
		{ID: "c", Drafts: []audienceDraftOutput{{Version: 1, Accepted: true}}},
		{ID: "d"},
	}
	notes := revisionEditorialNotes{"b": "note b", "a": "note a"}
	selected, err := selectRevisionCases(cases, notes)
	require.NoError(t, err)
	require.Equal(t, []audienceCaseOutput{cases[0], cases[1]}, selected)
	require.Len(t, cases, 4, "selection must not mutate the receipt cases")

	_, err = selectRevisionCases(cases, revisionEditorialNotes{"a": "note", "missing": "another"})
	require.ErrorContains(t, err, "missing")
	require.NotContains(t, err.Error(), "another")

	_, err = selectRevisionCases(cases, revisionEditorialNotes{"c": "accepted only"})
	require.ErrorContains(t, err, "no rejected drafts")
	require.NotContains(t, err.Error(), "accepted only")

	_, err = selectRevisionCases(cases, revisionEditorialNotes{"d": "no drafts"})
	require.ErrorContains(t, err, "no rejected drafts")

	_, err = selectRevisionCases(cases, revisionEditorialNotes{})
	require.Error(t, err)
}

func TestVerifyRevisionCaseSelection(t *testing.T) {
	notes := revisionEditorialNotes{"a": "note a", "b": "note b"}
	require.NoError(t, verifyRevisionCaseSelection(notes, []revisionCaseOutput{{ID: "a"}, {ID: "b"}}))
	require.NoError(t, verifyRevisionCaseSelection(notes, []revisionCaseOutput{{ID: "a"}, {ID: "b"}, {ID: "a"}}))

	err := verifyRevisionCaseSelection(notes, []revisionCaseOutput{{ID: "a"}})
	require.ErrorContains(t, err, "b")
	require.NotContains(t, err.Error(), "note b")

	err = verifyRevisionCaseSelection(notes, []revisionCaseOutput{{ID: "a"}, {ID: "b"}, {ID: "c"}})
	require.ErrorContains(t, err, "c")
	require.NotContains(t, err.Error(), "note")

	require.Error(t, verifyRevisionCaseSelection(revisionEditorialNotes{}, []revisionCaseOutput{{ID: "a"}}))
}

func TestRevisionEditorialFeedbackWithNotes(t *testing.T) {
	c := audienceCase{
		Message:  "Brief text",
		Evidence: []audienceEvidence{{Path: "docs/source.md", Excerpt: "Source excerpt"}},
	}
	reasons := []string{"missing requirement: value"}

	withoutNote := revisionEditorialFeedback(c, reasons, "")
	require.Equal(t, "Revise the draft to fix every failed requirement below. Use only the original brief and the supplied source. Keep what already works, stay in the same medium and format, and do not invent facts, users, metrics, offers, links or claims.\n\n"+
		"Original brief:\nBrief text\n\n"+
		"Supplied source:\n[docs/source.md] Source excerpt\n\n"+
		"Failed requirements:\n- Add explicit content that satisfies the missing requirement: value.\n\n"+
		"Return one complete revised draft.", withoutNote)
	require.NotContains(t, withoutNote, "User feedback (verbatim):")

	note := "  Editor: sharpen the opening.\nKeep the claim exactly as written.  "
	withNote := revisionEditorialFeedback(c, reasons, note)
	require.Contains(t, withNote, "Use the original brief, the supplied source and the user feedback below.")
	require.Contains(t, withNote, "Original brief:\nBrief text\n\nUser feedback (verbatim):\n"+note+"\n\nSupplied source:\n[docs/source.md] Source excerpt")
	require.Contains(t, withNote, "Failed requirements:\n- Add explicit content that satisfies the missing requirement: value.")
	require.Equal(t, 1, strings.Count(withNote, note))
}

func mustJSONString(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return string(raw)
}
