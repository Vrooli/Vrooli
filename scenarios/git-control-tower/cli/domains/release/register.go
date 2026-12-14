// Package release exposes the Release Desk from the command line. Every
// command reads or drafts through GCT's typed ReleaseDeskService: opening a
// desk reads two local branches, AI stages return text only, and nothing here
// fetches, checks out, merges, commits, pushes, publishes or writes a file.
// Saving docs/releases/vX.Y.Z.md stays a human UI action (see manifest
// "omitted").
package release

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"git-control-tower/cli/internal/callerheader"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	"github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
)

var clientFactory = func(core *cliapp.ScenarioApp) release_v1connect.ReleaseDeskServiceClient {
	client, base := cliapp.NewConnectHTTPClientWithTimeout(core, 70*time.Second)
	return release_v1connect.NewReleaseDeskServiceClient(client, base, connect.WithInterceptors(callerheader.New()))
}

// Register builds the manifest's "release" group. Request fields are read
// from the same flag names the manifest declares.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	desk := cliapp.ProtoOperational(deskCall, deskReport)
	bindings := map[string]cliapp.PrimitiveHandler{
		"ReleaseDeskService.OpenDesk":               cliapp.ProtoOperational(openDesk, deskReport),
		"ReleaseDeskService.ListDesks":              cliapp.ProtoOperational(listDesks, listReport),
		"ReleaseDeskService.GetDesk":                desk,
		"ReleaseDeskService.CheckDesk":              cliapp.ProtoOperational(checkDesk, movementReport),
		"ReleaseDeskService.ListMovedCommits":       cliapp.ProtoOperational(movedCommits, movedReport),
		"ReleaseDeskService.RefreshDesk":            cliapp.ProtoOperational(refreshDesk, deskReport),
		"ReleaseDeskService.GetArea":                cliapp.ProtoOperational(getArea, areaReport),
		"ReleaseDeskService.ReadAreaEvidence":       cliapp.ProtoOperational(readEvidence, evidenceReport),
		"ReleaseDeskService.StartAreaSummaries":     cliapp.ProtoOperational(startAreas, deskReport),
		"ReleaseDeskService.CancelAreaSummaries":    cliapp.ProtoOperational(cancelAreas, deskReport),
		"ReleaseDeskService.ProposeThemes":          cliapp.ProtoOperational(proposeThemes, deskReport),
		"ReleaseDeskService.WriteDraft":             cliapp.ProtoOperational(writeDraft, deskReport),
		"ReleaseDeskService.RegenerateSection":      cliapp.ProtoOperational(regenerate, deskReport),
		"ReleaseDeskService.ResolveSectionProposal": cliapp.ProtoOperational(resolveProposal, deskReport),
		"ReleaseDeskService.EditSection":            cliapp.ProtoOperational(editSection, deskReport),
		"ReleaseDeskService.ResolvePrivacyFinding":  cliapp.ProtoOperational(resolvePrivacy, deskReport),
		"ReleaseDeskService.SetReleaseVersion":      cliapp.ProtoOperational(setVersion, deskReport),
		"ReleaseDeskService.GetHandoff":             cliapp.ProtoOperational(handoff, handoffReport),
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "release", bindings)
}

func client(ctx cliapp.OperationContext) release_v1connect.ReleaseDeskServiceClient {
	return clientFactory(ctx.Core())
}

func required(ctx cliapp.OperationContext, names ...string) error {
	var missing []string
	for _, name := range names {
		if strings.TrimSpace(ctx.Flag(name)) == "" {
			missing = append(missing, "--"+name)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%s required", strings.Join(missing, ", "))
	}
	return nil
}

func revision(ctx cliapp.OperationContext) (uint64, error) {
	raw := strings.TrimSpace(ctx.Flag("revision"))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("--revision must be a whole number")
	}
	return value, nil
}

func deskRequest(ctx cliapp.OperationContext) (*v1.GetDeskRequest, error) {
	if err := required(ctx, "desk"); err != nil {
		return nil, err
	}
	return &v1.GetDeskRequest{RepositoryId: ctx.Flag("repo-id"), DeskId: strings.TrimSpace(ctx.Flag("desk"))}, nil
}

