package prose

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
)

// TestAudienceExternalWriting is the opt-in local bring-your-own-drafts loop.
// Environment variables select export or import; it uses no network, model or shell.
const audienceExternalCaseCount = 16

var audienceExternalTitles = map[string]string{
	"social-post-preview-refresh":         "Refresh Project Export Previews",
	"social-post-restore-versions":        "Restore Saved Project Versions",
	"ai-ugc-web-console-browser-approval": "Web Console Browser Approval Script",
	"ai-ugc-rewrite-decline":              "Declining a Rewrite Request",
	"hooks-web-console-file-editor":       "Web Console File Editor Hooks",
	"hooks-prose-plan-audit":              "Prose Plan Audit Hooks",
	"launch-video-web-console-editor":     "Web Console Editor Launch Film",
	"launch-video-browser-share":          "Shared Browser Launch Film",
	"directory-page-web-console-previews": "Web Console Previews Directory Entry",
	"directory-page-shipped-surfaces":     "Shipped Surfaces Directory Entry",
	"email-manuscript-timeout":            "Manuscript Timeout Support Email",
	"email-desk-rehearsal-upgrade":        "Writing Desk Rehearsal Upgrade Email",
	"reddit-restart-operation-id":         "Restart Operation ID Reddit Post",
	"social-test-genie-attachment":        "Test Genie Attachment Social Post",
	"technical-blog-resume-manuscript":    "Resuming a Manuscript After Interruption",
	"technical-blog-browser-consent":      "Browser Consent Technical Article",
}

type audienceExternalProject struct {
	Schema string                         `json:"schema"`
	Title  string                         `json:"title"`
	Format string                         `json:"format"`
	Pieces []audienceExternalProjectPiece `json:"pieces"`
}
type audienceExternalProjectPiece struct {
	Title  string `json:"title"`
	Format string `json:"format"`
	Text   string `json:"text"`
	Brief  string `json:"brief"`
	Source string `json:"source"`
}
type audienceExternalCaseReport struct {
	ID               string             `json:"id"`
	Title            string             `json:"title"`
	Format           string             `json:"format"`
	Audience         string             `json:"audience"`
	Medium           string             `json:"medium"`
	Brief            string             `json:"brief"`
	EvidencePaths    []string           `json:"evidencePaths"`
	Evidence         []audienceEvidence `json:"evidence"`
	Text             string             `json:"text"`
	Chars            int                `json:"chars"`
	Words            int                `json:"words"`
	EvaluatorStatus  string             `json:"evaluatorStatus"`
	RejectionReasons []string           `json:"rejectionReasons,omitempty"`
}
type audienceExternalReport struct {
	Version     int                          `json:"version"`
	GeneratedAt string                       `json:"generatedAt"`
	Label       string                       `json:"label"`
	Evaluator   string                       `json:"evaluator"`
	Cases       []audienceExternalCaseReport `json:"cases"`
	Summary     struct {
		Cases    int `json:"cases"`
		Passed   int `json:"passed"`
		Rejected int `json:"rejected"`
	} `json:"summary"`
}

