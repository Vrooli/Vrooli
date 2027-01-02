package shops

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"deployment-manager/internal/authz"
	"deployment-manager/readiness"
	"deployment-manager/shared"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/discovery"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release"
	desk "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/release/release_v1connect"
)

type noteLine struct {
	Text   string `json:"text"`
	Commit string `json:"commit"`
}
type noteDraft struct {
	Base  string     `json:"base"`
	Head  string     `json:"head"`
	Lines []noteLine `json:"lines"`
}
type noteRequest struct {
	App      string `json:"app"`
	Profile  string `json:"profile"`
	Approval string `json:"approval_id"`
	Digest   string `json:"digest"`
}

var commitID = regexp.MustCompile("^[a-f0-9]{40}([a-f0-9]{24})?$")

func (q noteRequest) matches(review *readiness.Review) bool {
	if review == nil || review.Status != readiness.ReviewApproved || q.App == "" || q.Profile == "" || q.Approval == "" || q.Approval != review.Key {
		return false
	}

	return websiteReviewMismatch(q.file(), review.Identity) == ""
}

func (q noteRequest) file() ramp.ShopRequest {
	return ramp.ShopRequest{App: q.App, Profile: q.Profile, ApprovalID: q.Approval, Digest: q.Digest, Channel: "stable", Platform: "linux"}
}

// OpenDesk may persist a comparison in Git Control Tower. Only an explicit
// request opens one. The caller never supplies repository paths or revisions.
func (h *Handler) notes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if authz.RequireWrite(r.Context()) != nil {
		shared.JSONError(w, "You need permission to draft notes.", 403)
		return
	}
	site, ok := h.Adapters[mux.Vars(r)["shop"]].(Website)
	if !ok || site.Reviews == nil || site.Releases == nil || site.Config == nil {
		http.NotFound(w, r)
		return
	}
	var q noteRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || q.Digest == "" {
		shared.JSONError(w, "Choose an approved file.", 400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	review, err := site.Reviews.Get(ctx, q.Approval)
	if err != nil || !q.matches(review) {
		shared.JSONError(w, "Check the approved version for this app.", 409)
		return
	}

	cfg, err := site.Config.Get(ctx, q.Profile)
	if err != nil {
		shared.JSONError(w, "Cannot check the approved website.", 503)
		return
	}
	if _, reason := site.approvedFile(ctx, q.file(), cfg, review.Identity); reason != "" {
		shared.JSONError(w, reason, 409)
		return
	}

	draft := noteDraft{Base: review.PredecessorCommit, Head: review.Identity.CandidateCommit, Lines: []noteLine{}}
	draft.respond(ctx, w, q.App, review.ComparisonMode == readiness.ComparisonComparable)
}

func (draft noteDraft) respond(ctx context.Context, w http.ResponseWriter, app string, comparable bool) {
	if !comparable || !commitID.MatchString(draft.Base) || !commitID.MatchString(draft.Head) || draft.Base == draft.Head {
		shared.JSONError(w, "This review has no previous version to compare.", 409)
		return
	}
	url, err := discovery.ResolveScenarioURLDefault(ctx, "git-control-tower")
	if err != nil || draft.compare(ctx, desk.NewReleaseDeskServiceClient(http.DefaultClient, url), app) != nil {
		shared.JSONError(w, "Git Control Tower could not compare these versions.", 503)
		return
	}
	shared.JSONOK(w, draft)
}

func (d *noteDraft) compare(ctx context.Context, client desk.ReleaseDeskServiceClient, app string) error {
	opened, err := client.OpenDesk(ctx, connect.NewRequest(&pb.OpenDeskRequest{BaseRef: d.Base, HeadRef: d.Head}))
	if err != nil {
		return err
	}
	s := opened.Msg

	if !d.matchesDesk(s) {
		return errors.New("unverified comparison")
	}
	for _, area := range s.Areas {
		if area.Kind != "scenario" || area.Path != "scenarios/"+app || area.Key == "" {
			continue
		}
		page, err := client.ReadAreaEvidence(ctx, connect.NewRequest(&pb.ReadAreaEvidenceRequest{RepositoryId: s.RepositoryId, DeskId: s.Id, AreaKey: area.Key, Kind: "commits", PageSize: 100, ExpectedMergeBase: d.Base, ExpectedHead: d.Head}))
		if err != nil {
			return err
		}
		d.Lines = customerLines(page.Msg.Commits, app, len(s.Areas) == 1)
		break
	}
	return nil
}

// Only offer short feature, fix and performance subjects scoped to this
// app. Multi-app commits can appear in the evidence for every touched area.
var changeTitle = regexp.MustCompile(`(?i)^(feat|fix|perf)(?:\(([^)]+)\))?!?:\s*(.+)$`)
var editorialRisk = regexp.MustCompile("(?i)(https?:|[@`<>/\\\\=]|[a-z0-9_-]{32}|\\b(password|token|secret|credential|api.key)\\b)")

func customerLines(commits []*pb.ReleaseEvidenceCommit, app string, singleArea bool) []noteLine {
	lines := []noteLine{}
	seen := map[string]bool{}
	for _, c := range commits {
		title := customerTitle(c, app, singleArea)
		if title == "" || seen[strings.ToLower(title)] {
			continue
		}
		seen[strings.ToLower(title)] = true
		runes := []rune(title)
		runes[0] = unicode.ToUpper(runes[0])
		text := string(runes)
		if !strings.ContainsAny(text[len(text)-1:], ".!?") {
			text += "."
		}
		lines = append(lines, noteLine{Text: text, Commit: c.Commit})
		if len(lines) == 3 {
			break
		}
	}
	return lines
}

func customerTitle(c *pb.ReleaseEvidenceCommit, app string, singleArea bool) string {
	m := changeTitle.FindStringSubmatch(strings.TrimSpace(c.GetTitle()))
	if len(m) == 0 || (m[2] != app && !(singleArea && m[2] == "")) || !commitID.MatchString(c.Commit) {
		return ""
	}
	title := strings.TrimSpace(m[3])
	if title == "" || len(title) > 125 || editorialRisk.MatchString(title) || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return ""
	}

	return title
}

func (d noteDraft) matchesDesk(s *pb.ReleaseDesk) bool {
	return s.GetBase().GetCommit() == d.Base &&
		s.GetHead().GetCommit() == d.Head &&
		s.MergeBase == d.Base &&
		s.MergeState == "fast_forward" &&
		s.RepositoryId != "" &&
		s.Id != ""
}