func unary[Req any, Resp any](call func(context.Context, *connect.Request[Req]) (*connect.Response[Resp], error), req *Req) (*Resp, error) {
	resp, err := call(context.Background(), connect.NewRequest(req))
	if err != nil {
		return nil, err
	}
	return resp.Msg, nil
}

func openDesk(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	if err := required(ctx, "base", "head"); err != nil {
		return nil, err
	}
	return unary(client(ctx).OpenDesk, &v1.OpenDeskRequest{RepositoryId: ctx.Flag("repo-id"), BaseRef: ctx.Flag("base"), HeadRef: ctx.Flag("head")})
}

func listDesks(ctx cliapp.OperationContext) (*v1.ListDesksResponse, error) {
	return unary(client(ctx).ListDesks, &v1.ListDesksRequest{RepositoryId: ctx.Flag("repo-id")})
}

func deskCall(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).GetDesk, req)
}

func checkDesk(ctx cliapp.OperationContext) (*v1.DeskMovement, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).CheckDesk, req)
}

func movedCommits(ctx cliapp.OperationContext) (*v1.ListMovedCommitsResponse, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).ListMovedCommits, req)
}

func cancelAreas(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).CancelAreaSummaries, req)
}

func handoff(ctx cliapp.OperationContext) (*v1.ReleaseHandoff, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).GetHandoff, req)
}

func refreshDesk(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	rev, err := revision(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).RefreshDesk, &v1.RefreshDeskRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, ExpectedRevision: rev})
}

func getArea(ctx cliapp.OperationContext) (*v1.ReleaseArea, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "area"); err != nil {
		return nil, err
	}
	return unary(client(ctx).GetArea, &v1.GetAreaRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, AreaKey: ctx.Flag("area")})
}

func readEvidence(ctx cliapp.OperationContext) (*v1.ReadAreaEvidenceResponse, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "area"); err != nil {
		return nil, err
	}
	var size int64
	if raw := strings.TrimSpace(ctx.Flag("page-size")); raw != "" {
		if size, err = strconv.ParseInt(raw, 10, 32); err != nil || size < 1 || size > 500 {
			return nil, fmt.Errorf("--page-size must be between 1 and 500")
		}
	}
	kind := strings.ToLower(strings.TrimSpace(ctx.Flag("kind")))
	if kind != "" && kind != "files" && kind != "commits" {
		return nil, fmt.Errorf("--kind must be files or commits")
	}
	return unary(client(ctx).ReadAreaEvidence, &v1.ReadAreaEvidenceRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, AreaKey: ctx.Flag("area"), Kind: kind, PageToken: ctx.Flag("page-token"), PageSize: int32(size)})
}

func startAreas(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "request-key"); err != nil {
		return nil, err
	}
	tier := strings.ToLower(strings.TrimSpace(ctx.Flag("tier")))
	if tier != "" && tier != "fast" && tier != "strong" {
		return nil, fmt.Errorf("--tier must be fast or strong")
	}
	return unary(client(ctx).StartAreaSummaries, &v1.StartAreaSummariesRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, RequestKey: ctx.Flag("request-key"), Tier: tier, AreaKeys: ctx.FlagValues("area")})
}

func proposeThemes(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "request-key"); err != nil {
		return nil, err
	}
	return unary(client(ctx).ProposeThemes, &v1.ProposeThemesRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, RequestKey: ctx.Flag("request-key"), Note: ctx.Flag("note")})
}

func writeDraft(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "request-key"); err != nil {
		return nil, err
	}
	return unary(client(ctx).WriteDraft, &v1.WriteDraftRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, RequestKey: ctx.Flag("request-key"), Note: ctx.Flag("note")})
}

func regenerate(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "section", "request-key"); err != nil {
		return nil, err
	}
	return unary(client(ctx).RegenerateSection, &v1.RegenerateSectionRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, SectionId: ctx.Flag("section"), RequestKey: ctx.Flag("request-key"), Note: ctx.Flag("note")})
}