func TestAudienceExternalWriting(t *testing.T) {
	exportDir := strings.TrimSpace(os.Getenv("PROSE_AUDIENCE_EXTERNAL_EXPORT_DIR"))
	importDir := strings.TrimSpace(os.Getenv("PROSE_AUDIENCE_EXTERNAL_IMPORT_DIR"))
	outDir := strings.TrimSpace(os.Getenv("PROSE_AUDIENCE_EXTERNAL_OUT_DIR"))
	if exportDir == "" && importDir == "" {
		t.Skip("optional local external-writing loop; set PROSE_AUDIENCE_EXTERNAL_EXPORT_DIR or PROSE_AUDIENCE_EXTERNAL_IMPORT_DIR and PROSE_AUDIENCE_EXTERNAL_OUT_DIR")
	}
	require.False(t, exportDir != "" && importDir != "", "set either PROSE_AUDIENCE_EXTERNAL_EXPORT_DIR or PROSE_AUDIENCE_EXTERNAL_IMPORT_DIR, not both")
	cases := audienceExternalCases(t)
	if exportDir != "" {
		require.Empty(t, outDir, "PROSE_AUDIENCE_EXTERNAL_OUT_DIR is only used when importing drafts")
		require.NoError(t, exportAudienceExternalAssignments(cases, exportDir))
		t.Logf("wrote %d standalone audience assignments to %s", len(cases), exportDir)
		return
	}
	require.NotEmpty(t, outDir, "PROSE_AUDIENCE_EXTERNAL_OUT_DIR is required when importing drafts")
	report, _, reportPath, projectPath, err := importAudienceExternalDrafts(cases, importDir, outDir)
	require.NoError(t, err, "import external drafts")
	t.Logf("private report: %s; portable project: %s", reportPath, projectPath)
	for _, c := range report.Cases {
		require.Equal(t, "passed", c.EvaluatorStatus, "draft %s rejected: %s; review %s", c.ID, strings.Join(c.RejectionReasons, "; "), reportPath)
	}
}
func audienceExternalCases(t *testing.T) []audienceCase {
	t.Helper()
	cases := audienceAcceptanceCases()
	require.NoError(t, validateAudienceCases(cases, audienceRepoRoot(t)))
	require.Len(t, cases, audienceExternalCaseCount, "external-writing contract expects sixteen audience cases")
	return cases
}
func audienceExternalAssignment(c audienceCase) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Audience: %s\nMedium: %s\nAssignment: %s\n\nEvidence:\n", strings.TrimSpace(c.Audience), strings.TrimSpace(c.Medium), strings.TrimSpace(c.Message))
	for _, e := range c.Evidence {
		fmt.Fprintf(&b, "\n%s\n%s\n", e.Path, e.Excerpt)
	}
	return b.String()
}
func prepareAudienceExternalDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("output directory is required")
	}
	info, err := os.Stat(dir)
	if os.IsNotExist(err) {
		err = os.MkdirAll(dir, 0o700)
	} else if err == nil && !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	if len(entries) != 0 {
		return fmt.Errorf("refusing to write into non-empty directory %s", dir)
	}
	return os.Chmod(dir, 0o700)
}
func writeAudienceExternalFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	if closeErr := f.Close(); writeErr != nil {
		return writeErr
	} else if closeErr != nil {
		return closeErr
	}
	return os.Chmod(path, 0o600)
}
func writeAudienceExternalJSON(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeAudienceExternalFile(path, append(raw, '\n'))
}
func exportAudienceExternalAssignments(cases []audienceCase, dir string) error {
	if len(cases) != audienceExternalCaseCount {
		return fmt.Errorf("expected %d cases, got %d", audienceExternalCaseCount, len(cases))
	}
	if err := prepareAudienceExternalDir(dir); err != nil {
		return err
	}
	for _, c := range cases {
		path := filepath.Join(dir, c.ID+".txt")
		if err := writeAudienceExternalFile(path, []byte(audienceExternalAssignment(c))); err != nil {
			return err
		}
	}
	return nil
}
func readAudienceExternalDraft(dir, name string) (string, error) {
	path := filepath.Join(dir, name)
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return "", fmt.Errorf("missing draft %s", name)
	}
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("draft %s is a directory", name)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(raw) {
		return "", fmt.Errorf("draft %s is not valid UTF-8", name)
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", fmt.Errorf("draft %s is empty", name)
	}
	return text, nil
}
func validateAudienceExternalImportDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("import directory is required")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	return nil
}
func readAudienceExternalDrafts(cases []audienceCase, dir string) (map[string]string, error) {
	if err := validateAudienceExternalImportDir(dir); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	expected := map[string]bool{}
	for _, c := range cases {
		expected[c.ID+".md"] = true
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".md") && !expected[entry.Name()] {
			return nil, fmt.Errorf("unexpected draft file %s; expected sixteen exact <id>.md files", entry.Name())
		}
	}
	drafts := make(map[string]string, len(cases))
	for _, c := range cases {
		text, err := readAudienceExternalDraft(dir, c.ID+".md")
		if err != nil {
			return nil, err
		}
		drafts[c.ID] = text
	}
	return drafts, nil
}
func buildAudienceExternalOutputs(cases []audienceCase, drafts map[string]string, now time.Time) (audienceExternalReport, audienceExternalProject) {
	report := audienceExternalReport{
		Version: 1, GeneratedAt: now.UTC().Format(time.RFC3339Nano),
		Label: "external", Evaluator: "local audience validator",
		Cases: make([]audienceExternalCaseReport, 0, len(cases)),
	}
	project := audienceExternalProject{
		Schema: "prose-studio/project-v1", Title: "External Writing Review", Format: "Essay",
		Pieces: make([]audienceExternalProjectPiece, 0, len(cases)),
	}
	for _, c := range cases {
		text := drafts[c.ID]
		reasons := validateAudienceDraft(c, text)
		status := "passed"
		if len(reasons) > 0 {
			status, report.Summary.Rejected = "rejected", report.Summary.Rejected+1
		} else {
			report.Summary.Passed++
		}
		title := audienceExternalTitles[c.ID]
		report.Cases = append(report.Cases, audienceExternalCaseReport{
			ID: c.ID, Title: title, Format: c.Situation, Audience: c.Audience, Medium: c.Medium,
			Brief: c.Message, EvidencePaths: audienceEvidencePaths(c), Evidence: c.Evidence,
			Text: text, Chars: utf8.RuneCountInString(text), Words: len(strings.Fields(text)),
			EvaluatorStatus: status, RejectionReasons: reasons,
		})
		project.Pieces = append(project.Pieces, audienceExternalProjectPiece{
			Title: title, Format: c.Situation, Text: text, Brief: c.Message, Source: audienceCaseContext(c),
		})
	}
	report.Summary.Cases = len(cases)
	return report, project
}
func importAudienceExternalDrafts(cases []audienceCase, importDir, outDir string) (report audienceExternalReport, project audienceExternalProject, reportPath, projectPath string, err error) {
	if len(cases) != audienceExternalCaseCount {
		return report, project, reportPath, projectPath, fmt.Errorf("expected %d cases, got %d", audienceExternalCaseCount, len(cases))
	}
	drafts, err := readAudienceExternalDrafts(cases, importDir)
	if err != nil {
		return report, project, reportPath, projectPath, err
	}
	if err = prepareAudienceExternalDir(outDir); err != nil {
		return report, project, reportPath, projectPath, err
	}
	report, project = buildAudienceExternalOutputs(cases, drafts, time.Now())
	reportPath = filepath.Join(outDir, "audience-external-report.json")
	projectPath = filepath.Join(outDir, "audience-external.prose.json")
	if err = writeAudienceExternalJSON(reportPath, report); err != nil {
		return report, project, reportPath, projectPath, err
	}
	if err = writeAudienceExternalJSON(projectPath, project); err != nil {
		return report, project, reportPath, projectPath, err
	}
	return report, project, reportPath, projectPath, nil
}
func audienceExternalSampleDrafts(t *testing.T) map[string]string {
	t.Helper()
	samples, err := loadAudienceSamples()
	require.NoError(t, err)
	drafts := map[string]string{}
	for _, sample := range samples {
		drafts[sample.CaseID] = sample.Text
	}
	return drafts
}
func writeAudienceExternalDraftDir(t *testing.T, dir string, drafts map[string]string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o700))
	for id, text := range drafts {
		require.NoError(t, os.WriteFile(filepath.Join(dir, id+".md"), []byte(text+"\n"), 0o600))
	}
}
func requireNoAudienceExternalReviewKeys(t *testing.T, value any) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, nested := range typed {
			switch strings.ToLower(key) {
			case "ready", "model", "gateway", "accepted", "status":
				t.Fatalf("report must use the neutral external label and separate evaluatorStatus, found key %q", key)
			}
			requireNoAudienceExternalReviewKeys(t, nested)
		}
	case []any:
		for _, item := range typed {
			requireNoAudienceExternalReviewKeys(t, item)
		}
	}
}

