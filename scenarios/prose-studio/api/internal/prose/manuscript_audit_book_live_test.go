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
// loopback AI Gateway. It reads only the explicitly provided synthetic
// originals and writes private JSON receipts. Enable with
// PROSE_STORY_AUDIT_BOOK_LIVE=1. Configure the loopback Gateway with
// AI_GATEWAY_URL; input paths default to the synthetic load-rating evidence
// files under /tmp/prose5/spec/implementation-evidence/load-rating and can be
// overridden with PROSE_STORY_AUDIT_PLAN, PROSE_STORY_AUDIT_ORIGINAL and
// PROSE_STORY_AUDIT_REVISED. Receipts land in PROSE_STORY_AUDIT_OUT (default
// /tmp/prose5/live/bookprobe).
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

	baseDir := "/tmp/prose5/spec/implementation-evidence/load-rating"
	planPath := envOrDefault("PROSE_STORY_AUDIT_PLAN", filepath.Join(baseDir, "novel-plan.json"))
	outDir := envOrDefault("PROSE_STORY_AUDIT_OUT", "/tmp/prose5/live/bookprobe")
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
	require.Len(t, plan.Chapters, 24, "whole-book acceptance expects 24 planned chapters")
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
	}{
		{name: "novel", env: "PROSE_STORY_AUDIT_ORIGINAL", file: "novel-book.json"},
		{name: "reading-copy", env: "PROSE_STORY_AUDIT_REVISED", file: "reading-copy-book.json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			copyPath := envOrDefault(tc.env, filepath.Join(baseDir, map[string]string{
				"novel":        "novel.md",
				"reading-copy": "reading-copy.md",
			}[tc.name]))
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

			require.Equal(t, 24, result.Summary.ChaptersRequested)
			require.Equal(t, 24, result.Summary.ChaptersAudited)
			require.Len(t, result.Chapters, 24)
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
	for pos <= len(text) {
		offset := strings.IndexByte(text[pos:], '\n')
		end, next := len(text), len(text)
		if offset >= 0 {
			end, next = pos+offset, pos+offset+1
		}
		raw := strings.TrimSuffix(text[pos:end], "\r")
		if strings.HasPrefix(raw, "## ") {
			headings = append(headings, heading{title: strings.TrimSpace(raw[3:]), start: pos, bodyStart: next, line: line})
		}
		if offset < 0 {
			break
		}
		pos, line = next, line+1
	}
	windows := make(map[int]bookAuditChapterWindow, len(titles))
	for i, title := range titles {
		found := -1
		for h := range headings {
			if headings[h].title == title {
				found = h
				break
			}
		}
		if found < 0 {
			return nil, fmt.Errorf("chapter %d heading not found", i+1)
		}
		bodyEnd := len(text)
		if found+1 < len(headings) {
			bodyEnd = headings[found+1].start
		}
		windows[i+1] = bookAuditChapterWindow{
			headingLine: headings[found].line,
			bodyStart:   headings[found].bodyStart,
			bodyEnd:     bodyEnd,
		}
	}
	return windows, nil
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
