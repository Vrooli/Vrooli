package studio

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

// TestNovelAcceptanceLive exercises a complete, original adult novel through the
// production CLI, HTTP handlers, SQLite store, queue, project snapshots and a
// real local AI Gateway. Nothing here writes into the production library:
// PROSE_NOVEL_SANDBOX (or t.TempDir when unset) owns the database, plan copy,
// logs, export and editorial review sheet.
//
// Run a smoke checkpoint first, then resume the same persistent sandbox:
//
//	PROSE_NOVEL_ACCEPTANCE=1 PROSE_NOVEL_SANDBOX=/tmp/prose-novel \
//	AI_GATEWAY_URL=http://127.0.0.1:PORT PROSE_NOVEL_LIMIT=2 \
//	PROSE_MANUSCRIPT_CLI=/path/to/prose-studio \
//	go test -count=1 -v -timeout 12h ./handlers/studio -run '^TestNovelAcceptanceLive$'
//
// Repeat without PROSE_NOVEL_LIMIT to finish and export.
func TestNovelAcceptanceLive(t *testing.T) {
	if os.Getenv("PROSE_NOVEL_ACCEPTANCE") != "1" {
		t.Skip("set PROSE_NOVEL_ACCEPTANCE=1 to run the opt-in full-length local acceptance")
	}
	gatewayURL := strings.TrimSpace(os.Getenv("AI_GATEWAY_URL"))
	require.NotEmpty(t, gatewayURL, "AI_GATEWAY_URL must point at the local AI Gateway")
	parsedGateway, err := url.Parse(gatewayURL)
	require.NoError(t, err)
	host := parsedGateway.Hostname()
	require.True(t, host == "127.0.0.1" || host == "localhost" || host == "::1",
		"AI_GATEWAY_URL must be a loopback local gateway, got %q", host)

	binary := strings.TrimSpace(os.Getenv("PROSE_MANUSCRIPT_CLI"))
	require.NotEmpty(t, binary, "PROSE_MANUSCRIPT_CLI must be the built prose-studio CLI")
	require.True(t, filepath.IsAbs(binary), "PROSE_MANUSCRIPT_CLI must be an absolute path")
	info, err := os.Stat(binary)
	require.NoError(t, err)
	require.False(t, info.IsDir())

	planPath := novelPlanPath(t)
	planBytes, err := os.ReadFile(planPath)
	require.NoError(t, err)
	var plan novelPlan
	require.NoError(t, json.Unmarshal(planBytes, &plan))
	require.NoError(t, validateNovelPlan(plan))

	sandbox := strings.TrimSpace(os.Getenv("PROSE_NOVEL_SANDBOX"))
	persistent := sandbox != ""
	if !persistent {
		sandbox = t.TempDir()
	}
	require.NoError(t, os.MkdirAll(sandbox, 0700))
	scenarioRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	require.NoError(t, err)
	ensureNovelSandboxOutsideScenario(t, sandbox, scenarioRoot)
	t.Logf("novel sandbox: %s (persistent=%t)", sandbox, persistent)

	for _, dir := range []string{"home/.config", "home/.local/share", "home/.cache", "tmp", "logs"} {
		require.NoError(t, os.MkdirAll(filepath.Join(sandbox, filepath.FromSlash(dir)), 0700))
	}
	sandboxPlan := filepath.Join(sandbox, "novel-plan.json")
	if existing, readErr := os.ReadFile(sandboxPlan); readErr == nil {
		require.Equal(t, string(planBytes), string(existing),
			"the persistent sandbox was created with a different plan; use a new sandbox for a revised plan")
	} else {
		require.ErrorIs(t, readErr, os.ErrNotExist)
		require.NoError(t, os.WriteFile(sandboxPlan, planBytes, 0600))
	}

	overallTimeout := novelEnvDuration(t, "PROSE_NOVEL_TIMEOUT", "6h")
	chapterTimeout := novelEnvDuration(t, "PROSE_NOVEL_CHAPTER_TIMEOUT", "45m")
	ctx, cancel := context.WithTimeout(t.Context(), overallTimeout)
	defer cancel()

	dbPath := filepath.Join(sandbox, "studio.db")
	db, err := sql.Open("sqlite", dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	require.NoError(t, prose.EnsureSchema(db))

	studio := prose.NewStudio(prose.NewWithGateway(db, prose.HTTPGateway{BaseURL: gatewayURL}))
	// The production embedded novel situation names a Prompt Manager skill.
	// This isolated acceptance has no external services, so clear that skill
	// lookup in the disposable sandbox while keeping the production project,
	// request, queue, revision and handback paths intact.
	situations, err := studio.Situations(ctx)
	require.NoError(t, err)
	configured := false
	for i := range situations {
		if situations[i].ID != "novel-chapter" {
			continue
		}
		if len(situations[i].Skills) > 0 {
			situations[i].Skills = []string{}
			_, err = studio.PutSituation(ctx, situations[i])
			require.NoError(t, err)
		}
		configured = true
		break
	}
	require.True(t, configured, "novel-chapter situation must be available")
	require.NoError(t, studio.Start(ctx))

	router := mux.NewRouter()
	Module(studio).Mount(router)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/health") {
			fmt.Fprint(w, `{"status":"healthy"}`)
			return
		}
		router.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)

	beforeProjects, beforeAccepted, beforeProject := novelDBState(t, db)
	require.LessOrEqual(t, beforeProjects, 1)
	require.LessOrEqual(t, beforeAccepted, len(plan.Chapters))
	remaining := len(plan.Chapters) - beforeAccepted

	limit := 0
	if raw := strings.TrimSpace(os.Getenv("PROSE_NOVEL_LIMIT")); raw != "" {
		limit, err = strconv.Atoi(raw)
		require.NoError(t, err, "PROSE_NOVEL_LIMIT must be a whole number")
		require.GreaterOrEqual(t, limit, 0)
	}
	expectedComplete := remaining == 0 || limit == 0 || limit >= remaining
	retry := strings.TrimSpace(os.Getenv("PROSE_NOVEL_RETRY"))
	if retry != "" {
		t.Logf("resuming with explicit retry of request %s in the existing project", retry)
	}
	exportPath := ""
	if expectedComplete {
		exportPath = novelFreshExportPath(t, sandbox)
	}
	res := runNovelCLI(t, ctx, binary, server.URL, sandbox, sandboxPlan, limit, chapterTimeout, retry, exportPath)
	require.NoError(t, res.err, "CLI failed; see %s\n%s", res.logPath, novelTail(res.output, 2500))
	t.Logf("CLI events: %s", novelEventSummary(res.events))

	afterProjects, afterAccepted, afterProject := novelDBState(t, db)
	require.Equal(t, 1, afterProjects, "production project creation must leave exactly one project")
	if beforeProjects == 1 {
		require.Equal(t, beforeProject, afterProject, "resume must keep the same project")
	}

	if !expectedComplete {
		cp := novelEvent(res.events, "checkpoint")
		require.NotNil(t, cp, "a limited invocation must stop at a checkpoint")
		require.Nil(t, novelEvent(res.events, "assembled"))
		require.EqualValues(t, afterAccepted+1, novelEventInt(cp, "next"))
		require.Equal(t, limit, afterAccepted-beforeAccepted)
		require.NotEmpty(t, novelEventString(cp, "projectId"))
		require.Equal(t, afterProject, novelEventString(cp, "projectId"))
		require.Empty(t, exportPath, "a partial invocation must not claim an export")
		// Every accepted chapter is durable, non-empty production prose.
		require.NoError(t, checkNovelAcceptedPieces(db, plan, afterAccepted, false))
		t.Logf("CHECKPOINT: %d/%d chapters accepted; %d more were requested with PROSE_NOVEL_LIMIT; %d remain. Resume with the same sandbox and no limit.",
			afterAccepted, len(plan.Chapters), limit, len(plan.Chapters)-afterAccepted)
		return
	}

	assembled := novelEvent(res.events, "assembled")
	require.NotNil(t, assembled, "a complete invocation must assemble the ordered handback")
	require.Equal(t, len(plan.Chapters), afterAccepted)
	require.EqualValues(t, len(plan.Chapters), novelEventInt(assembled, "parts"))
	require.Equal(t, afterProject, novelEventString(assembled, "projectId"))
	require.NotEmpty(t, exportPath)

	info, err = os.Stat(exportPath)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm(), "export must be created exclusively with private permissions")
	body, err := os.ReadFile(exportPath)
	require.NoError(t, err)
	exported, err := parseNovelExport(string(body), plan)
	require.NoError(t, err)
	require.Len(t, exported, len(plan.Chapters))

	totalWords := 0
	evidence := make([]novelChapterEvidence, len(exported))
	for i, chapter := range exported {
		p := plan.Chapters[i]
		require.Equal(t, p.Title, chapter.Title)
		require.GreaterOrEqual(t, chapter.Words, p.MinWords, "chapter %d below its planned range", i+1)
		require.LessOrEqual(t, chapter.Words, p.MaxWords, "chapter %d above its planned range", i+1)
		require.NotContains(t, chapter.Body, "[[END", "generation marker leaked into chapter %d", i+1)
		for _, anchor := range p.Anchors {
			require.Contains(t, chapter.Body, anchor, "chapter %d missing anchor %q", i+1, anchor)
		}
		if p.Ending != "" {
			require.True(t, strings.HasSuffix(chapter.Body, p.Ending), "chapter %d missing exact ending", i+1)
			require.Equal(t, 1, strings.Count(chapter.Body, p.Ending), "chapter %d ending must occur once", i+1)
		}
		totalWords += chapter.Words
		evidence[i] = novelChapterEvidence{Title: p.Title, Words: chapter.Words, Min: p.MinWords, Max: p.MaxWords, Anchors: p.Anchors}
	}
	require.GreaterOrEqual(t, totalWords, 45000, "full-length novel must exceed 45,000 body words")
	require.EqualValues(t, totalWords, novelEventInt(assembled, "words"))
	bodies := make([]string, len(exported))
	for i := range exported {
		bodies[i] = exported[i].Body
	}
	require.Empty(t, novelRepeatedSpan(bodies), "the complete manuscript must not repeat a 24-word passage across chapters")

	require.NoError(t, checkNovelAcceptedPieces(db, plan, len(plan.Chapters), true))
	require.NoError(t, checkNovelExportMatchesDB(db, exported))
	models, err := checkNovelRunEvidence(db, plan)
	require.NoError(t, err)

	reportPath, summaryPath, err := writeNovelEditorialReview(sandbox, plan, projectIDOr(afterProject), exportPath, totalWords, evidence, models)
	require.NoError(t, err)
	report, err := os.ReadFile(reportPath)
	require.NoError(t, err)
	require.Contains(t, string(report), "Human decision required")
	require.Contains(t, string(report), "Do not approve automatically")
	require.NotContains(t, strings.ToLower(string(report)), "status: approved")
	summary, err := os.ReadFile(summaryPath)
	require.NoError(t, err)
	var review struct {
		HumanReview       string `json:"humanReview"`
		AutomaticApproval bool   `json:"automaticApproval"`
		Words             int    `json:"words"`
	}
	require.NoError(t, json.Unmarshal(summary, &review))
	require.Equal(t, "required", review.HumanReview)
	require.False(t, review.AutomaticApproval)
	require.Equal(t, totalWords, review.Words)

	t.Logf("ACCEPTED: %q, %d chapters, %d body words, project %s, export %s, review sheet %s, models %s",
		plan.Title, len(exported), totalWords, afterProject, exportPath, reportPath, strings.Join(models, ", "))
}

