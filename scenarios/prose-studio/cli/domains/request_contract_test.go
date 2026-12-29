package domains

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestStudioBriefWireContract(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		verb string
		want map[string]any
	}{
		{"implicit writing", []string{"A", "short", "letter"}, "write", map[string]any{"message": "A short letter"}},
		{"reused local brief", []string{"Revise", "--material-from", "previous", "--situation", "email"}, "write", map[string]any{"message": "Revise", "materialFrom": "previous", "localOnly": true, "situation": "email"}},
		{"revision defaults", []string{"Shorten", "--revision-of", "previous", "--passage", "the second paragraph"}, "write", map[string]any{"message": "Shorten", "revisionOf": "previous", "count": 1, "version": 1, "passage": "the second paragraph"}},
		{"manual revision", []string{"save", "--revision-of", "previous", "--version", "2", "--draft", "Edited"}, "save", map[string]any{"message": "", "revisionOf": "previous", "count": 1, "version": 2, "draft": "Edited"}},
		{"preview JSON", []string{"preview", "--request-json", `{"message":"Task","count":2}`}, "preview", map[string]any{"message": "Task", "count": float64(2), "preview": true}},
		{"explicit public question", []string{"Task", "--research-query", "Question"}, "write", map[string]any{"message": "Task", "research": true, "researchQuery": "Question"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var o studioOptions
			require.NoError(t, o.parse(tc.args))
			body, err := o.requestBody()
			require.NoError(t, err)
			require.Equal(t, tc.verb, o.verb)
			require.Equal(t, tc.want, body)
		})
	}
}

func TestInvalidInputsStayLocal(t *testing.T) {
	for _, args := range [][]string{
		{"preview", "--request-json", "null"},
		{"--request-json", `{"message":"Task"}`, "--id", "ignored"},
		{"history", "--material-from", "unrelated"},
		{"review", "-", "--detector", "example"},
		{"review", "-", "--wait", "--detector", "example", "--consent-external"},
		{"export", "-", "--out", "draft.pdf", "--wait"},
	} {
		require.Error(t, runStudioCommand(nil, args), args)
	}
}

func TestDeskReadAndWatch(t *testing.T) {
	for _, tc := range []struct {
		args []string
		path string
	}{
		{[]string{"request", "--request", "r", "--events"}, "/studio/requests/r"},
		{[]string{"versions", "--piece", "p"}, "/studio/pieces/p/versions"},
		{[]string{"open", "--piece", "p"}, "/studio/pieces/p"},
	} {
		c := new(recordedDesk)
		var out bytes.Buffer
		require.NoError(t, deskCommand(c, tc.args, &out))
		require.Equal(t, "GET", c.method)
		require.Equal(t, tc.path, c.path)
		require.Nil(t, c.body)
		require.Equal(t, "{\"status\":\"available\"}\n", out.String())
	}
}

func TestTrainingRouteAndObservation(t *testing.T) {
	var o trainingOptions
	require.NoError(t, o.parse("corpus", []string{"collection", "preview", "set", "batch", "--if-revision", "9"}))
	require.Equal(t, "POST", o.method)
	require.Equal(t, "/models/corpora/set/imports/batch/preview", o.path)
	require.Equal(t, "9", o.rev)
	var status trainingOptions
	require.NoError(t, status.parse("training", []string{"watch", "job", "--wait", "3m"}))
	require.Equal(t, 3*time.Minute, status.wait)
	require.EqualError(t, status.waitForJob([]byte(`{"state":"interrupted"}`), nil), "job interrupted")
}

func TestResumeRefusesInvalidPageOffset(t *testing.T) {
	x := xArchive{owner: "123", handle: "writer"}
	x.pages = append(x.pages, nil)
	state := archiveCheckpoint{Mode: "xArchive", Status: "partial", AuthorID: x.owner, Publication: x.handle, Revision: 1, PageLimit: 1, Pages: -1}
	require.Error(t, x.resume(state, "1"))
}