func TestAudienceExternalAssignmentExport(t *testing.T) {
	cases := audienceExternalCases(t)
	dir := filepath.Join(t.TempDir(), "assignments")
	require.NoError(t, exportAudienceExternalAssignments(cases, dir))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, audienceExternalCaseCount)
	for _, c := range cases {
		raw, err := os.ReadFile(filepath.Join(dir, c.ID+".txt"))
		require.NoError(t, err)
		content := string(raw)
		require.Contains(t, content, "Audience: "+c.Audience)
		require.Contains(t, content, "Medium: "+c.Medium)
		require.Contains(t, content, "Assignment: "+c.Message)
		for _, evidence := range c.Evidence {
			require.Contains(t, content, evidence.Path)
			require.Contains(t, content, evidence.Excerpt)
		}
		for _, forbidden := range []string{"(?i)", "requirements", "forbidden", "minWords", "maxWords", "Situation:", "openrouter", "deepseek", "TestIndependentCopy"} {
			require.NotContains(t, content, forbidden, c.ID)
		}
		if len(c.Needs) > 0 {
			require.NotContains(t, content, c.Needs[0].Any[0], c.ID)
		}
		if len(c.Forbids) > 0 {
			require.NotContains(t, content, c.Forbids[0].Pattern, c.ID)
		}
	}
	firstPath := filepath.Join(dir, cases[0].ID+".txt")
	before, err := os.ReadFile(firstPath)
	require.NoError(t, err)
	require.Error(t, exportAudienceExternalAssignments(cases, dir), "must refuse to overwrite or mix into existing work")
	after, err := os.ReadFile(firstPath)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestAudienceExternalImportReportAndProject(t *testing.T) {
	cases := audienceExternalCases(t)
	samples := audienceExternalSampleDrafts(t)
	require.Len(t, samples, audienceExternalCaseCount)
	importDir := filepath.Join(t.TempDir(), "drafts")
	writeAudienceExternalDraftDir(t, importDir, samples)
	outDir := filepath.Join(t.TempDir(), "review")
	report, project, reportPath, projectPath, err := importAudienceExternalDrafts(cases, importDir, outDir)
	require.NoError(t, err)
	require.Equal(t, "external", report.Label)
	require.Equal(t, "local audience validator", report.Evaluator)
	require.Equal(t, audienceExternalCaseCount, report.Summary.Passed)
	require.Zero(t, report.Summary.Rejected)
	reportRaw, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var genericReport any
	require.NoError(t, json.Unmarshal(reportRaw, &genericReport))
	requireNoAudienceExternalReviewKeys(t, genericReport)
	for _, c := range report.Cases {
		require.Equal(t, "passed", c.EvaluatorStatus)
	}
	projectRaw, err := os.ReadFile(projectPath)
	require.NoError(t, err)
	var genericProject map[string]any
	require.NoError(t, json.Unmarshal(projectRaw, &genericProject))
	require.ElementsMatch(t, []string{"schema", "title", "format", "pieces"}, slices.Collect(maps.Keys(genericProject)))
	require.Equal(t, "prose-studio/project-v1", genericProject["schema"])
	require.Equal(t, project, mustDecodeProject(t, projectRaw))
	require.Len(t, project.Pieces, audienceExternalCaseCount)
	for i, c := range cases {
		piece := project.Pieces[i]
		require.Equal(t, audienceExternalTitles[c.ID], piece.Title)
		require.Contains(t, piece.Title, " ")
		require.True(t, unicode.IsUpper([]rune(piece.Title)[0]), piece.Title)
		require.Equal(t, c.Situation, piece.Format)
		require.Equal(t, strings.TrimSpace(samples[c.ID]), piece.Text)
		require.Equal(t, c.Message, piece.Brief)
		require.Equal(t, audienceCaseContext(c), piece.Source)
		for _, evidence := range c.Evidence {
			require.Contains(t, piece.Source, "["+evidence.Path+"] "+evidence.Excerpt)
		}
	}
}
func requireAudienceExternalReject(t *testing.T, cases []audienceCase, dir, want string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	_, _, _, _, err := importAudienceExternalDrafts(cases, dir, out)
	require.Error(t, err)
	require.Contains(t, err.Error(), want)
	_, statErr := os.Stat(out)
	require.True(t, os.IsNotExist(statErr), "invalid input must fail before creating outputs")
}

