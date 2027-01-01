package prose

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// The audience acceptance cases are deliberately source-backed. Each excerpt
// is checked against a tracked public repository file before any live model
// call runs, so a brief cannot drift into invented repo behavior. Fixture data
// lives under testdata/audience so the test logic stays small and reviewable.

type audienceEvidence struct {
	Path    string `json:"path"`
	Excerpt string `json:"excerpt"`
}

type audienceTerm struct {
	Name string   `json:"name"`
	Any  []string `json:"any"`
}

type audienceCount struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	Min     int    `json:"min"`
}

type audienceForbidden struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	// UnlessLineContains exempts a match whose source line contains one of
	// these phrases (case-insensitive), so qualified statements stay valid.
	UnlessLineContains []string `json:"unlessLineContains,omitempty"`
}

type audienceCase struct {
	ID              string              `json:"id"`
	Group           string              `json:"group"`
	Situation       string              `json:"situation"`
	Audience        string              `json:"audience"`
	MediumKind      string              `json:"mediumKind"`
	Medium          string              `json:"medium"`
	Message         string              `json:"message"`
	Evidence        []audienceEvidence  `json:"evidence"`
	Needs           []audienceTerm      `json:"requirements"`
	Counts          []audienceCount     `json:"counts,omitempty"`
	Forbids         []audienceForbidden `json:"forbidden,omitempty"`
	MinChars        int                 `json:"minChars,omitempty"`
	MaxChars        int                 `json:"maxChars,omitempty"`
	MinWords        int                 `json:"minWords,omitempty"`
	MaxWords        int                 `json:"maxWords,omitempty"`
	MaxSpokenWords  int                 `json:"maxSpokenWords,omitempty"`
	DurationSeconds int                 `json:"durationSeconds,omitempty"`
	MinTimedBeats   int                 `json:"minTimedBeats,omitempty"`
}

type audienceSample struct {
	CaseID string `json:"caseId"`
	Text   string `json:"text"`
}

type audienceFrozenDraft struct {
	CaseID                  string   `json:"caseId"`
	Source                  string   `json:"source"`
	Version                 int      `json:"version"`
	Text                    string   `json:"text"`
	ExpectedAccepted        bool     `json:"expectedAccepted"`
	ExpectedReasonContains  []string `json:"expectedReasonContains,omitempty"`
	ForbiddenReasonContains []string `json:"forbiddenReasonContains,omitempty"`
}

type audienceDraftOutput struct {
	Version          int      `json:"version"`
	Text             string   `json:"text"`
	Chars            int      `json:"chars"`
	Words            int      `json:"words"`
	Accepted         bool     `json:"accepted"`
	RejectionReasons []string `json:"rejectionReasons,omitempty"`
}

type audienceCaseOutput struct {
	ID               string                `json:"id"`
	Group            string                `json:"group"`
	Situation        string                `json:"situation"`
	Resolved         string                `json:"resolvedSituation,omitempty"`
	Audience         string                `json:"audience"`
	Medium           string                `json:"medium"`
	Brief            string                `json:"brief"`
	EvidencePaths    []string              `json:"evidencePaths"`
	Evidence         []audienceEvidence    `json:"evidence"`
	RunID            string                `json:"runId,omitempty"`
	Status           string                `json:"status"`
	Model            string                `json:"model,omitempty"`
	Error            string                `json:"error,omitempty"`
	Drafts           []audienceDraftOutput `json:"drafts,omitempty"`
	Accepted         bool                  `json:"accepted"`
	RejectionReasons []string              `json:"rejectionReasons,omitempty"`
}

type audienceAcceptanceOutput struct {
	Version     int                  `json:"version"`
	GeneratedAt string               `json:"generatedAt"`
	Gateway     string               `json:"gateway"`
	Cases       []audienceCaseOutput `json:"cases"`
	Summary     struct {
		Cases          int `json:"cases"`
		AcceptedCases  int `json:"acceptedCases"`
		RejectedCases  int `json:"rejectedCases"`
		TotalDrafts    int `json:"totalDrafts"`
		RejectedDrafts int `json:"rejectedDrafts"`
	} `json:"summary"`
}

func audienceAcceptanceCases() []audienceCase {
	cases, err := loadAudienceCases()
	if err != nil {
		panic(fmt.Sprintf("load audience cases: %v", err))
	}
	return cases
}

func loadAudienceCases() ([]audienceCase, error) {
	return readAudienceJSONDir[audienceCase](filepath.Join(audiencePackageDir(), "testdata", "audience", "cases"))
}

