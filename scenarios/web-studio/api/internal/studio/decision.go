package studio

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
)

func (s *Studio) buildExplainer(ctx context.Context, d Decision, w Work, v Version, compare *Version) (string, error) {
	img := func(version Version) string {
		candidates := []string{}
		if version.Media == "image" {
			candidates = append(candidates, filepath.Join(s.versionSnapshotDir(version.ID), filepath.FromSlash(version.Entry)))
		}
		dir := filepath.Join(s.dataDir, "captures", version.ID)
		candidates = append(candidates, filepath.Join(dir, "thumb.webp"), filepath.Join(dir, "desktop.webp"), filepath.Join(dir, "desktop.png"))
		for _, p := range candidates {
			if st, err := os.Stat(p); err == nil && !st.IsDir() && st.Size() < 1_500_000 {
				raw, err := os.ReadFile(p)
				if err != nil {
					continue
				}
				mime := "image/webp"
				if strings.HasSuffix(p, ".png") {
					mime = "image/png"
				}
				return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(raw)
			}
		}
		return ""
	}
	targetImg := img(v)
	beforeImg := ""
	if compare != nil {
		beforeImg = img(*compare)
	}
	esc := html.EscapeString
	var visuals strings.Builder
	if targetImg != "" {
		visuals.WriteString(`<div class="ws-figures">`)
		if beforeImg != "" {
			visuals.WriteString(`<figure><img src="` + beforeImg + `" alt=""><figcaption><span>` + esc(w.Title) + ` ` + esc(compare.Label) + `</span><span class="fid">` + esc(d.Fidelity) + `</span></figcaption></figure>`)
		}
		visuals.WriteString(`<figure><img src="` + targetImg + `" alt=""><figcaption><span>` + esc(w.Title) + ` ` + esc(v.Label) + `</span><span class="fid">` + esc(d.Fidelity) + `</span></figcaption></figure>`)
		visuals.WriteString(`</div>`)
	}
	var options strings.Builder
	for _, o := range d.Options {
		options.WriteString(`<div class="opt"><b>` + esc(o.Label) + `</b><small>` + esc(o.Effect) + `</small></div>`)
	}
	page := `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>` + esc(d.Question) + `</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6fa;--card:#ffffff;--fg:#101828;--muted:#586579;--line:#dde2eb;--primary:#2c46e0;--soft:#eef1ff}
@media (prefers-color-scheme:dark){:root{--bg:#0b1220;--card:#111b2e;--fg:#f3f6fc;--muted:#9fb0c9;--line:#24314a;--primary:#8ea2ff;--soft:#17213a}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:14px/1.5 Inter,system-ui,sans-serif;padding:16px}
.wrap{max-width:390px;margin:0 auto;display:flex;flex-direction:column;gap:12px}
.kicker{font:600 10px/1.3 ui-monospace,monospace;letter-spacing:.08em;text-transform:uppercase;color:var(--muted);display:flex;justify-content:space-between;gap:8px}
h1{font-size:21px;line-height:1.18;letter-spacing:-.02em;margin:0}
.lead{margin:0;color:var(--muted)}
.rec{background:var(--soft);border:1px solid color-mix(in srgb,var(--primary) 35%,var(--line));padding:10px 12px;border-radius:8px}
.rec span{display:block;font-size:9.5px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:var(--primary)}
.ws-figures{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}
figure{margin:0;display:flex;flex-direction:column;gap:4px;min-width:0}
figure img{width:100%;aspect-ratio:16/10;object-fit:cover;object-position:top;border:1px solid var(--line);border-radius:8px;background:var(--card)}
figcaption{display:flex;justify-content:space-between;gap:4px;font-size:10px;color:var(--muted)}
.fid{border:1px solid var(--line);border-radius:99px;padding:1px 5px;font:600 9px/1.4 ui-monospace,monospace;white-space:nowrap}
.opt{border:1px solid var(--line);background:var(--card);border-radius:8px;padding:9px 10px;display:flex;flex-direction:column;gap:2px}
.opt small{color:var(--muted);font-size:11.5px}
.what{border-top:1px solid var(--line);padding-top:8px}.what b{display:block;font-size:10px;letter-spacing:.05em;text-transform:uppercase;color:var(--muted);margin-bottom:2px}
details{font-size:11.5px;color:var(--muted);border-top:1px solid var(--line);padding-top:8px}
</style></head><body><div class="wrap">
<div class="kicker"><span>` + esc(w.Title) + ` · ` + esc(v.Label) + `</span><span>` + esc(d.Fidelity) + `</span></div>
<h1>` + esc(d.Question) + `</h1>
<p class="lead">` + esc(d.Rationale) + `</p>
<div class="rec"><span>Recommendation</span><b>` + esc(d.Recommendation) + `</b></div>
` + visuals.String() + `
` + options.String() + `
<div class="what"><b>What happens when you approve</b><p>` + esc(d.ApproveEffect) + `</p></div>
<p>Tap Choose, then send.</p>
<details><summary>Where these pictures come from</summary><p>Fidelity: <b>` + esc(d.Fidelity) + `</b>. Template: ` + esc(d.Template) + `. Exact versions: ` + esc(w.Title) + ` ` + esc(v.Label) + ` (sha ` + esc(shortHash(v.SourceHash)) + `). Packet: ` + esc(d.Packet) + `.</p></details>
</div></body></html>`
	if len(page) > 2*1024*1024 {
		return "", fmt.Errorf("composed explainer exceeds Notification Hub's 2 MiB limit")
	}
	return page, nil
}