func TestAudienceExternalImportRejectsMissingEmptyAndSavesRejectedReport(t *testing.T) {
	cases := audienceExternalCases(t)
	samples := audienceExternalSampleDrafts(t)
	missing := maps.Clone(samples)
	delete(missing, cases[len(cases)-1].ID)
	missingDir := filepath.Join(t.TempDir(), "missing")
	writeAudienceExternalDraftDir(t, missingDir, missing)
	requireAudienceExternalReject(t, cases, missingDir, "missing")
	empty := maps.Clone(samples)
	empty[cases[0].ID] = "  \n\t "
	emptyDir := filepath.Join(t.TempDir(), "empty")
	writeAudienceExternalDraftDir(t, emptyDir, empty)
	requireAudienceExternalReject(t, cases, emptyDir, "empty")
	extraDir := filepath.Join(t.TempDir(), "extra")
	writeAudienceExternalDraftDir(t, extraDir, samples)
	require.NoError(t, os.WriteFile(filepath.Join(extraDir, "notes.md"), []byte("extra"), 0o600))
	requireAudienceExternalReject(t, cases, extraDir, "unexpected draft file")
	rejected := maps.Clone(samples)
	rejectedCase := cases[0]
	rejectedText := "Too short."
	rejected[rejectedCase.ID] = rejectedText
	rejectedDir := filepath.Join(t.TempDir(), "rejected")
	writeAudienceExternalDraftDir(t, rejectedDir, rejected)
	rejectedOut := filepath.Join(t.TempDir(), "rejected-out")
	report, project, reportPath, projectPath, err := importAudienceExternalDrafts(cases, rejectedDir, rejectedOut)
	require.NoError(t, err, "rejections are evaluator results, not import failures")
	require.Equal(t, 1, report.Summary.Rejected)
	require.Equal(t, audienceExternalCaseCount-1, report.Summary.Passed)
	require.FileExists(t, projectPath)
	rejectedReport := report.Cases[0]
	require.Equal(t, "rejected", rejectedReport.EvaluatorStatus)
	require.Equal(t, validateAudienceDraft(rejectedCase, rejectedText), rejectedReport.RejectionReasons)
	require.Equal(t, rejectedText, project.Pieces[0].Text)
	require.Equal(t, rejectedCase.Situation, project.Pieces[0].Format)
	persisted, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	var onDisk audienceExternalReport
	require.NoError(t, json.Unmarshal(persisted, &onDisk))
	require.Equal(t, "external", onDisk.Label)
	require.Equal(t, 1, onDisk.Summary.Rejected)
	require.Equal(t, "rejected", onDisk.Cases[0].EvaluatorStatus)
	_, _, _, _, err = importAudienceExternalDrafts(cases, rejectedDir, rejectedOut)
	require.Error(t, err)
}
func mustDecodeProject(t *testing.T, raw []byte) audienceExternalProject {
	t.Helper()
	var project audienceExternalProject
	require.NoError(t, json.Unmarshal(raw, &project))
	for _, piece := range project.Pieces {
		var generic map[string]any
		pieceRaw, err := json.Marshal(piece)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(pieceRaw, &generic))
		require.ElementsMatch(t, []string{"title", "format", "text", "brief", "source"}, slices.Collect(maps.Keys(generic)))
	}
	return project
}