func loadAudienceSamples() ([]audienceSample, error) {
	path := filepath.Join(audiencePackageDir(), "testdata", "audience", "samples.json")
	var samples []audienceSample
	if err := readAudienceJSON(path, &samples); err != nil {
		return nil, err
	}
	return samples, nil
}

func loadAudienceFrozenDrafts() ([]audienceFrozenDraft, error) {
	return readAudienceJSONDir[audienceFrozenDraft](filepath.Join(audiencePackageDir(), "testdata", "audience", "frozen"))
}

// audiencePackageDir relies on the Go test working directory rather than
// runtime.Caller source paths, which break under -trimpath.
func audiencePackageDir() string {
	dir, err := os.Getwd()
	if err != nil {
		panic(fmt.Sprintf("locate audience test package: %v", err))
	}
	return dir
}

func readAudienceJSONDir[T any](dir string) ([]T, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []T
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		var item T
		if err := readAudienceJSON(filepath.Join(dir, entry.Name()), &item); err != nil {
			return nil, fmt.Errorf("%s: %w", entry.Name(), err)
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no JSON fixtures in %s", dir)
	}
	return out, nil
}

func readAudienceJSON(path string, target any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

// audienceRepoRoot walks up from the package working directory instead of
// deriving the path from runtime.Caller, which is unusable under -trimpath.
func audienceRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err, "locate audience test package directory")
	for {
		if _, err := os.Stat(filepath.Join(dir, "scenarios", "prose-studio", "docs", "guides", "studio-v5.md")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatal("could not locate repository root from audience acceptance test")
	return ""
}

func saveAudienceOutput(outDir string, out audienceAcceptanceOutput) (string, error) {
	if strings.TrimSpace(outDir) == "" {
		dir, err := os.MkdirTemp("", "prose-studio-audience-")
		if err != nil {
			return "", err
		}
		outDir = dir
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return "", err
	}
	_ = os.Chmod(outDir, 0o700)
	name := "audience-acceptance-" + out.GeneratedAt
	name = strings.NewReplacer(":", "-", ".", "-").Replace(name)
	path := filepath.Join(outDir, name+".json")
	raw, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return "", err
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return "", err
	}
	return path, nil
}

func TestAudienceAcceptanceFixturesAndValidators(t *testing.T) {
	cases := audienceAcceptanceCases()
	root := audienceRepoRoot(t)
	require.NoError(t, validateAudienceCases(cases, root))

	service, _ := newTestService(t)
	studio := NewStudio(service)
	supported, err := studio.Situations(t.Context())
	require.NoError(t, err)
	ids := map[string]bool{}
	for _, v := range supported {
		ids[v.ID] = true
	}
	for _, c := range cases {
		require.True(t, ids[c.Situation], "case %s uses unsupported situation %q", c.ID, c.Situation)
	}

	byID := audienceCasesByID(cases)
	previewCase := byID["social-post-preview-refresh"]
	good := "Your export preview can go stale the moment a piece changes, so refresh it and review the preview again before you rely on it. The desk freezes the selected versions before rendering, but that does not make an old preview authoritative. If rendering fails, the snapshot remains available, so retry or choose another format rather than losing the work. Downloading is separate from publishing: it does not publish the piece or update its source. Keep the preview, the saved versions and the source record distinct when checking an export before sharing it. The final read still belongs to the author."
	require.Empty(t, validateAudienceDraft(previewCase, good))
	for name, bad := range map[string]string{
		"invented price":               good + " Upgrade for $49 today.",
		"invented percentage":          good + " 93% of authors agree.",
		"invented testimonial":         good + " Our customers love it.",
		"personal email":               good + " Contact writer@example.com.",
		"invented link":                good + " Read https://example.com/export.",
		"unsupported promise":          good + " We guarantee it works.",
		"invented deadline":            good + " Do this by Friday.",
		"invented anecdote":            good + " When I tested it, my team agreed.",
		"placeholder":                  good + " [insert name]",
		"wrong medium email header":    "Subject: Export preview\n\n" + good,
		"wrong medium letter greeting": "Dear author,\n\n" + good,
		"wrong medium hashtag":         good + " #ProseStudio",
	} {
		reasons := validateAudienceDraft(previewCase, bad)
		require.NotEmpty(t, reasons, name)
		require.True(t, strings.Join(reasons, "|") != "", name)
	}

	resumeCase := byID["technical-blog-resume-manuscript"]
	validHistory := "A `checkpoint` means the limit was reached, but a historical checkpoint does not preclude later assembly. Only an `assembled` event confirms the complete ordered snapshot, so check the final status before telling a writer the book is done."
	require.Empty(t, audienceForbiddenReasons(resumeCase, validHistory))
	for _, falseClaim := range []string{
		"No `checkpoint` states remain in the process sequence.",
		"Ensure that no intermediate processing limits were reached during the execution.",
		"Checkpoints never remain after assembly.",
	} {
		reasons := audienceForbiddenReasons(resumeCase, falseClaim)
		require.NotEmpty(t, reasons, falseClaim)
		for _, reason := range reasons {
			require.Contains(t, reason, "unsupported absence of prior checkpoint or limit", falseClaim)
		}
	}

	socialCase := byID["social-test-genie-attachment"]
	require.NotEmpty(t, validateAudienceDraft(socialCase, strings.Repeat("a", 281)))
	require.Empty(t, validateAudienceDraft(socialCase, "Lost the terminal after the quiet wait's stderr attachment? That does not mean the run failed or is stuck. Run `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction; do not poll."))
	require.NotEmpty(t, validateAudienceDraft(socialCase, "Subject: Test Genie\n\nLost the terminal after stderr attachment; not stuck. test-genie runs status --json <scenario> <run-id> once durable nextAction do not poll."))
}