func buildPacket(d Decision, w Work, v Version, compare *Version) string {
	var b strings.Builder
	b.WriteString("# Decision packet — " + w.Title + " " + v.Label + "\n\n")
	b.WriteString("## Question\n\n" + d.Question + "\n\n")
	b.WriteString("## Recommendation\n\n" + d.Recommendation + "\n\n")
	if d.Rationale != "" {
		b.WriteString("## Evidence\n\n" + d.Rationale + "\n\n")
	}
	b.WriteString("## Exact version\n\n")
	b.WriteString("- Work: `" + w.ID + "` (" + w.FormatLabel + ", " + w.ScopeLabel + ")\n")
	b.WriteString("- Version: `" + v.Label + "` (snapshot `" + v.ID + "`)\n")
	b.WriteString("- Source hash: `" + v.SourceHash + "`\n")
	if compare != nil {
		b.WriteString("- Compare baseline: `" + compare.Label + "` (source hash `" + compare.SourceHash + "`)\n")
	}
	if v.Capture != nil {
		b.WriteString("- Last capture: " + v.Capture.RanAt + " · " + v.Capture.Viewports + "\n")
	}
	if len(v.Findings) > 0 {
		b.WriteString("\n## Open findings to carry into the answer\n\n")
		for _, f := range v.Findings {
			if f.State == "resolved" || f.State == "dismissed" {
				continue
			}
			b.WriteString("- " + f.ID + " (" + f.Severity + ", " + f.Facet + "): " + f.Title + "\n")
		}
	}
	b.WriteString("\n## What each answer executes\n\n")
	for _, o := range d.Options {
		b.WriteString("- **" + o.Key + "** (" + o.Label + "): " + o.Effect + "\n")
	}
	b.WriteString("\n## What happens when you approve\n\n" + d.ApproveEffect + "\n")
	b.WriteString("\n## Provenance\n\n")
	b.WriteString("- Decision record: `" + d.ID + "`\n")
	b.WriteString("- Template: `" + d.Template + "`\n")
	b.WriteString("- Fidelity: `" + d.Fidelity + "`\n")
	b.WriteString("- Configured packet path: `" + d.Packet + "`\n")
	b.WriteString("- Delivery owner: Notification Hub. Record and write-back owner: Web Studio.\n")
	return b.String()
}