func resolveProposal(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "section"); err != nil {
		return nil, err
	}
	rev, err := revision(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).ResolveSectionProposal, &v1.ResolveSectionProposalRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, SectionId: ctx.Flag("section"), Accept: ctx.BoolFlag("accept"), ExpectedRevision: rev})
}

func editSection(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	titleOnly := ctx.BoolFlag("title-only")
	if titleOnly {
		if err := required(ctx, "title"); err != nil {
			return nil, err
		}
	} else if err := required(ctx, "section"); err != nil {
		return nil, err
	}
	rev, err := revision(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).EditSection, &v1.EditSectionRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, SectionId: ctx.Flag("section"), Heading: ctx.Flag("heading"), Markdown: ctx.Flag("markdown"), TitleOnly: titleOnly, Title: ctx.Flag("title"), ExpectedRevision: rev})
}

func resolvePrivacy(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "finding", "action"); err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(ctx.Flag("action")))
	if action != "remove" && action != "keep" {
		return nil, fmt.Errorf("--action must be remove or keep")
	}
	rev, err := revision(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).ResolvePrivacyFinding, &v1.ResolvePrivacyFindingRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, FindingId: ctx.Flag("finding"), Action: action, ExpectedRevision: rev})
}

func setVersion(ctx cliapp.OperationContext) (*v1.ReleaseDesk, error) {
	req, err := deskRequest(ctx)
	if err != nil {
		return nil, err
	}
	if err := required(ctx, "version"); err != nil {
		return nil, err
	}
	rev, err := revision(ctx)
	if err != nil {
		return nil, err
	}
	return unary(client(ctx).SetReleaseVersion, &v1.SetReleaseVersionRequest{RepositoryId: req.RepositoryId, DeskId: req.DeskId, Version: ctx.Flag("version"), ExpectedRevision: rev})
}

// --- reports ---------------------------------------------------------------

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

func next(d *v1.ReleaseDesk, verb string, rest ...string) string {
	return strings.Join(append([]string{"git-control-tower release", verb, "--repo-id", d.GetRepositoryId(), "--desk", d.GetId()}, rest...), " ")
}