// TestNovelAcceptancePlan keeps the checked-in novel plan valid even on hosts
// where the live local-model acceptance is not opted in.
func TestNovelAcceptancePlan(t *testing.T) {
	raw, err := os.ReadFile(novelPlanPath(t))
	require.NoError(t, err)
	var plan novelPlan
	require.NoError(t, json.Unmarshal(raw, &plan))
	require.NoError(t, validateNovelPlan(plan))
	require.GreaterOrEqual(t, len(plan.Chapters), 20)

	minimum := 0
	for _, c := range plan.Chapters {
		minimum += c.MinWords
		require.NotEmpty(t, c.Anchors)
		require.Equal(t, strings.TrimSpace(c.Ending), c.Ending)
		require.NotContains(t, c.Ending, "\n")
	}
	require.GreaterOrEqual(t, minimum, 45000)
	for _, required := range []string{
		"Consistency ledger", "Halloway Swing Bridge", "N-14", "seven-eighths",
		"Owen Tate", "May 2024", "Route 4", "31 children", "19 tons", "$4.1 million",
		"no viewpoint shifts", "The bridge does not collapse",
	} {
		require.Contains(t, plan.Continuity, required)
	}
	// The mechanical export checks must recognize a repeated 24-word run across
	// chapters and a valid ordered chapter parse without a live model.
	repeated := []string{
		strings.Join(strings.Fields("one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty twenty-one twenty-two twenty-three twenty-four"), " "),
		strings.Join(strings.Fields("Prefix one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty twenty-one twenty-two twenty-three twenty-four suffix"), " "),
	}
	require.NotEmpty(t, novelRepeatedSpan(repeated))
}