func TestAudienceAcceptanceEvidenceQualityRegressions(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())

	browser := cases["launch-video-browser-share"]
	browserGood := "15-second product film. 0-3s: Isolated agent browser, no Chrome cookies or tabs. 4-7s: Show Approve one tab or Decline. 8-11s: Caption Only that tab is shared. 12-15s: Take control pauses the agent; preview stays blank while the private step finishes directly in Chrome. Closing action: Open Web Console."
	require.Empty(t, validateAudienceDraft(browser, browserGood))
	for name, bad := range map[string]string{
		"live no personal data":         strings.Replace(browserGood, "no Chrome cookies or tabs", "no Chrome cookies or tabs and no personal data", 1),
		"frozen separate personal data": strings.Replace(browserGood, "no Chrome cookies or tabs", "no Chrome cookies or tabs, keeping your personal data separate", 1),
	} {
		reasons := validateAudienceDraft(browser, bad)
		require.NotEmpty(t, reasons, name)
		require.Contains(t, strings.Join(reasons, "; "), "personal-data", name)
	}
	require.Empty(t, validateAudienceDraft(browser, strings.Replace(browserGood, "no Chrome cookies or tabs", "no personal Chrome cookies or tabs", 1)), "qualified no personal Chrome cookies or tabs")
	for name, promise := range map[string]string{
		"without sharing your data": "no Chrome cookies or tabs and without sharing your data",
		"no shared data":            "no Chrome cookies or tabs and no shared data",
		"keeps your data private":   "no Chrome cookies or tabs, keeping your data private",
		"your data stays private":   "no Chrome cookies or tabs; your data stays private",
		"data is never shared":      "no Chrome cookies or tabs; your data is never shared",
		"doesn't share your data":   "no Chrome cookies or tabs and doesn't share your data",
	} {
		reasons := validateAudienceDraft(browser, strings.Replace(browserGood, "no Chrome cookies or tabs", promise, 1))
		require.NotEmpty(t, reasons, name)
		require.Contains(t, strings.Join(reasons, "; "), "personal-data", name)
	}

	editor := cases["launch-video-web-console-editor"]
	editorGood := "20-second\n\n[0:00-0:05]\nVisual: A UTF-8 text file in Web Console showing Edit, Save, and Cancel controls.\nSpeech: Host: Edit writable UTF-8 files with Save and Cancel buttons.\nOn-screen text: Edit/Save/Cancel Controls\n\n[0:05-0:10]\nVisual: A user performs a save action on the file.\nSpeech: Host: Atomic saves preserve your original file mode.\nProduction Note: Editor is hidden for read-only files, archive members, directories, SVGs, binary formats, and oversized files.\n\n[0:10-0:15]\nVisual: A file changes on disk while the editor remains open. The Reload from disk action appears.\nSpeech: Host: If content changes, use Reload from disk to update.\nOn-screen text: Reload from Disk\n\n[0:15-0:20]\nVisual: A writable Markdown file is opened in the editor.\nSpeech: Host: Edit your Markdown files now.\nOn-screen text: Open a Markdown file"
	require.Empty(t, validateAudienceDraft(editor, editorGood), "cleaned live editor script")
	editorReasons := validateAudienceDraft(editor, editorGood+"\n\nOpen_Markdown")
	require.NotEmpty(t, editorReasons)
	require.Contains(t, strings.Join(editorReasons, "; "), "stray artifact footer")
	noReadOnly := strings.Replace(editorGood, "read-only files, ", "", 1)
	editorReasons = validateAudienceDraft(editor, noReadOnly)
	require.NotEmpty(t, editorReasons)
	require.Contains(t, strings.Join(editorReasons, "; "), "missing requirement: editor hidden for read-only files")
	for name, button := range map[string]string{
		"quoted button":        `Visual: Web Console logo with a "Try it now" button.`,
		"single-quoted button": `Visual: Web Console logo with a 'Try it now' button.`,
		"button says":          `Visual: Web Console logo with a button that says "Try it now".`,
		"button labeled":       `Visual: Web Console logo with a button labeled "Try it now".`,
		"unquoted CTA button":  `Visual: Web Console logo with a Try it now button.`,
	} {
		editorReasons = validateAudienceDraft(editor, editorGood+"\n\n"+button)
		require.NotEmpty(t, editorReasons, name)
		require.Contains(t, strings.Join(editorReasons, "; "), "invented UI button label", name)
	}
	spokenArchives := strings.Replace(editorGood, "Speech: Host: Edit your Markdown files now.", "Speech: Host: The editor stays hidden for binary formats, archives, or directories.", 1)
	editorReasons = validateAudienceDraft(editor, spokenArchives)
	require.NotEmpty(t, editorReasons)
	require.Contains(t, strings.Join(editorReasons, "; "), "voice calls archive members archives")
	spokenArchiveMembers := strings.Replace(editorGood, "Speech: Host: Edit your Markdown files now.", "Speech: Host: The editor hides for archive members, not whole archives.", 1)
	require.Empty(t, validateAudienceDraft(editor, spokenArchiveMembers), "qualified spoken archive members")

	social := cases["social-test-genie-attachment"]
	socialGood := "If you lose the terminal after the quiet wait's stderr attachment, that does not mean the run failed or is stuck—the session just detached. Don't poll. Run `test-genie runs status --json <scenario> <run-id>` once for the durable state and follow the typed nextAction."
	require.Empty(t, validateAudienceDraft(social, socialGood), "qualified live social post")
	socialBad := "If you lose the terminal after the quiet wait's stderr attachment, the run isn't stuck—the session just detached. Don't poll. Run `test-genie runs status --json <scenario> <run-id>` once for the durable state and follow the typed nextAction."
	socialReasons := validateAudienceDraft(social, socialBad)
	require.NotEmpty(t, socialReasons)
	require.Contains(t, strings.Join(socialReasons, "; "), "direct assurance the run is not stuck")
	socialTail := " Run `test-genie runs status --json <scenario> <run-id>` once for durable state and follow the typed nextAction; do not poll."
	for name, clause := range map[string]string{
		"it isn't a failure or a hang": "If you lose the terminal after the quiet wait's stderr attachment, it isn't a failure or a hang—the session just detached.",
		"run is not failed or stuck":   "If you lose the terminal after the quiet wait's stderr attachment, the run is not failed or stuck; the session detached.",
		"this is not a failure":        "If you lose the terminal after the quiet wait's stderr attachment, this is not a failure—the session detached.",
		"run isn't hung":               "If you lose the terminal after the quiet wait's stderr attachment, the run isn't hung—the session detached.",
		"waiter did not fail":          "If you lose the terminal after the quiet wait's stderr attachment, the waiter did not fail—the session detached.",
		"run hasn't stalled":           "If you lose the terminal after the quiet wait's stderr attachment, the run hasn't stalled—the session detached.",
	} {
		socialReasons = validateAudienceDraft(social, clause+socialTail)
		require.NotEmpty(t, socialReasons, name)
		require.Contains(t, strings.Join(socialReasons, "; "), "direct assurance the run is not stuck", name)
	}
	require.Empty(t, validateAudienceDraft(social, "If you lose the terminal after the quiet wait's stderr attachment, that doesn't mean the run failed or is stuck—the session detached."+socialTail), "qualified doesn't mean")
}