func deskReport(_ cliapp.OperationContext, d *v1.ReleaseDesk) cliapp.OperationalReport {
	t := d.GetTotals()
	status := []string{
		fmt.Sprintf("Desk %s (revision %d): %s ← %s", d.GetId(), d.GetRevision(), d.GetBase().GetRef(), d.GetHead().GetRef()),
		fmt.Sprintf("Pinned %s @ %s and %s @ %s; %s", d.GetBase().GetRef(), short(d.GetBase().GetCommit()), d.GetHead().GetRef(), short(d.GetHead().GetCommit()), strings.ReplaceAll(d.GetMergeState(), "_", " ")),
		fmt.Sprintf("%d commits, %d areas (%d new, %d changed, %d removed), %d files", t.GetCommits(), t.GetAreas(), t.GetNewAreas(), t.GetChangedAreas(), t.GetRemovedAreas(), t.GetFilesChanged()),
	}
	if v := d.GetVersion(); v != "" {
		status = append(status, "Version: "+v)
	}
	report := cliapp.OperationalReport{Status: status}
	if a := d.GetRun().GetAreas(); a != nil && a.GetTotal() > 0 {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Area summaries", Items: []string{
			fmt.Sprintf("%s: %d of %d done (%d cached), %d running, %d queued, %d failed", a.GetState(), a.GetSucceeded(), a.GetTotal(), a.GetCached(), a.GetRunning(), a.GetQueued(), a.GetFailed()),
		}})
		if w := a.GetWaiting(); w != "" {
			report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Waiting", Items: []string{w}})
		}
	}
	if th := d.GetThemes(); len(th.GetThemes()) > 0 {
		items := make([]string, 0, len(th.GetThemes()))
		for _, theme := range th.GetThemes() {
			items = append(items, fmt.Sprintf("%s: %s (%d areas)", theme.GetName(), theme.GetTagline(), len(theme.GetAreaKeys())))
		}
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Themes", Items: items})
	}
	if dr := d.GetDraft(); dr.GetTitle() != "" {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Draft", Items: []string{dr.GetTitle(), fmt.Sprintf("%d sections, %d words, %d edited by you", len(dr.GetSections()), dr.GetWordCount(), dr.GetEditedSections())}})
	}
	if p := d.GetPrivacy(); p != nil && len(p.GetFindings()) > 0 {
		items := []string{}
		for _, f := range p.GetFindings() {
			if f.GetResolution() == "" {
				items = append(items, fmt.Sprintf("%s [%s] %s: %q", f.GetId(), f.GetCategory(), f.GetSectionHeading(), f.GetExcerpt()))
			}
		}
		if len(items) > 0 {
			report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Privacy check: open findings", Items: items})
		}
	}
	if m := d.GetMovement(); m.GetMoved() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Branch moved", Items: []string{m.GetDetail()}})
		report.NextSteps = append(report.NextSteps, next(d, "refresh", "--revision", strconv.FormatUint(d.GetRevision(), 10)))
	}
	areaState := d.GetRun().GetAreas().GetState()
	switch {
	case areaState == "running" || areaState == "cancelling":
		report.NextSteps = append(report.NextSteps, next(d, "get")+"   # each read advances the run; summaries continue while someone reads the desk")
	case d.GetRun().GetAreas().GetTotal() == 0:
		report.NextSteps = append(report.NextSteps, next(d, "summarize", "--request-key", "<key>"))
	case len(d.GetThemes().GetThemes()) == 0:
		report.NextSteps = append(report.NextSteps, next(d, "themes", "--request-key", "<key>"))
	case d.GetDraft().GetTitle() == "":
		report.NextSteps = append(report.NextSteps, next(d, "draft", "--request-key", "<key>"))
	default:
		report.NextSteps = append(report.NextSteps, next(d, "handoff"))
	}
	return report
}

func listReport(_ cliapp.OperationContext, r *v1.ListDesksResponse) cliapp.OperationalReport {
	if len(r.GetDesks()) == 0 {
		return cliapp.OperationalReport{Status: []string{"No release desks yet."}, NextSteps: []string{"git-control-tower release open --base master --head <branch>"}}
	}
	items := make([]string, 0, len(r.GetDesks()))
	for _, d := range r.GetDesks() {
		items = append(items, fmt.Sprintf("%s  %s ← %s @ %s  updated %s", d.GetId(), d.GetBaseRef(), d.GetHeadRef(), short(d.GetHeadCommit()), d.GetUpdatedAt()))
	}
	return cliapp.OperationalReport{Status: []string{fmt.Sprintf("%d release desks", len(items))}, Triage: []cliapp.TriageGroup{{Heading: "Desks", Items: items}}}
}

func movementReport(_ cliapp.OperationContext, m *v1.DeskMovement) cliapp.OperationalReport {
	if !m.GetMoved() {
		return cliapp.OperationalReport{Status: []string{"Neither branch moved since the desk was pinned."}}
	}
	report := cliapp.OperationalReport{Status: []string{m.GetDetail(), fmt.Sprintf("%d new commits; %d areas affected", m.GetNewCommits(), len(m.GetAffectedAreaKeys()))}}
	if len(m.GetAffectedAreaKeys()) > 0 {
		report.Triage = []cliapp.TriageGroup{{Heading: "Affected areas", Items: m.GetAffectedAreaKeys()}}
	}
	report.NextSteps = []string{"Refresh the desk to re-pin; your edits and themes are kept and only affected areas are redone."}
	return report
}

func commitLine(c *v1.ReleaseEvidenceCommit) string {
	return fmt.Sprintf("%s %s (%s)", short(c.GetCommit()), c.GetTitle(), c.GetAuthor())
}

