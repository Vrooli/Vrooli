package prose

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestManuscriptAuditBookLive exercises the whole-book manuscript continuity
// audit through AuditManuscriptContinuity with an isolated Studio and a real
// loopback AI Gateway. It reads only the explicitly provided plan and
// manuscript inputs and writes private JSON receipts. Enable with
// PROSE_STORY_AUDIT_BOOK_LIVE=1. Configure the loopback Gateway with
// AI_GATEWAY_URL and provide PROSE_STORY_AUDIT_PLAN. Provide at least one of
// PROSE_STORY_AUDIT_ORIGINAL or PROSE_STORY_AUDIT_REVISED. Receipts land in
// PROSE_STORY_AUDIT_OUT when set, otherwise in a private temporary directory.
func TestManuscriptAuditBookLive(t *testing.T) {
	if os.Getenv("PROSE_STORY_AUDIT_BOOK_LIVE") != "1" {
		t.Skip("set PROSE_STORY_AUDIT_BOOK_LIVE=1 to run the opt-in whole-book local Gateway audit")
	}
	gatewayURL := strings.TrimSpace(os.Getenv("AI_GATEWAY_URL"))
	require.NotEmpty(t, gatewayURL, "AI_GATEWAY_URL must point at the local AI Gateway")
	parsed, err := url.Parse(gatewayURL)
	require.NoError(t, err)
	require.Contains(t, []string{"http", "https"}, parsed.Scheme)
	require.Empty(t, parsed.User)
	host := parsed.Hostname()
	require.True(t, host == "127.0.0.1" || host == "localhost" || host == "::1", "gateway must be loopback, got %q", host)

	planPath := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_PLAN"))
	require.NotEmpty(t, planPath, "PROSE_STORY_AUDIT_PLAN must point at an explicit plan JSON file")
	outDir := strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_OUT"))
	if outDir == "" {
		outDir = t.TempDir()
	}
	require.NoError(t, os.MkdirAll(outDir, 0700))

	planRaw, err := os.ReadFile(planPath)
	require.NoError(t, err)
	var plan struct {
		Title    string `json:"title"`
		Chapters []struct {
			Title string `json:"title"`
		} `json:"chapters"`
	}
	require.NoError(t, json.Unmarshal(planRaw, &plan))
	require.GreaterOrEqual(t, len(plan.Chapters), 2, "whole-book acceptance needs a multi-chapter plan")
	require.LessOrEqual(t, len(plan.Chapters), 500, "whole-book acceptance plan has an implausible chapter count")
	titles := make([]string, len(plan.Chapters))
	for i := range plan.Chapters {
		titles[i] = plan.Chapters[i].Title
		require.NotEmpty(t, titles[i])
	}
	planStrings := bookAuditStringsFromJSON(t, planRaw)
	planLineCount := strings.Count(string(planRaw), "\n") + 1

	studio := NewStudio(NewWithGateway(nil, HTTPGateway{BaseURL: gatewayURL}))

	cases := []struct {
		name, env, file string
	}{}
	if strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_ORIGINAL")) != "" {
		cases = append(cases, struct{ name, env, file string }{name: "original", env: "PROSE_STORY_AUDIT_ORIGINAL", file: "original-book.json"})
	}
	if strings.TrimSpace(os.Getenv("PROSE_STORY_AUDIT_REVISED")) != "" {
		cases = append(cases, struct{ name, env, file string }{name: "revised", env: "PROSE_STORY_AUDIT_REVISED", file: "revised-book.json"})
	}
	require.NotEmpty(t, cases, "provide PROSE_STORY_AUDIT_ORIGINAL and/or PROSE_STORY_AUDIT_REVISED")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyPath := strings.TrimSpace(os.Getenv(tc.env))
			require.NotEmpty(t, copyPath)
			copyRaw, err := os.ReadFile(copyPath)
			require.NoError(t, err)
			copyText := string(copyRaw)
			windows, err := bookAuditChapterWindows(copyText, titles)
			require.NoError(t, err)

			started := time.Now()
			result, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{
				Plan: string(planRaw), Manuscript: copyText, Chapter: 0,
			})
			require.NoError(t, err)

			receipt := filepath.Join(outDir, tc.file)
			_ = os.Remove(receipt)
			receiptBytes, err := json.MarshalIndent(result, "", "  ")
			require.NoError(t, err)
			receiptBytes = append(receiptBytes, '\n')
			require.NoError(t, os.WriteFile(receipt, receiptBytes, 0600))
			require.NoError(t, os.Chmod(receipt, 0600))
			info, err := os.Stat(receipt)
			require.NoError(t, err)
			require.Equal(t, os.FileMode(0600), info.Mode().Perm())

			var decoded ManuscriptAuditResponse
			persisted, err := os.ReadFile(receipt)
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(persisted, &decoded))
			result = decoded

			require.Equal(t, "manuscript-continuity-audit", result.Workflow)
			require.Equal(t, "complete", result.Status, "receipt %s: %s", receipt, result.UnavailableReason)
			require.Equal(t, plan.Title, result.PlanTitle)
			require.Equal(t, bookAuditDigest(planRaw), result.PlanSHA256)
			require.Equal(t, bookAuditDigest(copyRaw), result.ManuscriptSHA256)
			require.Equal(t, "write.default", result.Role)
			require.NotEmpty(t, result.Provider)
			require.NotEmpty(t, result.Model)
			require.NotContains(t, strings.ToLower(result.Provider), "fixture")
			require.NotContains(t, strings.ToLower(result.Model), "fixture")
			require.True(t, result.LocalOnly)
			require.False(t, result.CPUOnly)
			require.False(t, result.Uploaded)
			require.False(t, result.Stored)
			require.False(t, result.AutomaticApproval)
			require.Equal(t, "required", result.HumanReview)
			require.Equal(t, "none", result.Decision)
			require.Equal(t, "none", result.Guarantee)
			require.NotEmpty(t, result.Notice)

			require.Equal(t, len(titles), result.Summary.ChaptersRequested)
			require.Equal(t, len(titles), result.Summary.ChaptersAudited)
			require.Len(t, result.Chapters, len(titles))
			totalFindings, totalSkipped := 0, 0
			for i, chapter := range result.Chapters {
				chapterNumber := i + 1
				require.Equal(t, chapterNumber, chapter.Chapter)
				require.Equal(t, titles[i], chapter.Title)
				require.Equal(t, "complete", chapter.Status, "chapter %d unavailable: %s", chapterNumber, chapter.UnavailableReason)
				require.Equal(t, result.Provider, chapter.Provider)
				require.Equal(t, result.Model, chapter.Model)
				require.Equal(t, windows[chapterNumber].headingLine, chapter.HeadingLine)
				require.NotNil(t, chapter.Findings)
				window := windows[chapterNumber]
				for j, finding := range chapter.Findings {
					require.Equal(t, chapterNumber, finding.Chapter, "chapter %d finding %d", chapterNumber, j)
					require.Equal(t, chapter.Title, finding.ChapterTitle, "chapter %d finding %d", chapterNumber, j)
					require.NotEmpty(t, finding.Kind, "chapter %d finding %d", chapterNumber, j)
					require.Contains(t, []string{"blocking", "major", "minor"}, finding.Severity, "chapter %d finding %d", chapterNumber, j)
					require.NotEmpty(t, finding.Summary, "chapter %d finding %d", chapterNumber, j)
					require.NotEmpty(t, finding.Explanation, "chapter %d finding %d", chapterNumber, j)
					require.NotEmpty(t, finding.PlanField, "chapter %d finding %d", chapterNumber, j)
					require.GreaterOrEqual(t, finding.PlanLine, 0)
					require.LessOrEqual(t, finding.PlanLine, planLineCount)

					require.NotEmpty(t, finding.ActualQuote, "chapter %d finding %d", chapterNumber, j)
					require.Greater(t, finding.Line, 0, "chapter %d finding %d", chapterNumber, j)
					require.GreaterOrEqual(t, finding.EndLine, finding.Line, "chapter %d finding %d", chapterNumber, j)
					require.Greater(t, finding.ChapterLine, 0, "chapter %d finding %d", chapterNumber, j)
					require.Equal(t, finding.Line-chapter.HeadingLine+1, finding.ChapterLine, "chapter %d finding %d", chapterNumber, j)
					require.True(t, bookAuditFindingInChapter(copyText, window, finding),
						"chapter %d finding %d: actualQuote/lines do not locate in chapter body", chapterNumber, j)

					require.NotEmpty(t, finding.PlanQuote, "chapter %d finding %d", chapterNumber, j)
					planHit := false
					for _, field := range planStrings {
						if strings.Contains(field, finding.PlanQuote) {
							planHit = true
							break
						}
					}
					require.True(t, planHit, "chapter %d finding %d: planQuote is absent from plan fields", chapterNumber, j)
				}
				totalFindings += len(chapter.Findings)
				totalSkipped += len(chapter.Skipped)
			}
			require.Equal(t, totalFindings, result.Summary.Assertions)
			require.Equal(t, totalSkipped, result.Summary.Skipped)
			t.Logf("%s: chapters=%d assertions=%d skipped=%d provider=%s model=%s elapsed=%s receipt=%s",
				tc.name, result.Summary.ChaptersAudited, result.Summary.Assertions, result.Summary.Skipped,
				result.Provider, result.Model, time.Since(started).Round(time.Second), receipt)
		})
	}
}