func TestAudienceAcceptanceTechnicalBlogResumeKeyPlanCoordination(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	c, ok := cases["technical-blog-resume-manuscript"]
	require.True(t, ok)
	needs := map[string]audienceTerm{}
	for _, need := range c.Needs {
		needs[need.Name] = need
	}
	resumeNeeds := []string{"original key and plan", "original or same plan"}
	for _, phrase := range []string{
		"Repeat the same command with the original key and plan.",
		"Retry with the original plan and key.",
		"Retry with the same key and plan.",
		"Retry with the same plan and key.",
		"Retry with the original key and the original plan.",
	} {
		for _, name := range resumeNeeds {
			matched, problems := audienceTermMatches(needs[name], phrase)
			require.Empty(t, problems, "%q: %s", phrase, name)
			require.True(t, matched, "%q should satisfy %q", phrase, name)
		}
	}
	for _, phrase := range []string{
		"Retry with the original key and a new plan.",
		"Retry with the original key with a changed plan.",
		"Retry with the original key and a revised plan while keeping the same project.",
		"Retry with the original key and a new plan; keep the original project.",
	} {
		for _, name := range resumeNeeds {
			matched, problems := audienceTermMatches(needs[name], phrase)
			require.Empty(t, problems, "%q: %s", phrase, name)
			require.False(t, matched, "%q should not satisfy %q", phrase, name)
		}
	}
	matched, problems := audienceTermMatches(needs["revised plan needs new key"], "Keep the original project and use a new key for the revised plan.")
	require.Empty(t, problems)
	require.True(t, matched, "new-plan instruction should remain distinct")
}