func movedReport(_ cliapp.OperationContext, r *v1.ListMovedCommitsResponse) cliapp.OperationalReport {
	items := make([]string, 0, len(r.GetCommits()))
	for _, c := range r.GetCommits() {
		items = append(items, commitLine(c))
	}
	status := fmt.Sprintf("%d new commits", len(items))
	if r.GetTruncated() {
		status += " (list truncated)"
	}
	return cliapp.OperationalReport{Status: []string{status}, Triage: []cliapp.TriageGroup{{Heading: "Commits", Items: items}}}
}

func areaReport(_ cliapp.OperationContext, a *v1.ReleaseArea) cliapp.OperationalReport {
	row, facts, summary := a.GetRow(), a.GetFacts(), a.GetSummary()
	report := cliapp.OperationalReport{Status: []string{
		fmt.Sprintf("%s (%s, %s): summary %s", row.GetKey(), row.GetKind(), row.GetChange(), row.GetSummaryState()),
		fmt.Sprintf("%d files, +%d −%d lines, %d commits (%d without description)", row.GetFilesChanged(), facts.GetLinesAdded(), facts.GetLinesRemoved(), facts.GetCommits(), facts.GetCommitsWithoutDescription()),
	}}
	if summary.GetTagline() != "" {
		claims := []string{summary.GetTagline()}
		for i, c := range summary.GetClaims() {
			claims = append(claims, fmt.Sprintf("#%d %s [%s]", i+1, c.GetText(), strings.Join(c.GetSourceIds(), ", ")))
		}
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Summary", Items: claims})
	}
	if summary.GetError() != "" {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Last attempt", Items: []string{summary.GetError()}})
	}
	if len(a.GetSources()) > 0 {
		items := make([]string, 0, len(a.GetSources()))
		for _, s := range a.GetSources() {
			items = append(items, fmt.Sprintf("%s %s: %s", s.GetId(), s.GetKind(), s.GetTitle()))
		}
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Sources", Items: items})
	}
	return report
}

func evidenceReport(_ cliapp.OperationContext, r *v1.ReadAreaEvidenceResponse) cliapp.OperationalReport {
	items := []string{}
	for _, f := range r.GetFiles() {
		items = append(items, fmt.Sprintf("%s %s +%d −%d", f.GetStatus(), f.GetPath(), f.GetLinesAdded(), f.GetLinesRemoved()))
	}
	for _, c := range r.GetCommits() {
		items = append(items, commitLine(c))
	}
	report := cliapp.OperationalReport{Status: []string{fmt.Sprintf("%d of %d shown", len(items), r.GetTotal())}, Triage: []cliapp.TriageGroup{{Heading: "Evidence", Items: items}}}
	if r.GetNextPageToken() != "" {
		report.NextSteps = []string{"Next page: --page-token " + r.GetNextPageToken()}
	}
	return report
}

func handoffReport(_ cliapp.OperationContext, h *v1.ReleaseHandoff) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{
		"Title: " + h.GetTitle(),
		fmt.Sprintf("Version: %s (suggested %s: %s)", h.GetVersion(), h.GetSuggestedVersion(), h.GetVersionReason()),
		fmt.Sprintf("%d words; privacy check %s", h.GetWordCount(), map[bool]string{true: "passed", false: "has open findings"}[h.GetPrivacy().GetPassed()]),
	}}
	if h.GetCompareUrl() != "" {
		report.Status = append(report.Status, "Compare: "+h.GetCompareUrl())
	} else {
		report.Status = append(report.Status, "GitHub comparison unavailable. Check the remote, local branch pins, and draft evidence.")
	}
	if h.GetCopyUnlocked() {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Body (Markdown)", Items: []string{h.GetBodyMarkdown()}})
	} else {
		report.Triage = append(report.Triage, cliapp.TriageGroup{Heading: "Copy locked", Items: []string{h.GetCopyLockedReason()}})
	}
	report.NextSteps = []string{"Saving " + h.GetReleasePath() + " is a human action in the Release Desk UI; it creates one unstaged file.", "GitHub publishing: " + h.GetGithubPublish().GetReason()}
	return report
}