func (s *Studio) sendToHub(ctx context.Context, in DecisionInput, w Work, v Version, decisionID string) (string, error) {
	if database.IsTestMode(ctx) {
		return "", fmt.Errorf("notification hub is unavailable in isolated test mode")
	}
	var compare *Version
	if in.CompareLabel != "" {
		for i := range w.Versions {
			if w.Versions[i].Label == in.CompareLabel {
				compare = &w.Versions[i]
				break
			}
		}
	}
	rec := Decision{ID: decisionID, WorkID: w.ID, VersionLabel: v.Label, Template: in.Template, Fidelity: in.Fidelity, Question: in.Question, Recommendation: in.Recommendation, Rationale: in.Rationale, Packet: in.Packet, ApproveEffect: in.ApproveEffect, Form: in.Form, Options: in.Options}
	if rec.Template == "" {
		rec.Template = "ux-redesign"
	}
	if rec.Fidelity == "" {
		rec.Fidelity = "captured"
	}
	page, err := s.buildExplainer(ctx, rec, w, v, compare)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(s.dataDir, "decisions", decisionID)
	if in.DryRun {
		dir, err = storage.CreateTempDir(s.dataDir, ".decision-preview-*")
		if err != nil {
			return "", err
		}
		defer func() { _ = storage.RemoveTree(dir) }()
	}
	if err := storage.EnsureDirectory(dir, 0o700); err != nil {
		return "", err
	}
	pagePath := filepath.Join(dir, "decision.html")
	if err := storage.WriteFileAtomic(pagePath, []byte(page), 0o600); err != nil {
		return "", err
	}
	cli, err := exec.LookPath("notification-hub")
	if err != nil {
		return "", fmt.Errorf("notification-hub CLI not found: %w", err)
	}
	recommendKey := ""
	for _, o := range in.Options {
		if o.Key == "approve" {
			recommendKey = o.Key
			break
		}
	}
	if recommendKey == "" && len(in.Options) > 0 {
		recommendKey = in.Options[0].Key
	}
	args := []string{
		"conversations", "ask",
		"--subject-key", "web-studio-" + strings.ReplaceAll(decisionID, "_", "-"),
		"--question", in.Question,
		"--explainer", pagePath,
		"--recommend-reason", in.Recommendation,
		"--context-url", versionLink(w.ID, v.Label),
		"--from", "Web Studio",
		"--urgency", "normal",
		"--json",
	}
	if recommendKey != "" {
		args = append(args, "--recommend", recommendKey)
	}
	for _, o := range in.Options {
		args = append(args, "--option", o.Key+"="+o.Label)
	}
	// A decision form adds the Hub's typed controls (e.g. section_review) so the operator can
	// answer verdicts and notes on the notification itself, as in the work-details Feedback tab.
	if formPath := strings.TrimSpace(in.Form); formPath != "" {
		if _, statErr := os.Stat(formPath); statErr != nil {
			return "", fmt.Errorf("decision form not found: %s", formPath)
		}
		args = append(args, "--form", formPath)
	}
	packetPath := in.Packet
	if packetPath != "" {
		if _, statErr := os.Stat(packetPath); statErr != nil {
			generated := filepath.Join(dir, "BRIEF.md")
			if err := storage.WriteFileAtomic(generated, []byte(buildPacket(rec, w, v, compare)), 0o600); err == nil {
				packetPath = generated
			}
		}
		if packetPath != "" {
			if _, statErr := os.Stat(packetPath); statErr == nil {
				args = append(args, "--packet", packetPath)
			}
		}
	}
	if in.DryRun {
		args = append(args, "--dry-run")
	}
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, cli, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return "", fmt.Errorf("notification-hub ask failed: %s", msg)
	}
	if in.DryRun {
		return "dry-run", nil
	}
	askID := extractAskID(stdout.Bytes())
	if askID == "" {
		return "", fmt.Errorf("Hub returned no ask ID. Check delivery in Notification Hub before retrying")
	}
	return askID, nil
}

var askIDRe = regexp.MustCompile(`ask_id["']?\s*[:=]\s*["']?([A-Za-z0-9._:-]+)`)

func extractAskID(raw []byte) string {
	var doc map[string]any
	if json.Unmarshal(raw, &doc) == nil {
		if v, ok := doc["ask_id"].(string); ok {
			return v
		}
		if ask, ok := doc["ask"].(map[string]any); ok {
			if v, ok := ask["ask_id"].(string); ok {
				return v
			}
			if v, ok := ask["id"].(string); ok {
				return v
			}
		}
		if v, ok := doc["id"].(string); ok {
			return v
		}
	}
	if m := askIDRe.FindSubmatch(raw); len(m) == 2 {
		return string(m[1])
	}
	return ""
}

