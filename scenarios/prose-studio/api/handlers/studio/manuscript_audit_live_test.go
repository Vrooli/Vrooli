package studio

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	"prose-studio/internal/prose"
)

// TestManuscriptAuditLive exercises the built CLI and production HTTP handler
// against a real loopback AI Gateway. It writes only private local receipts;
// the temporary server has no database or library. Enable with
// PROSE_STORY_AUDIT_LIVE=1 and provide PROSE_MANUSCRIPT_CLI, AI_GATEWAY_URL,
// PROSE_STORY_AUDIT_PLAN, and at least one of PROSE_STORY_AUDIT_ORIGINAL or
// PROSE_STORY_AUDIT_REVISED. Set PROSE_STORY_AUDIT_CHAPTER to choose a
// 1-based chapter (default 3 when available, otherwise 1). Receipts land in
// PROSE_STORY_AUDIT_OUT when set, otherwise in a private temporary directory.
func TestManuscriptAuditLive(t *testing.T) {
	if os.Getenv("PROSE_STORY_AUDIT_LIVE") != "1" {
		t.Skip("set PROSE_STORY_AUDIT_LIVE=1 to run the opt-in local Gateway audit")
	}
	gatewayURL := strings.TrimSpace(os.Getenv("AI_GATEWAY_URL"))
	require.NotEmpty(t, gatewayURL, "AI_GATEWAY_URL must point at the local AI Gateway")
	parsed, err := url.Parse(gatewayURL)
	require.NoError(t, err)
	host := parsed.Hostname()
	require.True(t, host == "127.0.0.1" || host == "localhost" || host == "::1", "gateway must be loopback, got %q", host)
	binary := strings.TrimSpace(os.Getenv("PROSE_MANUSCRIPT_CLI"))
	require.NotEmpty(t, binary)
	require.True(t, filepath.IsAbs(binary))
	planPath := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_PLAN"))
	require.NotEmpty(t, planPath, "PROSE_STORY_AUDIT_PLAN must point at an explicit plan JSON file")
	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	var plan struct {
		Title    string `json:"title"`
		Chapters []struct {
			Title string `json:"title"`
		} `json:"chapters"`
	}
	require.NoError(t, json.Unmarshal(planRaw, &plan))
	require.GreaterOrEqual(t, len(plan.Chapters), 2, "audit acceptance needs a multi-chapter plan")
	require.LessOrEqual(t, len(plan.Chapters), 500, "audit acceptance plan has an implausible chapter count")
	titles := make([]string, len(plan.Chapters))
	for i := range plan.Chapters {
		titles[i] = strings.TrimSpace(plan.Chapters[i].Title)
		require.NotEmpty(t, titles[i])
	}
	planStrings := auditStringsFromJSON(t, planRaw)
	outDir := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_OUT"))
	if outDir == "" {
		outDir = t.TempDir()
	}
	require.NoError(t, os.MkdirAll(outDir, 0700))
	targetChapter := 3
	if len(titles) < targetChapter {
		targetChapter = 1
	}
	if raw := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_CHAPTER")); raw != "" {
		targetChapter, err = strconv.Atoi(raw)
		require.NoError(t, err)
		require.GreaterOrEqual(t, targetChapter, 1)
		require.LessOrEqual(t, targetChapter, len(titles))
	}

	studio := prose.NewStudio(prose.NewWithGateway(nil, prose.HTTPGateway{BaseURL: gatewayURL}))
	router := mux.NewRouter()
	Module(studio).Mount(router)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	cases := []struct {
		name, env, file string
		requireOwen     bool
	}{}
	if strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_ORIGINAL")) != "" {
		cases = append(cases, struct {
			name, env, file string
			requireOwen     bool
		}{name: "original", env: "PROSE_STORY_AUDIT_ORIGINAL", file: fmt.Sprintf("original-chapter%d.json", targetChapter), requireOwen: targetChapter == 3})
	}
	if strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_REVISED")) != "" {
		cases = append(cases, struct {
			name, env, file string
			requireOwen     bool
		}{name: "revised", env: "PROSE_STORY_AUDIT_REVISED", file: fmt.Sprintf("revised-chapter%d.json", targetChapter)})
	}
	require.NotEmpty(t, cases, "provide PROSE_STORY_AUDIT_ORIGINAL and/or PROSE_STORY_AUDIT_REVISED")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyPath := strings.TrimSpace(os.Getenv(tc.env))
			require.NotEmpty(t, copyPath)
			copyRaw, err := os.ReadFile(copyPath)
			require.NoError(t, err)
			copyText := string(copyRaw)
			window, err := auditLiveChapterWindow(copyText, titles[targetChapter-1], targetChapter)
			require.NoError(t, err)
			receipt := filepath.Join(outDir, tc.file)
			_ = os.Remove(receipt)
			args := []string{"--api-base", server.URL, "write", "manuscript", "audit",
				"--plan", planPath, "--copy", copyPath, "--chapter", strconv.Itoa(targetChapter), "--out", receipt}
			cmd := exec.CommandContext(t.Context(), binary, args...)
			var stderr strings.Builder
			cmd.Stderr = &stderr
			output, err := cmd.Output()
			require.NoError(t, err, stderr.String())
			require.NotEmpty(t, output)
			info, err := os.Stat(receipt)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), info.Mode().Perm())
			var result prose.ManuscriptAuditResponse
			receiptBytes, err := os.ReadFile(receipt)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(receiptBytes, &result))
			require.Equal(t, "manuscript-continuity-audit", result.Workflow)
			require.Equal(t, "complete", result.Status)
			require.True(t, result.LocalOnly)
			require.False(t, result.CPUOnly)
			require.False(t, result.Uploaded)
			require.False(t, result.Stored)
			require.False(t, result.AutomaticApproval)
			require.Equal(t, "required", result.HumanReview)
			require.Equal(t, "none", result.Decision)
			require.Equal(t, "none", result.Guarantee)
			require.NotEmpty(t, result.Provider)
			require.NotEmpty(t, result.Model)
			require.NotContains(t, strings.ToLower(result.Provider), "fixture")
			require.Len(t, result.Chapters, 1)
			chapter := result.Chapters[0]
			require.Equal(t, 3, chapter.Chapter)
			require.Equal(t, "complete", chapter.Status)
			require.Equal(t, targetChapter, chapter.Chapter)
			require.Equal(t, titles[targetChapter-1], chapter.Title)
			require.Equal(t, window.headingLine, chapter.HeadingLine)
			require.NotNil(t, chapter.Findings)
			require.Equal(t, len(chapter.Findings), result.Summary.Assertions)
			owen := false
			for _, finding := range chapter.Findings {
				require.Equal(t, targetChapter, finding.Chapter)
				require.Equal(t, chapter.Title, finding.ChapterTitle)
				require.NotEmpty(t, finding.ActualQuote)
				require.True(t, auditLiveFindingInChapter(copyText, window, finding),
					"actualQuote and lines must locate in chapter body: %q", finding.ActualQuote)
				require.NotEmpty(t, finding.PlanQuote)
				planHit := false
				for _, field := range planStrings {
					if strings.Contains(field, finding.PlanQuote) {
						planHit = true
						break
					}
				}
				require.True(t, planHit, "planQuote must occur in the plan: %q", finding.PlanQuote)
				require.Greater(t, finding.Line, 0)
				require.GreaterOrEqual(t, finding.EndLine, finding.Line)
				require.Greater(t, finding.ChapterLine, 0)
				require.Equal(t, finding.Line-chapter.HeadingLine+1, finding.ChapterLine)
				joined := strings.ToLower(strings.Join([]string{finding.Summary, finding.Explanation, finding.ActualQuote, finding.PlanQuote}, " "))
				if strings.Contains(joined, "owen") && (strings.Contains(joined, "2019") || strings.Contains(joined, "died") || strings.Contains(joined, "dead") || strings.Contains(joined, "three years")) {
					owen = true
				}
			}
			if tc.requireOwen {
				require.NotEmpty(t, chapter.Findings)
				require.True(t, owen, "chapter 3 audit must flag the Owen death/age conflict; receipt %s", receipt)
			}
			t.Logf("%s: %d findings, %d skipped, provider=%s model=%s receipt=%s",
				tc.name, len(chapter.Findings), len(chapter.Skipped), result.Provider, result.Model, receipt)
		})
	}
}