func TestNovelHarnessRetryArgument(t *testing.T) {
	base := novelCLIArgs("http://127.0.0.1:1", "/tmp/plan.json", 1, time.Minute, "", "")
	require.NotContains(t, base, "--retry")
	withRetry := novelCLIArgs("http://127.0.0.1:1", "/tmp/plan.json", 1, time.Minute, "request-id", "")
	require.Contains(t, withRetry, "--retry")
	require.Contains(t, withRetry, "request-id")
	limitIndex := -1
	for i, arg := range withRetry {
		if arg == "--limit" {
			limitIndex = i
		}
	}
	require.NotEqual(t, -1, limitIndex)
	require.Equal(t, "1", withRetry[limitIndex+1])
	require.NotContains(t, base, "--out")
}

func TestNovelAcceptanceExportParser(t *testing.T) {
	raw, err := os.ReadFile(novelPlanPath(t))
	require.NoError(t, err)
	var plan novelPlan
	require.NoError(t, json.Unmarshal(raw, &plan))
	require.NoError(t, validateNovelPlan(plan))

	var export strings.Builder
	fmt.Fprintf(&export, "# %s\n", plan.Title)
	for i, chapter := range plan.Chapters {
		fmt.Fprintf(&export, "\n## %s\n\nA body for chapter %d. %s\n", chapter.Title, i+1, chapter.Ending)
	}
	parsed, err := parseNovelExport(export.String(), plan)
	require.NoError(t, err)
	require.Len(t, parsed, len(plan.Chapters))
	for i, chapter := range parsed {
		require.Equal(t, plan.Chapters[i].Title, chapter.Title)
		require.True(t, strings.HasSuffix(chapter.Body, plan.Chapters[i].Ending))
	}
	_, err = parseNovelExport(strings.Replace(export.String(), "## "+plan.Chapters[0].Title, "## Wrong", 1), plan)
	require.Error(t, err)
	_, err = parseNovelExport(strings.TrimSuffix(export.String(), plan.Chapters[len(plan.Chapters)-1].Ending+"\n"), plan)
	require.NoError(t, err)
}