func (s *Studio) SendStoredDecision(ctx context.Context, id string, dryRun bool) (map[string]any, error) {
	d, err := s.GetDecision(ctx, id)
	if err != nil {
		return nil, err
	}
	w, err := s.GetWork(ctx, d.WorkID)
	if err != nil {
		return nil, err
	}
	v, _, err := s.GetVersionByID(ctx, d.WorkID+"--"+d.VersionLabel)
	if err != nil {
		return nil, err
	}
	in := DecisionInput{
		WorkID: d.WorkID, VersionLabel: d.VersionLabel, CompareLabel: d.CompareLabel,
		Template: d.Template, Question: d.Question, Recommendation: d.Recommendation,
		Rationale: d.Rationale, Packet: d.Packet, Fidelity: d.Fidelity,
		ApproveEffect: d.ApproveEffect, Form: d.Form, Options: d.Options, Send: true, DryRun: dryRun,
	}
	askID, err := s.sendToHub(ctx, in, w, v, d.ID)
	if err != nil {
		return nil, err
	}
	if !dryRun {
		if _, err := s.db.ExecContext(ctx, `UPDATE decisions SET hub_ask=?, hub_state='pending', sent_at=? WHERE id=?`, askID, time.Now().UTC().Format("Jan 2 · 15:04"), id); err != nil {
			return nil, err
		}
	}
	updated, _ := s.GetDecision(ctx, id)
	return map[string]any{"askId": askID, "dryRun": dryRun, "decision": updated}, nil
}

type answerMeta struct {
	Note        string
	Summary     string
	Body        string
	HubState    string
	AnsweredAt  string
	Ratings     map[string]int
	Markups     []map[string]any
	Attachments []map[string]any
}