type auditLiveWindow struct {
	headingLine int
	bodyStart   int
	bodyEnd     int
}

func auditLiveChapterWindow(text, title string, chapter int) (auditLiveWindow, error) {
	type heading struct {
		title            string
		start, bodyStart int
		line             int
	}
	headings := []heading{}
	pos, line := 0, 1
	fenceChar, fenceLen := byte(0), 0
	strip := func(raw string) string {
		n := 0
		for n < len(raw) && n < 3 && raw[n] == ' ' {
			n++
		}
		return raw[n:]
	}
	for pos <= len(text) {
		offset := strings.IndexByte(text[pos:], '\n')
		end, next := len(text), len(text)
		if offset >= 0 {
			end, next = pos+offset, pos+offset+1
		}
		raw := strings.TrimSuffix(text[pos:end], "\r")
		if fenceChar != 0 {
			rest := strip(raw)
			n := 0
			for n < len(rest) && rest[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.Trim(rest[n:], " \t") == "" {
				fenceChar, fenceLen = 0, 0
			}
		} else if rest := strip(raw); len(rest) >= 3 && (rest[0] == '`' || rest[0] == '~') {
			char, n := rest[0], 0
			for n < len(rest) && rest[n] == char {
				n++
			}
			if n >= 3 && (char != '`' || strings.IndexByte(rest[n:], '`') < 0) {
				fenceChar, fenceLen = char, n
			}
		} else if strings.HasPrefix(raw, "## ") {
			headings = append(headings, heading{title: strings.TrimSpace(raw[3:]), start: pos, bodyStart: next, line: line})
		}
		if offset < 0 {
			break
		}
		pos, line = next, line+1
	}
	matches := func(h string) bool {
		plain := strings.TrimSpace(h)
		target := strings.TrimSpace(title)
		if plain == target {
			return true
		}
		stripNum := func(s string) (string, bool) {
			dot := strings.Index(s, ". ")
			if dot <= 0 || s[0] == '0' || s[:dot] != strconv.Itoa(chapter) {
				return "", false
			}
			b := strings.TrimSpace(s[dot+2:])
			return b, b != ""
		}
		if b, ok := stripNum(plain); ok && b == target {
			return true
		}
		if b, ok := stripNum(target); ok && b == plain {
			return true
		}
		return false
	}
	found := -1
	count := 0
	for i := range headings {
		if matches(headings[i].title) {
			found = i
			count++
		}
	}
	if count == 0 {
		return auditLiveWindow{}, fmt.Errorf("chapter %d heading not found: %q", chapter, title)
	}
	if count > 1 {
		return auditLiveWindow{}, fmt.Errorf("chapter %d heading %q is ambiguous", chapter, title)
	}
	bodyEnd := len(text)
	if found+1 < len(headings) {
		bodyEnd = headings[found+1].start
	}
	return auditLiveWindow{headingLine: headings[found].line, bodyStart: headings[found].bodyStart, bodyEnd: bodyEnd}, nil
}

func auditLiveFindingInChapter(text string, window auditLiveWindow, finding prose.ManuscriptAuditFinding) bool {
	body := text[window.bodyStart:window.bodyEnd]
	for offset := 0; offset < len(body); {
		index := strings.Index(body[offset:], finding.ActualQuote)
		if index < 0 {
			return false
		}
		start := offset + index
		absStart := window.bodyStart + start
		absEnd := absStart + len(finding.ActualQuote)
		line := 1 + strings.Count(text[:absStart], "\n")
		endLine := 1 + strings.Count(text[:absEnd], "\n")
		chapterLine := line - window.headingLine + 1
		if line == finding.Line && endLine == finding.EndLine && chapterLine == finding.ChapterLine {
			return true
		}
		offset = start + 1
	}
	return false
}

func auditStringsFromJSON(t *testing.T, raw []byte) []string {
	t.Helper()
	var value any
	require.NoError(t, json.Unmarshal(raw, &value))
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			out = append(out, x)
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			for _, item := range x {
				walk(item)
			}
		}
	}
	walk(value)
	if len(out) == 0 {
		t.Fatalf("%s", fmt.Sprintf("plan had no strings: %d bytes", len(raw)))
	}
	return out
}