type novelPlan struct {
	Title      string         `json:"title"`
	Situation  string         `json:"situation"`
	Audience   string         `json:"audience"`
	Purpose    string         `json:"purpose"`
	Continuity string         `json:"continuity"`
	Chapters   []novelChapter `json:"chapters"`
}

type novelChapter struct {
	Title    string   `json:"title"`
	Brief    string   `json:"brief"`
	Carry    string   `json:"carry"`
	Ending   string   `json:"ending"`
	MinWords int      `json:"minWords"`
	MaxWords int      `json:"maxWords"`
	Anchors  []string `json:"anchors"`
}

type novelChapterEvidence struct {
	Title   string
	Words   int
	Min     int
	Max     int
	Anchors []string
}

type novelExportChapter struct {
	Title string
	Body  string
	Words int
}

func novelPlanPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join("..", "..", "..", "scripts", "novel-acceptance", "plan.json")
	_, err := os.Stat(path)
	require.NoError(t, err, "checked-in novel plan must exist at scripts/novel-acceptance/plan.json")
	return path
}

func validateNovelPlan(plan novelPlan) error {
	if plan.Situation != "novel-chapter" {
		return fmt.Errorf("novel plan must use the novel-chapter situation")
	}
	if strings.TrimSpace(plan.Title) == "" || strings.TrimSpace(plan.Audience) == "" || strings.TrimSpace(plan.Purpose) == "" {
		return errors.New("novel plan needs a title, audience and purpose")
	}
	if len(plan.Chapters) == 0 {
		return errors.New("novel plan needs ordered chapters")
	}
	if !strings.Contains(plan.Continuity, "Consistency ledger") {
		return errors.New("novel plan needs an explicit consistency ledger")
	}
	titles := map[string]bool{}
	endings := map[string]bool{}
	totalMin := 0
	for i, c := range plan.Chapters {
		if strings.TrimSpace(c.Title) == "" || strings.TrimSpace(c.Brief) == "" || strings.TrimSpace(c.Carry) == "" {
			return fmt.Errorf("chapter %d needs title, brief and carry", i+1)
		}
		if titles[c.Title] {
			return fmt.Errorf("duplicate chapter title %q", c.Title)
		}
		titles[c.Title] = true
		if c.Ending != strings.TrimSpace(c.Ending) || strings.ContainsAny(c.Ending, "\n\r") || c.Ending == "" {
			return fmt.Errorf("chapter %d ending must be one exact line", i+1)
		}
		if endings[c.Ending] {
			return fmt.Errorf("duplicate chapter ending %q", c.Ending)
		}
		endings[c.Ending] = true
		if c.MinWords < 1 || c.MaxWords < c.MinWords {
			return fmt.Errorf("chapter %d has an invalid word range", i+1)
		}
		if len(c.Anchors) == 0 {
			return fmt.Errorf("chapter %d needs anchors", i+1)
		}
		for _, anchor := range c.Anchors {
			if strings.TrimSpace(anchor) == "" {
				return fmt.Errorf("chapter %d has an empty anchor", i+1)
			}
		}
		totalMin += c.MinWords
	}
	if totalMin < 45000 {
		return fmt.Errorf("planned minimum %d body words is below 45000", totalMin)
	}
	return nil
}