func (s *Studio) answerDecision(ctx context.Context, id, answer string, meta answerMeta) (Decision, error) {
	d, err := s.GetDecision(ctx, id)
	if err != nil {
		return Decision{}, err
	}
	if d.Status == "answered" {
		return Decision{}, fmt.Errorf("decision is already answered")
	}
	validKey := ""
	for _, o := range d.Options {
		if o.Key == answer {
			validKey = o.Key
			break
		}
	}
	if validKey == "" {
		// Accept the human label from a Hub answer as a fallback.
		for _, o := range d.Options {
			if strings.EqualFold(strings.TrimSpace(o.Label), strings.TrimSpace(answer)) {
				validKey = o.Key
				break
			}
		}
	}
	if validKey == "" {
		return Decision{}, fmt.Errorf("option %q is not part of this decision", answer)
	}
	answer = validKey
	verdict := verdictForAnswer(answer, d.Options)
	w, _ := s.GetWork(ctx, d.WorkID)
	versionID := d.WorkID + "--" + d.VersionLabel
	var target *Version
	for i := range w.Versions {
		if w.Versions[i].Label == d.VersionLabel {
			target = &w.Versions[i]
			break
		}
	}
	if target != nil {
		notes := target.Feedback.Notes
		if note := strings.TrimSpace(meta.Note); note != "" {
			if strings.TrimSpace(notes) != "" {
				notes += "\n"
			}
			notes += "Hub answer note: " + note
		}
		if _, err := s.SaveFeedback(ctx, versionID, FeedbackInput{Verdict: verdict, Scores: target.Feedback.Scores, Notes: notes, Recorded: true, Markups: target.Feedback.Markups, Attachments: target.Feedback.Attachments}); err != nil {
			return Decision{}, err
		}
		body := strings.TrimSpace(meta.Body)
		if body == "" {
			body = strings.TrimSpace(meta.Summary)
		}
		if body == "" {
			body = strings.TrimSpace(meta.Note)
		}
		hubAnswer := strings.TrimSpace(meta.HubState) != "" || strings.TrimSpace(meta.AnsweredAt) != ""
		author, role := "You", "Operator"
		if hubAnswer {
			author, role = "Notification Hub", "Decision answer"
		}
		if body == "" && hubAnswer {
			body = "Decision answer: " + verdict
		}
		if _, err := s.AddFeedbackEntry(ctx, versionID, FeedbackEntryInput{
			Author: author, Role: role, Body: body, Verdict: verdict,
			Ratings: meta.Ratings, Markups: meta.Markups, Attachments: meta.Attachments,
		}); err != nil {
			return Decision{}, err
		}
		_, _ = s.db.ExecContext(ctx, `UPDATE versions SET status='reviewed' WHERE id=?`, versionID)
	}
	answeredAt := strings.TrimSpace(meta.AnsweredAt)
	if answeredAt == "" {
		answeredAt = time.Now().UTC().Format("Jan 2 · 15:04")
	} else if t, perr := time.Parse(time.RFC3339, answeredAt); perr == nil {
		answeredAt = t.UTC().Format("Jan 2 · 15:04")
	}
	answerNote := strings.TrimSpace(meta.Note)
	if answerNote == "" {
		answerNote = strings.TrimSpace(meta.Body)
	}
	answerSummary := strings.TrimSpace(meta.Summary)
	if answerSummary == "" {
		answerSummary = strings.TrimSpace(meta.Body)
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE decisions SET status='answered', answer=?, answer_note=?, answer_summary=?, answered_at=?, hub_state=COALESCE(NULLIF(?, ''), hub_state) WHERE id=?`,
		answer, answerNote, answerSummary, answeredAt, meta.HubState, id); err != nil {
		return Decision{}, err
	}
	return s.GetDecision(ctx, id)
}

func verdictForAnswer(answer string, options []DecisionOption) string {
	label := answer
	for _, o := range options {
		if o.Key == answer {
			label = strings.ToLower(o.Key + " " + o.Label)
			break
		}
	}
	label = strings.ToLower(label)
	switch {
	case strings.Contains(label, "approve") || label == "yes" || strings.Contains(label, "ship") || strings.Contains(label, "accept"):
		return "Approve"
	case strings.Contains(label, "promising") || strings.Contains(label, "fix first"):
		return "Promising"
	default:
		return "Needs work"
	}
}

// SyncDecisionFromHub reads the exact ask from Notification Hub and, if the
// operator has answered, writes that answer back to the decision record and
// the exact version's feedback. Hub remains the delivery/answer transport;
// Web Studio owns the record and write-back.
func (s *Studio) SyncDecisionFromHub(ctx context.Context, id string) (map[string]any, error) {
	if database.IsTestMode(ctx) {
		return nil, fmt.Errorf("notification hub is unavailable in isolated test mode")
	}
	d, err := s.GetDecision(ctx, id)
	if err != nil {
		return nil, err
	}
	if d.HubAsk == "" {
		return nil, fmt.Errorf("decision %s has not been delivered through Notification Hub", id)
	}
	if d.HubAsk == "dry-run" {
		return nil, fmt.Errorf("decision %s was only dry-run through Notification Hub; send it before syncing an answer", id)
	}
	cli, err := exec.LookPath("notification-hub")
	if err != nil {
		return nil, fmt.Errorf("notification-hub CLI not found: %w", err)
	}
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, cli, "conversations", "get", d.HubAsk, "--json")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return nil, fmt.Errorf("notification-hub get failed: %s", msg)
	}
	var doc map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		return nil, fmt.Errorf("notification-hub returned invalid json: %w", err)
	}
	ask, _ := doc["ask"].(map[string]any)
	if ask == nil {
		ask = doc
	}
	state := stringField(ask, "state")
	answer := stringField(ask, "answer")
	note := stringField(ask, "note")
	summary := stringField(ask, "answer_summary")
	answeredAt := stringField(ask, "answered_at")
	answerLabel := stringField(ask, "answer_label")

	if state != "" && state != d.HubState {
		_, _ = s.db.ExecContext(ctx, `UPDATE decisions SET hub_state=? WHERE id=?`, state, id)
	}
	if answer == "" && answerLabel == "" {
		updated, _ := s.GetDecision(ctx, id)
		return map[string]any{"synced": true, "changed": false, "hubState": state, "decision": updated}, nil
	}
	if d.Status == "answered" {
		updated, _ := s.GetDecision(ctx, id)
		return map[string]any{"synced": true, "changed": false, "hubState": state, "decision": updated}, nil
	}
	chosen := answer
	if chosen == "" {
		chosen = answerLabel
	}
	// Prefer an exact option key match, then fall back to label matching done
	// inside answerDecision.
	matched := ""
	for _, o := range d.Options {
		if o.Key == chosen {
			matched = o.Key
			break
		}
	}
	if matched == "" {
		for _, o := range d.Options {
			if strings.EqualFold(o.Label, chosen) || strings.EqualFold(o.Label, answerLabel) {
				matched = o.Key
				break
			}
		}
	}
	if matched == "" {
		return nil, fmt.Errorf("Hub answer %q does not match an option on decision %s", chosen, id)
	}
	// Include the label in the summary fallback if Hub didn't send one.
	if summary == "" && answerLabel != "" {
		summary = "Answer: " + answerLabel
	}
	updated, err := s.answerDecision(ctx, id, matched, answerMeta{
		Note: note, Summary: summary, HubState: state, AnsweredAt: answeredAt,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"synced": true, "changed": true, "hubState": state, "decision": updated}, nil
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}