func envOrDefault(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func bookAuditDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type bookAuditChapterWindow struct {
	headingLine int
	bodyStart   int
	bodyEnd     int
}

func bookAuditChapterWindows(text string, titles []string) (map[int]bookAuditChapterWindow, error) {
	type heading struct {
		title            string
		bodyStart, start int
		line             int
	}
	headings := []heading{}
	pos, line := 0, 1
	fenceChar, fenceLen := byte(0), 0
	fenceRest := func(raw string) string {
		spaces := 0
		for spaces < len(raw) && spaces < 3 && raw[spaces] == ' ' {
			spaces++
		}
		return raw[spaces:]
	}
	for pos <= len(text) {
		offset := strings.IndexByte(text[pos:], '\n')
		end, next := len(text), len(text)
		if offset >= 0 {
			end, next = pos+offset, pos+offset+1
		}
		raw := strings.TrimSuffix(text[pos:end], "\r")
		if fenceChar != 0 {
			rest := fenceRest(raw)
			n := 0
			for n < len(rest) && rest[n] == fenceChar {
				n++
			}
			if n >= fenceLen && strings.Trim(rest[n:], " \t") == "" {
				fenceChar, fenceLen = 0, 0
			}
		} else {
			rest := fenceRest(raw)
			if len(rest) >= 3 && (rest[0] == '`' || rest[0] == '~') {
				char, n := rest[0], 0
				for n < len(rest) && rest[n] == char {
					n++
				}
				if n >= 3 && (char != '`' || strings.IndexByte(rest[n:], '`') < 0) {
					fenceChar, fenceLen = char, n
				} else if strings.HasPrefix(raw, "## ") {
					headings = append(headings, heading{title: strings.TrimSpace(raw[3:]), start: pos, bodyStart: next, line: line})
				}
			} else if strings.HasPrefix(raw, "## ") {
				headings = append(headings, heading{title: strings.TrimSpace(raw[3:]), start: pos, bodyStart: next, line: line})
			}
		}
		if offset < 0 {
			break
		}
		pos, line = next, line+1
	}
	matches := func(headingTitle string, index int) []int {
		matched := []int{}
		for i, title := range titles {
			if bookAuditHeadingMatches(headingTitle, title, i+1) {
				matched = append(matched, i+1)
			}
		}
		return matched
	}
	windows := make(map[int]bookAuditChapterWindow, len(titles))
	for i, title := range titles {
		found := []int{}
		for h := range headings {
			if bookAuditHeadingMatches(headings[h].title, title, i+1) {
				found = append(found, h)
			}
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("chapter %d heading not found: %q", i+1, title)
		}
		if len(found) > 1 {
			return nil, fmt.Errorf("chapter %d heading %q is ambiguous: %d headings match", i+1, title, len(found))
		}
		h := found[0]
		if planHits := matches(headings[h].title, i+1); len(planHits) > 1 {
			return nil, fmt.Errorf("chapter %d heading %q matches multiple planned chapters %v", i+1, title, planHits)
		}
		bodyEnd := len(text)
		if h+1 < len(headings) {
			bodyEnd = headings[h+1].start
		}
		windows[i+1] = bookAuditChapterWindow{
			headingLine: headings[h].line,
			bodyStart:   headings[h].bodyStart,
			bodyEnd:     bodyEnd,
		}
	}
	return windows, nil
}

func bookAuditHeadingMatches(title, target string, chapter int) bool {
	title, target = strings.TrimSpace(title), strings.TrimSpace(target)
	if title == target {
		return true
	}
	if base, ok := bookAuditStripNumber(title, chapter); ok && base == target {
		return true
	}
	if base, ok := bookAuditStripNumber(target, chapter); ok && base == title {
		return true
	}
	return false
}

func bookAuditStripNumber(text string, chapter int) (string, bool) {
	dot := strings.Index(text, ". ")
	if dot <= 0 || text[0] == '0' {
		return "", false
	}
	digits := text[:dot]
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return "", false
		}
	}
	if digits != fmt.Sprintf("%d", chapter) {
		return "", false
	}
	base := strings.TrimSpace(text[dot+2:])
	if base == "" {
		return "", false
	}
	return base, true
}

func bookAuditFindingInChapter(text string, window bookAuditChapterWindow, finding ManuscriptAuditFinding) bool {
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

func bookAuditStringsFromJSON(t *testing.T, raw []byte) []string {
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
	require.NotEmpty(t, out)
	return out
}