func ensureNovelSandboxOutsideScenario(t *testing.T, sandbox, scenarioRoot string) {
	t.Helper()
	resolvedSandbox, err := filepath.EvalSymlinks(sandbox)
	require.NoError(t, err)
	resolvedRoot, err := filepath.EvalSymlinks(scenarioRoot)
	require.NoError(t, err)
	rel, err := filepath.Rel(resolvedRoot, resolvedSandbox)
	require.NoError(t, err)
	if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
		t.Fatalf("novel acceptance sandbox %s must be outside the production scenario tree %s", resolvedSandbox, resolvedRoot)
	}
}

func novelEnvDuration(t *testing.T, name, fallback string) time.Duration {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		raw = fallback
	}
	d, err := time.ParseDuration(raw)
	require.NoError(t, err, "%s must be a duration", name)
	require.Greater(t, d, time.Duration(0))
	return d
}

func novelDBState(t *testing.T, db *sql.DB) (projects, accepted int, projectID string) {
	t.Helper()
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM desk_projects`).Scan(&projects))
	if projects == 1 {
		require.NoError(t, db.QueryRow(`SELECT id FROM desk_projects`).Scan(&projectID))
	}
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM desk_pieces WHERE trim(text) <> ''`).Scan(&accepted))
	return projects, accepted, projectID
}

func novelFreshExportPath(t *testing.T, sandbox string) string {
	t.Helper()
	for i := 1; i <= 10000; i++ {
		name := "novel.md"
		if i > 1 {
			name = fmt.Sprintf("novel-%d.md", i)
		}
		path := filepath.Join(sandbox, name)
		if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return path
		} else {
			require.NoError(t, err)
		}
	}
	t.Fatal("could not find a new export path in the sandbox")
	return ""
}

type novelCLIResult struct {
	output  string
	events  []map[string]any
	logPath string
	err     error
}

func novelCLIArgs(serverURL, planPath string, limit int, chapterTimeout time.Duration, retry, exportPath string) []string {
	args := []string{
		"--api-base", serverURL,
		"write", "manuscript",
		"--plan", planPath,
		"--key", "novel-acceptance",
		"--timeout", chapterTimeout.String(),
	}
	if limit > 0 {
		args = append(args, "--limit", strconv.Itoa(limit))
	}
	if retry != "" {
		args = append(args, "--retry", retry)
	}
	if exportPath != "" {
		args = append(args, "--out", exportPath)
	}
	return args
}

func runNovelCLI(t *testing.T, ctx context.Context, binary, serverURL, sandbox, planPath string, limit int, chapterTimeout time.Duration, retry, exportPath string) novelCLIResult {
	t.Helper()
	args := novelCLIArgs(serverURL, planPath, limit, chapterTimeout, retry, exportPath)
	cmd := exec.CommandContext(ctx, binary, args...)
	home := filepath.Join(sandbox, "home")
	cmd.Env = []string{
		"HOME=" + home,
		"PATH=" + os.Getenv("PATH"),
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_DATA_HOME=" + filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"TMPDIR=" + filepath.Join(sandbox, "tmp"),
	}
	output, err := cmd.CombinedOutput()
	logPath := filepath.Join(sandbox, "logs", fmt.Sprintf("cli-%s-%d.log", time.Now().UTC().Format("20060102-150405.000"), os.Getpid()))
	_ = os.WriteFile(logPath, output, 0600)
	result := novelCLIResult{output: string(output), logPath: logPath, err: err}
	for _, line := range strings.Split(result.output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var event map[string]any
		if json.Unmarshal([]byte(line), &event) == nil {
			result.events = append(result.events, event)
		}
	}
	return result
}

func novelEvent(events []map[string]any, name string) map[string]any {
	for _, event := range events {
		if s, _ := event["event"].(string); s == name {
			return event
		}
	}
	return nil
}

func novelEventInt(event map[string]any, key string) int {
	v, _ := event[key].(float64)
	return int(v)
}