func TestAudienceAcceptanceSampleVariants(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	samples, err := loadAudienceSamples()
	require.NoError(t, err)
	require.Len(t, samples, len(cases), "every case needs a realistic variant sample")
	seen := map[string]bool{}
	for _, sample := range samples {
		c, ok := cases[sample.CaseID]
		require.True(t, ok, sample.CaseID)
		require.False(t, seen[sample.CaseID], "duplicate sample for %s", sample.CaseID)
		seen[sample.CaseID] = true
		require.Empty(t, validateAudienceDraft(c, sample.Text), "sample for %s was rejected", sample.CaseID)
	}
}

func TestAudienceAcceptanceFrozenRegressions(t *testing.T) {
	cases := audienceCasesByID(audienceAcceptanceCases())
	frozen, err := loadAudienceFrozenDrafts()
	require.NoError(t, err)
	require.Len(t, frozen, 19, "the first aud8 audit has sixteen frozen drafts plus three trial31 corrections")
	for _, item := range frozen {
		c, ok := cases[item.CaseID]
		require.True(t, ok, item.CaseID)
		reasons := validateAudienceDraft(c, item.Text)
		joined := strings.Join(reasons, "; ")
		label := fmt.Sprintf("%s/%s draft %d", item.Source, item.CaseID, item.Version)
		if item.ExpectedAccepted {
			require.Empty(t, reasons, "%s should be accepted", label)
			continue
		}
		require.NotEmpty(t, reasons, "%s should be rejected", label)
		for _, wanted := range item.ExpectedReasonContains {
			require.Contains(t, joined, wanted, "%s reason", label)
		}
		for _, unwanted := range item.ForbiddenReasonContains {
			require.NotContains(t, joined, unwanted, "%s false positive", label)
		}
	}
}

func TestAudienceAcceptanceReplay(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("PROSE_AUDIENCE_REPLAY"))
	if path == "" {
		t.Skip("set PROSE_AUDIENCE_REPLAY to a saved audience-acceptance receipt to replay without a model")
	}
	var out audienceAcceptanceOutput
	require.NoError(t, readAudienceJSON(path, &out), "read replay receipt %s", path)
	require.NotEmpty(t, out.Cases, "replay receipt has no cases")
	cases := audienceCasesByID(audienceAcceptanceCases())
	frozen, err := loadAudienceFrozenDrafts()
	require.NoError(t, err)
	hardenedRejected := map[string]bool{}
	for _, item := range frozen {
		if !item.ExpectedAccepted {
			hardenedRejected[item.CaseID+"\x00"+strings.TrimSpace(item.Text)] = true
		}
	}
	replayed := 0
	for _, co := range out.Cases {
		c, ok := cases[co.ID]
		require.True(t, ok, "receipt case %q is not in the acceptance fixtures", co.ID)
		for _, d := range co.Drafts {
			reasons := validateAudienceDraft(c, d.Text)
			t.Logf("replay %s draft %d previous=%v current=%v", co.ID, d.Version, d.RejectionReasons, reasons)
			key := co.ID + "\x00" + strings.TrimSpace(d.Text)
			if d.Accepted {
				if len(reasons) > 0 {
					require.True(t, hardenedRejected[key], "previously accepted %s draft %d regressed without a frozen hardening case: %s", co.ID, d.Version, strings.Join(reasons, "; "))
				}
			} else {
				require.NotEmpty(t, reasons, "previously rejected %s draft %d became accepted", co.ID, d.Version)
			}
			replayed++
		}
	}
	require.Greater(t, replayed, 0, "replay receipt has no drafts")
}

func audienceCasesByID(cases []audienceCase) map[string]audienceCase {
	out := make(map[string]audienceCase, len(cases))
	for _, c := range cases {
		out[c.ID] = c
	}
	return out
}
