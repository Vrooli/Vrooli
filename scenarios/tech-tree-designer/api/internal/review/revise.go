package review

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/vrooli/api-core/identity"
	atlas "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	planningpb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/planning"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"

	"tech-tree-designer/internal/artifact"
	"tech-tree-designer/internal/planning"
)

const schemas = "packages/proto/schemas/"
const local = "Atlas"

func actorName(ctx context.Context) string {
	if p, ok := identity.PrincipalFromContext(ctx); ok && p.Subject != "" {
		return p.Subject
	}
	return "Local workspace"
}

var planPin = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,160}@[a-fA-F0-9]{64}$`)
var privatePath = regexp.MustCompile(`(?i)(^|[/._-])(secrets?|credentials?|tokens?|passwords?|private|generated|gen|dist|node_modules|vendor|runtime|coverage|data|backup|env|keys?)([./_-]|$)`)

// Resolve kinds and owners here. Neither a client-supplied owner nor an
// extension alone can select a privileged publication route.
func classify(name string) (*pb.Entry, error) {
	e := &pb.Entry{Path: name}
	if strings.HasPrefix(name, "atlas/") {
		parts := strings.SplitN(name, "/", 3)
		if len(parts) != 3 || len(parts[2]) > 256 || strings.TrimSpace(parts[2]) == "" || strings.IndexFunc(parts[2], unicode.IsControl) >= 0 {
			return nil, invalid("a mapping requires an exact document ID")
		}
		switch parts[1] {
		case "connection", "decision", "tile", "release":
			e.Kind = parts[1]
			e.Owner = local
			return e, nil
		default:
			return nil, denied("unsupported authored change")
		}
	}
	if artifact.ProgramDefinition(name) && !privatePath.MatchString(path.Base(name)) {
		e.Owner, e.Kind = "Program Runtime", "program"
		return e, nil
	}
	if !artifact.SafePath(name) || privatePath.MatchString(name) {
		return nil, denied("unsupported path. Select a document, requirement, experience, skill, program or source schema")
	}
	ext := path.Ext(name)
	parts := strings.Split(name, "/")
	if strings.HasPrefix(name, schemas) && len(parts) >= 5 && ext == ".proto" {
		e.Kind = "protocol"
		e.Owner = "Proto"
		return e, nil
	}
	rel := name
	switch parts[0] {
	case "docs":
		e.Owner = "Project"
	case "scenarios", "resources", "packages":
		if len(parts) < 3 {
			return nil, invalid("choose a file below the selected owner")
		}
		e.Owner = parts[0] + "/" + parts[1]
		rel = strings.Join(parts[2:], "/")
	default:
		if len(parts) != 1 {
			return nil, denied("unsupported repository root")
		}
		e.Owner = "Project"
	}
	switch {
	case strings.HasPrefix(rel, "skills/") && ext == ".md":
		e.Owner = "Prompt Manager"
		e.Kind = "skill"
	case strings.HasPrefix(rel, "requirements/") && (ext == ".json" || ext == ".md"):
		e.Kind = "requirements"
	case strings.HasPrefix(rel, "experience/") && (ext == ".json" || ext == ".md"):
		e.Kind = "experience"
	case ext == ".md" && (strings.HasPrefix(rel, "docs/") || !strings.Contains(rel, "/")):
		e.Kind = "document"
	default:
		return nil, denied("unsupported artifact type or location for %s", name)
	}
	return e, nil
}

func finding(level, code, msg string) *pb.Finding {
	return &pb.Finding{Severity: level, Code: code, Message: msg}
}

func (s *Service) ReviseProposal(ctx context.Context, r *pb.ReviseProposalRequest) (*pb.Proposal, error) {
	return s.mutate(ctx, r, func(hash string) (uint32, error) {
		if r.WorldId == "" || r.WorldRevision == 0 || strings.TrimSpace(r.Title) == "" {
			return 0, invalid("choose a world revision and a proposal title")
		}
		if len(r.Title) > 240 || len(r.Rationale) > 8192 || len(r.Acceptance) > 4096 {
			return 0, limit("shorten the title, rationale or acceptance criteria")
		}
		if r.PlanRef != "" && !planPin.MatchString(r.PlanRef) {
			return 0, invalid("use plan-slug@full-content-hash to pin an exact Plan Manager revision")
		}
		if err := artifact.CheckText(r.Title + "\n" + r.Rationale + "\n" + r.Acceptance); err != nil {
			return 0, denied("%v", err)
		}
		if len(r.Entries) == 0 {
			return 0, invalid("add at least one proposed change")
		}
		if len(r.Entries) > artifact.MaxEntries {
			return 0, limit("a proposal may contain at most 200 entries")
		}
		var parent *pb.Proposal
		if r.ExpectedRevision != 0 {
			p, err := s.GetProposal(ctx, &pb.GetProposalRequest{Id: r.Id, Revision: r.ExpectedRevision})
			if err != nil {
				return 0, err
			}
			if p.HeadRevision != r.ExpectedRevision || p.Summary.WorldId != r.WorldId {
				return 0, conflict("amend the current revision within its original world")
			}
			if pending(p) {
				return 0, precondition("resolve outstanding owner acknowledgements before amending")
			}
			parent = p
		}
		var one int
		err := s.db.QueryRowContext(ctx, "SELECT 1 FROM atlas_commit WHERE world_id=? AND revision=?", r.WorldId, r.WorldRevision).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, missing("the requested world revision is unavailable")
		}
		if err != nil {
			return 0, err
		}
		p := &pb.Proposal{
			Summary:        &pb.ProposalSummary{Id: r.Id, Revision: r.ExpectedRevision + 1, WorldId: r.WorldId, WorldRevision: r.WorldRevision, CreatedAt: stamp(), Title: strings.TrimSpace(r.Title), EntryCount: uint32(len(r.Entries))},
			ParentRevision: r.ExpectedRevision, Author: actorName(ctx), Repository: s.repository(), Rationale: r.Rationale, PlanRef: r.PlanRef, Acceptance: r.Acceptance,
		}
		seen := map[string]bool{}
		content := map[string]string{}
		total := 0
		repo := false
		for _, in := range r.Entries {
			if err := ctx.Err(); err != nil {
				return 0, err
			}
			e, err := classify(in.GetPath())
			if err != nil {
				return 0, err
			}
			if len(in.Requires) > 32 {
				return 0, limit("an entry may require at most 32 earlier changes")
			}
			deps := map[string]bool{}
			for _, dep := range in.Requires {
				if !seen[dep] || deps[dep] {
					return 0, invalid("dependencies must name distinct earlier entries in this proposal")
				}
				if e.Owner != local && strings.HasPrefix(dep, "atlas/") {
					return 0, invalid("repository changes must precede authored changes")
				}
				deps[dep] = true
			}
			for previous := range seen {
				a, b := strings.ToLower(previous), strings.ToLower(in.Path)
				if a == b || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/") {
					return 0, invalid("overlapping or ambiguous selections")
				}
			}
			seen[in.Path] = true
			e.Requires = in.Requires
			repo = repo || e.Owner != local
			err = s.prepareEntry(ctx, p.Summary, entryAt(parent, in.Path), e, in, content)
			if err != nil {
				return 0, err
			}
			total += int(e.Size + e.BaseSize)
			if total > artifact.MaxScope {
				return 0, limit("proposed and base text exceed 64 MiB")
			}
			p.Entries = append(p.Entries, e)
		}
		if repo {
			p.Limitations = append(p.Limitations, finding("warning", "owner_validation", "Atlas checks text and JSON syntax and compiles proposed protocols. Publication requires a separate owner decision. Verify behavior after application."))
			if s.authority == nil {
				p.Limitations = append(p.Limitations, finding("warning", "authority_unavailable", "Publication authority is unavailable in this workspace."))
			}
		}
		if r.PlanRef != "" {
			p.Limitations = append(p.Limitations, finding("warning", "plan_reference", "The Plan Manager reference is pinned as supplied. Its authority and availability remain unverified."))
		}
		if err := s.validateContracts(ctx, p.Entries, content); err != nil {
			return 0, err
		}
		p.Summary.ManifestDigest = digest(marshal(p))
		data := marshal(p)
		if len(data) > 512<<10 {
			return 0, limit("manifest exceeds 512 KiB. Reduce scope or split the proposal")
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, `INSERT INTO review_revision(id,revision,world,manifest,summary)
   SELECT ?,?,?,?,? WHERE COALESCE((SELECT MAX(revision) FROM review_revision WHERE id=?),0)=?`,
			r.Id, p.Summary.Revision, r.WorldId, data, marshal(p.Summary), r.Id, r.ExpectedRevision)
		if err != nil {
			return 0, err
		}
		if count, _ := result.RowsAffected(); count != 1 {
			return 0, conflict("proposal changed. Reload before amending")
		}
		for id, text := range content {
			if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO review_content(digest,content) VALUES(?,?)", id, []byte(text)); err != nil {
				return 0, err
			}
		}
		if err = record(ctx, tx, r, hash, p.Summary.Revision); err != nil {
			return 0, err
		}
		if err = checkCapacity(ctx, tx); err != nil {
			return 0, err
		}
		return p.Summary.Revision, tx.Commit()
	})
}

func checkCapacity(ctx context.Context, tx *sql.Tx) error {
	var used int64
	err := tx.QueryRowContext(ctx, `SELECT page_size*(page_count-freelist_count) FROM pragma_page_size,pragma_page_count,pragma_freelist_count`).Scan(&used)
	if err != nil {
		return err
	}
	if used > 5<<30 {
		return limit("workspace storage pressure. Existing pins are retained")
	}
	return nil
}

func (s *Service) prepareEntry(ctx context.Context, summary *pb.ProposalSummary, old, e *pb.Entry, in *pb.EntryInput, content map[string]string) error {
	var base, mode string
	if e.Owner == local {
		parts := strings.SplitN(e.Path, "/", 3)
		resp, err := s.world.LoadWorld(ctx, &atlas.LoadWorldRequest{WorldId: summary.WorldId, Revision: summary.WorldRevision, Kind: e.Kind, Id: parts[2]})
		if err != nil {
			return precondition("cannot recover authored base: %v", err)
		}
		if len(resp.Documents) > 0 {
			base = resp.Documents[0].Json
			mode = "authored"
		}
	} else {
		if in.Remove {
			return denied("deleting repository files is outside this workspace")
		}
		var err error
		base, mode, err = s.base(e.Path)
		if err != nil {
			return err
		}
	}
	if e.Owner != local && !canInstall(e) {
		e.Findings = append(e.Findings, finding("warning", "review_only", "Review only. This file needs its own publication owner."))
	}
	e.Operation = "add"
	if mode != "" {
		if err := artifact.CheckText(base); err != nil {
			return denied("base excluded: %v", err)
		}
		e.BaseDigest = digest([]byte(base))
		e.BaseSize = uint32(len(base))
		e.BaseMode = mode
		content[e.BaseDigest] = base
		e.Operation = "change"
	}
	if e.Owner != local && (in.BaseDigest != e.BaseDigest || in.BaseMode != mode) {
		return conflict("%s changed or has different permissions. Inspect the current base", e.Path)
	}
	if in.Remove {
		if in.Text != nil || mode == "" {
			return invalid("remove only an existing authored document without replacement bytes")
		}
		e.Operation = "remove"
		e.Findings = append(e.Findings, finding("warning", "remove", "Removes this authored document from the plan. Previous revisions remain available."))
		return nil
	}
	text := in.GetText()
	if in.Text == nil {
		if old == nil || old.Digest == "" {
			return invalid("supply proposed text for %s", e.Path)
		}
		if old.BaseDigest != e.BaseDigest || old.BaseMode != e.BaseMode {
			return conflict("provide explicit replacement bytes after a base change")
		}
		var err error
		text, err = s.pinned(ctx, old.Digest)
		if err != nil {
			return err
		}
	}
	if len(text) > artifact.MaxFile {
		return limit("each text artifact is limited to 2 MiB")
	}
	if err := artifact.CheckText(text); err != nil {
		return denied("excluded content: %s", err)
	}
	e.Digest = digest([]byte(text))
	e.Size = uint32(len(text))
	content[e.Digest] = text
	if e.Digest == e.BaseDigest {
		e.Findings = append(e.Findings, finding("error", "unchanged", "No change from the pinned base. Remove the entry or edit it."))
	}
	switch {
	case e.Owner == local:
		var body struct {
			Id       string
			Target   string
			System   string
			Relation string
		}
		if err := json.Unmarshal([]byte(text), &body); err != nil || body.Id != strings.SplitN(e.Path, "/", 3)[2] {
			return invalid("authored JSON must include the matching document ID")
		}
		if e.Kind == "connection" && (body.Target == "" || body.System == "" || body.Relation == "") {
			return invalid("a connection needs a target, system and relationship")
		}
	case strings.TrimSpace(text) == "":
		e.Findings = append(e.Findings, finding("error", "empty", "Proposed content is empty."))
	case path.Ext(e.Path) == ".json" && !json.Valid([]byte(text)):
		e.Findings = append(e.Findings, finding("error", "json", "Fix JSON syntax before review."))
	}
	return nil
}

func (s *Service) validateContracts(ctx context.Context, entries []*pb.Entry, content map[string]string) error {
	scenario := planning.Scenario{Slug: "proposal"}
	var protocols []*pb.Entry
	for _, e := range entries {
		if e.Kind != "protocol" {
			continue
		}
		protocols = append(protocols, e)
		scenario.Files = append(scenario.Files, planning.ProtoFile{Path: strings.TrimPrefix(e.Path, schemas), Text: content[e.Digest]})
	}
	if len(protocols) == 0 {
		return nil
	}
	validator := planning.NewCompilerValidator(filepath.Join(s.root, "packages/proto/schemas"))
	findings, err := validator.Validate(ctx, scenario)
	if err != nil {
		return precondition("protocol validation unavailable: %v", err)
	}
	for _, f := range findings {
		level := "warning"
		if f.Severity == planningpb.PlanFindingSeverity_PLAN_FINDING_SEVERITY_ERROR {
			level = "error"
		}
		for _, e := range protocols {
			if f.Location == "proposal" || schemas+f.Location == e.Path {
				e.Findings = append(e.Findings, finding(level, f.Code, f.Message))
				if len(e.Findings) > 40 {
					return limit("too many protocol findings. Resolve compiler errors before expanding the proposal")
				}
			}
		}
	}
	return nil
}

// A review selection is immutable and includes dependency closure. Recompile
// the exact chosen overlay so an unchecked import cannot pass qualification.
func (s *Service) checkSelection(ctx context.Context, p *pb.Proposal, paths []string) ([]*pb.Entry, error) {
	if len(paths) == 0 || len(paths) > len(p.Entries) {
		return nil, invalid("select one or more changes from this revision")
	}
	set := map[string]bool{}
	for _, name := range paths {
		if set[name] || entryAt(p, name) == nil {
			return nil, invalid("duplicate or unknown selection")
		}
		set[name] = true
	}
	localSelected := false
	for _, entry := range p.Entries {
		if entry.Owner == local && set[entry.Path] {
			localSelected = true
		}
	}
	if localSelected {
		for _, entry := range p.Entries {
			if entry.Owner == local && !set[entry.Path] {
				return nil, precondition("review all authored changes together or amend the proposal")
			}
		}
	}
	selected := []*pb.Entry{}
	content := map[string]string{}
	for _, e := range p.Entries {
		if !set[e.Path] {
			continue
		}
		for _, dep := range e.Requires {
			if !set[dep] {
				return nil, precondition("%s requires %s", e.Path, dep)
			}
		}
		if _, err := s.pinned(ctx, e.BaseDigest); err != nil {
			return nil, err
		}
		text, err := s.pinned(ctx, e.Digest)
		if err != nil {
			return nil, err
		}
		content[e.Digest] = text
		copy := proto.Clone(e).(*pb.Entry)
		if e.Kind == "protocol" {
			if e.Digest == e.BaseDigest {
				return nil, precondition("%s is unchanged. Remove the entry or edit it", e.Path)
			}
			copy.Findings = nil
		}
		selected = append(selected, copy)
	}
	if err := s.validateContracts(ctx, selected, content); err != nil {
		return nil, err
	}
	for _, e := range selected {
		for _, f := range e.Findings {
			if f.Severity == "error" {
				return nil, precondition("%s: %s", e.Path, f.Message)
			}
		}
	}
	return selected, nil
}

func selectionDigest(p *pb.Proposal) string {
	s := proto.Clone(p.Selection).(*pb.Selection)
	s.Digest = ""
	return digest(append([]byte(p.Summary.ManifestDigest), marshal(s)...))
}

func (s *Service) exact(ctx context.Context, id string, revision uint32) (*pb.Proposal, error) {
	if revision == 0 {
		return nil, invalid("supply an exact proposal revision")
	}
	return s.GetProposal(ctx, &pb.GetProposalRequest{Id: id, Revision: revision})
}

func (s *Service) ReviewSelection(ctx context.Context, r *pb.ReviewSelectionRequest) (*pb.Proposal, error) {
	return s.mutate(ctx, r, func(hash string) (uint32, error) {
		p, err := s.exact(ctx, r.Id, r.Revision)
		if err != nil {
			return 0, err
		}
		if r.ManifestDigest != p.Summary.ManifestDigest || p.HeadRevision != r.Revision || p.Selection != nil {
			return 0, conflict("review the current unreviewed manifest or create an amendment")
		}
		if len(r.Note) > 4096 || artifact.CheckText(r.Note) != nil {
			return 0, invalid("use a short review note without private values")
		}
		entries, err := s.checkSelection(ctx, p, r.Paths)
		if err != nil {
			return 0, err
		}
		p.Selection = &pb.Selection{ReviewedAt: stamp(), Reviewer: actorName(ctx), Note: r.Note}
		for _, e := range entries {
			p.Selection.Paths = append(p.Selection.Paths, e.Path)
		}
		p.Selection.Digest = selectionDigest(p)
		if err := s.checkWorld(ctx, p, entries); err != nil {
			return 0, err
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		result, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO review_selection(id,revision,selection)
   SELECT ?,?,? WHERE ?=(SELECT MAX(revision) FROM review_revision WHERE id=?)`,
			r.Id, r.Revision, marshal(p.Selection), r.Revision, r.Id)
		if err != nil {
			return 0, err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return 0, conflict("selection no longer current")
		}
		if err = record(ctx, tx, r, hash, r.Revision); err != nil {
			return 0, err
		}
		return r.Revision, tx.Commit()
	})
}