func novelEventString(event map[string]any, key string) string {
	s, _ := event[key].(string)
	return s
}

func novelEventSummary(events []map[string]any) string {
	counts := map[string]int{}
	for _, event := range events {
		name, _ := event["event"].(string)
		if name != "" {
			counts[name]++
		}
	}
	return fmt.Sprintf("project=%d request=%d accepted=%d checkpoint=%d assembled=%d",
		counts["project"], counts["request"], counts["accepted"], counts["checkpoint"], counts["assembled"])
}

func novelTail(text string, limit int) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[len(runes)-limit:])
}

func parseNovelExport(body string, plan novelPlan) ([]novelExportChapter, error) {
	header := "# " + plan.Title + "\n"
	if !strings.HasPrefix(body, header) {
		return nil, fmt.Errorf("export does not start with the planned title heading")
	}
	rest := strings.TrimPrefix(body, header)
	if !strings.HasPrefix(rest, "\n## ") {
		return nil, errors.New("export has no ordered chapter heading")
	}
	parts := strings.Split(rest, "\n## ")
	if len(parts) != len(plan.Chapters)+1 || parts[0] != "" {
		return nil, fmt.Errorf("export has %d chapter sections, want %d", len(parts)-1, len(plan.Chapters))
	}
	out := make([]novelExportChapter, 0, len(plan.Chapters))
	for i, part := range parts[1:] {
		split := strings.Index(part, "\n\n")
		if split < 1 {
			return nil, fmt.Errorf("chapter %d has no body separation", i+1)
		}
		title := part[:split]
		if title != plan.Chapters[i].Title {
			return nil, fmt.Errorf("chapter %d heading %q does not match planned title %q", i+1, title, plan.Chapters[i].Title)
		}
		text := strings.TrimSpace(part[split+2:])
		if text == "" {
			return nil, fmt.Errorf("chapter %d has an empty body", i+1)
		}
		out = append(out, novelExportChapter{Title: title, Body: text, Words: len(strings.Fields(text))})
	}
	return out, nil
}

func novelRepeatedSpan(chapters []string) string {
	const width = 24
	seen := map[string]int{}
	for chapterIndex, chapter := range chapters {
		normalized := strings.ToLower(chapter)
		tokens := strings.FieldsFunc(normalized, func(r rune) bool {
			return !unicode.IsLetter(r) && !unicode.IsNumber(r)
		})
		for i := width; i <= len(tokens); i++ {
			span := strings.Join(tokens[i-width:i], " ")
			if first, ok := seen[span]; ok {
				if first == chapterIndex+1 {
					return fmt.Sprintf("chapter %d repeats a 24-word passage", first)
				}
				return fmt.Sprintf("chapters %d and %d share a 24-word passage", first, chapterIndex+1)
			}
			seen[span] = chapterIndex + 1
		}
	}
	return ""
}

func checkNovelAcceptedPieces(db *sql.DB, plan novelPlan, accepted int, complete bool) error {
	var pieces int
	if err := db.QueryRow(`SELECT COUNT(*) FROM desk_pieces`).Scan(&pieces); err != nil {
		return err
	}
	if pieces != len(plan.Chapters) {
		return fmt.Errorf("project has %d planned pieces, want %d", pieces, len(plan.Chapters))
	}
	if complete {
		var nonempty, heads int
		if err := db.QueryRow(`SELECT COUNT(*) FROM desk_pieces WHERE trim(text) <> ''`).Scan(&nonempty); err != nil {
			return err
		}
		if err := db.QueryRow(`SELECT COUNT(DISTINCT head_id) FROM desk_pieces`).Scan(&heads); err != nil {
			return err
		}
		if nonempty != len(plan.Chapters) || heads != len(plan.Chapters) {
			return fmt.Errorf("expected %d accepted chapters with distinct heads, got %d text and %d heads", len(plan.Chapters), nonempty, heads)
		}
		return nil
	}
	var nonempty int
	if err := db.QueryRow(`SELECT COUNT(*) FROM desk_pieces WHERE trim(text) <> ''`).Scan(&nonempty); err != nil {
		return err
	}
	if nonempty != accepted {
		return fmt.Errorf("expected %d durable accepted chapters, found %d", accepted, nonempty)
	}
	return nil
}

