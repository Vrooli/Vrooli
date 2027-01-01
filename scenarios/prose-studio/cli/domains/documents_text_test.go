package domains

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDocumentOptionErrors(t *testing.T) {
	dir := t.TempDir()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"export", "-", "--out", filepath.Join(dir, "a.md"), "--clean"}, "--clean is only available for .txt export"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "a.pdf"), "--clean"}, "--clean is only available for .txt export"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "a.docx"), "--clean"}, "--clean is only available for .txt export"},
		{[]string{"inspect", filepath.Join(dir, "a.txt"), "--clean"}, "--clean is only available for .txt export"},
		{[]string{"inspect", filepath.Join(dir, "a.md"), "--clean"}, "--clean is only available for .txt export"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "a.rtf")}, "choose a .pdf, .docx, .txt or .md file"},
		{[]string{"inspect", filepath.Join(dir, "a.rtf")}, "choose a .pdf, .docx, .txt or .md file"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "b.txt"), "--wait"}, "--wait requires a run ID and a positive timeout"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "b.txt"), "--timeout", "5s"}, "use --timeout with --wait"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "b.txt"), "--version", "2"}, "choose an available draft number"},
		{[]string{"export", "-", "--out", filepath.Join(dir, "b.txt"), "--version", "2", "--clean"}, "choose an available draft number"},
	} {
		err := documentCommand(nil, tc.args[0], tc.args[1:])
		require.ErrorContains(t, err, tc.want, tc.args)
	}
}

func TestDocumentDocsExamplesParse(t *testing.T) {
	dir := t.TempDir()
	role := filepath.Join(dir, "role.txt")
	notes := filepath.Join(dir, "notes.txt")
	markdown := filepath.Join(dir, "draft.md")
	for _, tc := range []struct {
		verb   string
		args   []string
		format string
		clean  bool
		resume bool
	}{
		{"export", []string{"run-1", "--version", "2", "--wait", "--out", filepath.Join(dir, "letter.docx")}, ".docx", false, false},
		{"export", []string{"run-1", "--wait", "--out", filepath.Join(dir, "post.txt")}, ".txt", false, false},
		{"export", []string{"run-1", "--wait", "--out", filepath.Join(dir, "post-clean.txt"), "--clean"}, ".txt", true, false},
		{"export", []string{"-", "--out", filepath.Join(dir, "source.md")}, ".md", false, false},
		{"export", []string{"-", "--resume", "--out", filepath.Join(dir, "resume.pdf"), "--job-file", role}, ".pdf", false, true},
		{"inspect", []string{notes, "--json"}, ".txt", false, false},
		{"inspect", []string{markdown, "--json"}, ".md", false, false},
	} {
		o := documentOptions{verb: tc.verb}
		require.NoError(t, o.parse(tc.args), tc.args)
		require.Equal(t, tc.format, o.format, tc.args)
		require.Equal(t, tc.clean, o.clean, tc.args)
		if tc.verb == "export" {
			require.Equal(t, tc.resume, o.resume, tc.args)
		}
	}
}