func checkNovelExportMatchesDB(db *sql.DB, exported []novelExportChapter) error {
	rows, err := db.Query(`
		SELECT p.title, v.text
		FROM desk_pieces p
		JOIN desk_versions v ON v.owner = p.owner AND v.id = p.head_id
		ORDER BY p.position`)
	if err != nil {
		return err
	}
	defer rows.Close()
	index := 0
	for rows.Next() {
		var title, text string
		if err := rows.Scan(&title, &text); err != nil {
			return err
		}
		if index >= len(exported) {
			return errors.New("database has more pieces than the export")
		}
		if title != exported[index].Title || strings.TrimSpace(text) != exported[index].Body {
			return fmt.Errorf("export chapter %d does not match the saved production revision", index+1)
		}
		index++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if index != len(exported) {
		return fmt.Errorf("export has %d chapters but database has %d", len(exported), index)
	}
	return nil
}

func checkNovelRunEvidence(db *sql.DB, plan novelPlan) ([]string, error) {
	var projectTitle string
	if err := db.QueryRow(`SELECT title FROM desk_projects`).Scan(&projectTitle); err != nil {
		return nil, err
	}
	if projectTitle != plan.Title {
		return nil, fmt.Errorf("production project title %q does not match plan %q", projectTitle, plan.Title)
	}
	rows, err := db.Query(`
		SELECT q.status, r.status, r.payload
		FROM desk_requests q
		JOIN studio_runs r ON r.id = q.run_id
		WHERE q.status = 'applied'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	models := map[string]bool{}
	count := 0
	for rows.Next() {
		var requestStatus, runStatus, payload string
		if err := rows.Scan(&requestStatus, &runStatus, &payload); err != nil {
			return nil, err
		}
		if requestStatus != "applied" || runStatus != "done" {
			return nil, fmt.Errorf("request is %s and run is %s, want applied and done", requestStatus, runStatus)
		}
		var run prose.Run
		if err := json.Unmarshal([]byte(payload), &run); err != nil {
			return nil, err
		}
		if !run.Request.LocalOnly || run.Request.Situation != "novel-chapter" {
			return nil, errors.New("accepted novel chapter was not a local-only novel-chapter request")
		}
		if strings.TrimSpace(run.Model) == "" || strings.EqualFold(run.Model, "fixture") {
			return nil, fmt.Errorf("accepted chapter has missing or fixture model %q", run.Model)
		}
		realStep := false
		for _, step := range run.Steps {
			if strings.TrimSpace(step.Provider) != "" && strings.TrimSpace(step.Model) != "" &&
				!strings.EqualFold(step.Provider, "fixture") && !strings.EqualFold(step.Model, "fixture") {
				realStep = true
				models[step.Provider+" / "+step.Model] = true
			}
		}
		if !realStep {
			return nil, errors.New("accepted chapter has no real local model provenance")
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if count != len(plan.Chapters) {
		return nil, fmt.Errorf("found %d applied novel chapter requests, want %d", count, len(plan.Chapters))
	}
	out := make([]string, 0, len(models))
	for model := range models {
		out = append(out, model)
	}
	return out, nil
}

func projectIDOr(id string) string { return id }

func writeNovelEditorialReview(sandbox string, plan novelPlan, projectID, exportPath string, totalWords int, chapters []novelChapterEvidence, models []string) (string, string, error) {
	reportPath := filepath.Join(sandbox, "editorial-review.md")
	summaryPath := filepath.Join(sandbox, "acceptance-summary.json")
	var b strings.Builder
	fmt.Fprintf(&b, "# Editorial review — %s\n\n", plan.Title)
	b.WriteString("**Human decision required. This sheet records mechanical acceptance evidence only. Do not approve automatically and do not publish from this file alone.**\n\n")
	b.WriteString("A disposable local-model acceptance pass has verified production project creation, checkpoint/resume, ordered handback and export. It has not judged whether the prose is good enough for adult readers. Read the exported manuscript in full, record specific page or paragraph evidence, and complete the review outside this harness.\n\n")
	b.WriteString("## Mechanical evidence\n\n")
	fmt.Fprintf(&b, "- Project: `%s`\n- Export: `%s`\n- Chapters: %d\n- Body words: %d (plan minimum 45,000)\n- Local model provenance: %s\n- Human review: required; automatic approval: false\n\n", projectID, exportPath, len(chapters), totalWords, strings.Join(models, ", "))
	b.WriteString("| # | Chapter | Words | Planned range | Anchors present |\n| --- | --- | ---: | ---: | --- |\n")
	for i, c := range chapters {
		fmt.Fprintf(&b, "| %d | %s | %d | %d–%d | %s |\n", i+1, c.Title, c.Words, c.Min, c.Max, strings.Join(c.Anchors, ", "))
	}
	b.WriteString("\n## Editorial quality rubric for adult readers\n\n")
	b.WriteString("Score each dimension 1–5 with a written reason and at least one specific passage reference. A score of 3 means publishable only after revision; 5 means outstanding within mainstream adult literary fiction. Do not average away a failing continuity or consent/safety-of-reader concern.\n\n")
	for _, item := range []string{
		"1. Adult-reader promise and engagement: Does the opening establish a specific world, voice and problem that makes an adult reader want the next page? Is there any flat exposition, filler or repeated summary?",
		"2. Coherence and consistency ledger: Check every date, number, name, object, location and character knowledge state against the plan's ledger (16-ton posting, N-14, 0.50/0.33 inch, seven-eighths and 1 1/8 inch crack, 31 children, 19 tons, 34-mile detour, $2.3M then $4.1M, 3-2 and 4-1 votes, May 2024). Flag any contradiction or unexplained knowledge.",
		"3. Character voice and interiority: Are Lena, Walt, Curtis, Priya, Verna, Emmett, Bernie, Doug, Martin, Hannah and Nate distinct in speech and behavior? Does Lena change through choices rather than authorial explanation? Quote two lines that prove or disprove distinct voices.",
		"4. Scene craft and prose quality: Does each chapter start in action, use concrete sensory and material detail, carry emotion through behavior, vary sentence rhythm and avoid clichés, melodrama, stock similes and repeated stage directions?",
		"5. Grounded stakes and consequence: Do safety, family, money, disability, transport and civic trust feel real rather than decorative? Are costs shown after decisions, including for people who disagree with Lena?",
		"6. Varied turns and pacing: Does the plot avoid a single repeated beat? Identify the turn in each act, check that setbacks change the facts or relationships, and flag any chapter that only restates the previous one.",
		"7. Originality and non-formulaic resolution: Does the ending follow from the book's specific evidence and compromises rather than a generic whistleblower triumph, collapse or redemption? Is the partial modular bridge, written reprimand and long repair earned?",
		"8. Technical plausibility: Are bridge inspection, ultrasound, dye penetrant, load posting, lab caveats, funding votes and temporary-crossing limits handled with credible restraint for a general adult reader? Flag any jargon that confuses or any engineering shortcut that breaks trust.",
		"9. Emotional and ethical maturity: Are father, brother, supervisor, board and community treated with adult complexity? Is there exploitation of disability, class or community for cheap effect? Are consequences taken seriously without moralizing?",
		"10. Ending and reread value: Does the final chapter resolve the central question without over-explaining? Is the last line earned? Would an adult reader recommend it, and what specific passage would they quote?",
	} {
		b.WriteString(item + "\n\n")
	}
	b.WriteString("## Human publication gate\n\n")
	b.WriteString("- [ ] A human editor has read the complete export, not only this sheet or excerpts.\n")
	b.WriteString("- [ ] Any prose, continuity, representation or adult-reader concern is recorded with a chapter and quoted passage.\n")
	b.WriteString("- [ ] Originality and rights review is complete; no copied text, real private data or unlicensed material is present.\n")
	b.WriteString("- [ ] The author or operator decides whether to revise, publish or discard the disposable acceptance copy.\n\n")
	b.WriteString("This harness never marks these boxes and never turns a mechanical pass into an editorial approval.\n")
	if err := os.WriteFile(reportPath, []byte(b.String()), 0600); err != nil {
		return "", "", err
	}
	summary := map[string]any{
		"title":                plan.Title,
		"projectId":            projectID,
		"export":               exportPath,
		"chapters":             len(chapters),
		"words":                totalWords,
		"minimumRequiredWords": 45000,
		"minPlannedWords":      sumNovelMin(chapters),
		"models":               models,
		"humanReview":          "required",
		"automaticApproval":    false,
		"editorialReviewSheet": reportPath,
		"reviewRubric":         filepath.Join("scripts", "novel-acceptance", "RUBRIC.md"),
		"recordedAt":           time.Now().UTC().Format(time.RFC3339),
		"chapterWordCounts":    novelWordCounts(chapters),
	}
	raw, err := json.MarshalIndent(summary, "", "  ")
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(summaryPath, append(raw, '\n'), 0600); err != nil {
		return "", "", err
	}
	return reportPath, summaryPath, nil
}

func sumNovelMin(chapters []novelChapterEvidence) int {
	total := 0
	for _, c := range chapters {
		total += c.Min
	}
	return total
}

func novelWordCounts(chapters []novelChapterEvidence) map[string]int {
	out := make(map[string]int, len(chapters))
	for _, c := range chapters {
		out[c.Title] = c.Words
	}
	return out
}
