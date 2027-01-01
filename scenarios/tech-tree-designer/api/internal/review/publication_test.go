package review

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"github.com/vrooli/vrooli/packages/proto/protogen"
	"tech-tree-designer/internal/artifact"
)

func operator(ctx context.Context) context.Context {
	return identity.WithPrincipal(ctx, identity.Principal{
		Kind: identity.ActorHuman, Subject: "owner", Verified: true, Scopes: []string{capability},
		Source: identity.SourceScenarioAuthenticator, Roles: []string{"owner"}, AuthenticationMethods: []string{"pwd"},
	})
}

func TestVerifiedOwnerPublishesOnlyExactSelectedScope(t *testing.T) {
	s, r := setup(t)
	ctx := operator(t.Context())
	name := filepath.Join(s.root, "README.md")
	require.NoError(t, os.WriteFile(name, []byte("earlier"), 0600))
	base, err := s.ReadContent(ctx, &pb.ReadContentRequest{Path: "README.md"})
	require.NoError(t, err)
	r.Entries = []*pb.EntryInput{item("README.md", "new"), item("scenarios/course/README.md", "course"), item("docs/unselected.md", "private draft")}
	r.Entries[0].BaseDigest = base.Digest
	r.Entries[0].BaseMode = base.Mode
	p, err := s.ReviseProposal(ctx, r)
	require.NoError(t, err)
	p, err = s.ReviewSelection(ctx, &pb.ReviewSelectionRequest{RequestId: "select", Id: r.Id, Revision: 1, ManifestDigest: p.Summary.ManifestDigest, Paths: []string{"README.md", "scenarios/course/README.md"}})
	require.NoError(t, err)
	require.Equal(t, "owner", p.Author)
	require.Equal(t, "owner", p.Selection.Reviewer)
	req := applyRequest(p, dispatch)
	req.GrantRef = "owner@incorrect"
	_, err = s.ApplySelection(ctx, req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	req.GrantRef = "owner@" + p.Selection.Digest
	_, err = s.ApplySelection(t.Context(), req)
	require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	published, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "applied", published.Summary.State)
	text, mode, err := artifact.Read(s.root, "README.md")
	require.NoError(t, err)
	require.Equal(t, "0600", mode)
	require.Equal(t, "new", text)
	require.FileExists(t, filepath.Join(s.root, "scenarios/course/README.md"))
	require.NoFileExists(t, filepath.Join(s.root, "docs/unselected.md"))
	require.NoError(t, os.WriteFile(name, []byte("unrelated follow-up"), 0600))
	replay, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, published.Receipts[0].ReceiptRef, replay.Receipts[0].ReceiptRef)
	text, _, err = artifact.Read(s.root, "README.md")
	require.NoError(t, err)
	require.Equal(t, "unrelated follow-up", text)
}

func TestDelegatedGrantScopeAndExpiry(t *testing.T) {
	s, r := setup(t)
	r.Entries = []*pb.EntryInput{item("docs/control.md", "proposal")}
	p := freeze(t, s, r)
	req := applyRequest(p, dispatch)
	req.GrantRef = "approved"
	target := "tech-tree-designer:proposal/" + p.Selection.Digest
	for _, trial := range []struct {
		target string
		expiry time.Duration
		ok     bool
	}{
		{"tech-tree-designer:*", time.Hour, false},
		{target + "z", time.Hour, false},
		{target, -time.Hour, false},
		{target, time.Hour, true},
	} {
		agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Source: identity.SourceAgentProvenance, Scopes: []string{capability}, Grant: &identity.OperationGrant{
			ID: "approved", Approver: "owner", Targets: []string{trial.target}, Operations: []string{publish}, ExpiresAt: time.Now().Add(trial.expiry),
		}}
		result, err := s.ApplySelection(identity.WithPrincipal(t.Context(), agent), req)
		if !trial.ok {
			require.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
			require.NoFileExists(t, filepath.Join(s.root, "docs/control.md"))
		} else {
			require.NoError(t, err)
			require.Equal(t, "applied", result.Summary.State)
		}
	}
}

// Exercises the actual scoped generator and output verification against a
// private repository. No production schemas, output trees or grants are used.
func TestPlannedContractPublicationAndGeneration(t *testing.T) {
	s, r := setup(t)
	t.Setenv("HOME", t.TempDir())
	t.Setenv(protogen.ArtifactRootEnv, t.TempDir())
	ctx := operator(t.Context())
	root := artifact.Repository()
	require.NotEmpty(t, root)
	for _, path := range []string{
		"packages/proto/buf.gen.yaml", "packages/proto/protogen/generator.go",
		"internal/tools/buf/tool.json", "internal/tools/protoc-gen-go/tool.json",
		"internal/tools/protoc-gen-connect-go/tool.json", "internal/tools/protoc-gen-es/tool.json", "internal/tools/protoc/tool.json",
	} {
		b, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)
		name := filepath.Join(s.root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0755))
		require.NoError(t, os.WriteFile(name, b, 0644))
	}
	require.NoError(t, os.MkdirAll(filepath.Join(s.root, schemas), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(s.root, "packages/proto/buf.yaml"), []byte("version: v2\nmodules:\n  - path: schemas\n"), 0644))
	r.Entries = []*pb.EntryInput{item(schemas+"review-example/v1/api.proto", `syntax = "proto3";
// @stability experimental
package vrooli.review_example.v1;
option go_package = "github.com/vrooli/vrooli/packages/proto/gen/go/review-example/v1;review_v1";
message Planned { string id = 1; }
`)}
	p := freeze(t, s, r)
	req := applyRequest(p, dispatch)
	req.GrantRef = "owner@" + p.Selection.Digest
	result, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Len(t, result.Receipts, 2)
	require.Equal(t, "applied", result.Summary.State, result.Receipts)
	require.FileExists(t, filepath.Join(s.root, "packages/proto/gen/go/review-example/v1/api.pb.go"))
	proof, err := s.generated([]string{"review-example"})
	require.NoError(t, err)
	require.Equal(t, proof, result.Receipts[1].ReceiptRef)
}

func TestMixedSelectionWritesAuthoredGraphAfterFiles(t *testing.T) {
	s, r := setup(t)
	ctx := operator(t.Context())
	r.Entries = []*pb.EntryInput{
		item("docs/return.md", "Plan"), item("atlas/decision/choice", `{"id":"choice","status":"accepted"}`),
	}
	r.Entries[1].Requires = []string{"docs/return.md"}
	p := freeze(t, s, r)
	req := applyRequest(p, dispatch)
	req.GrantRef = "owner@" + p.Selection.Digest
	result, err := s.ApplySelection(ctx, req)
	require.NoError(t, err)
	require.Equal(t, "applied", result.Summary.State)
	require.Len(t, result.Receipts, 2)
	require.Contains(t, result.Receipts[0].ReceiptRef, "file/")
	require.Contains(t, result.Receipts[1].ReceiptRef, "atlas/")
	require.FileExists(t, filepath.Join(s.root, "docs/return.md"))
}

// Fail between the conditional link and the durable owner acknowledgement.
// A restarted service must recover from the retained inode proof, without an
// additional grant, another write or confusing an equal-value foreign edit.
func TestSourceReceiptInterruptedAfterInstallation(t *testing.T) {
	for _, replaced := range []bool{false, true} {
		name := "retained"
		if replaced {
			name = "replaced"
		}
		t.Run(name, func(t *testing.T) {
			s, r := setup(t)
			ctx := t.Context()
			r.Entries = []*pb.EntryInput{item("docs/receipt.md", "Receipt")}
			p := freeze(t, s, r)
			_, err := s.db.ExecContext(ctx, `CREATE TRIGGER interrupt BEFORE UPDATE OF receipt ON artifact_installation BEGIN SELECT RAISE(FAIL,'lost acknowledgement'); END`)
			require.NoError(t, err)
			req := applyRequest(p, dispatch)
			req.GrantRef = "owner@" + p.Selection.Digest
			result, err := s.ApplySelection(operator(ctx), req)
			require.NoError(t, err)
			require.Equal(t, "recovering", result.Summary.State)
			file := filepath.Join(s.root, "docs/receipt.md")
			stat, err := os.Stat(file)
			require.NoError(t, err)
			_, err = s.db.ExecContext(ctx, `DROP TRIGGER interrupt`)
			require.NoError(t, err)
			if replaced {
				require.NoError(t, os.Remove(file))
				require.NoError(t, os.WriteFile(file, []byte("Receipt"), 0644))
			}
			resumed := newServiceAt(s.db, s.world, s.root)
			req = applyRequest(p, reconcile)
			req.RequestId = "recover"
			result, err = resumed.ApplySelection(ctx, req)
			require.NoError(t, err)
			after, err := os.Stat(file)
			require.NoError(t, err)
			if replaced {
				require.False(t, os.SameFile(stat, after))
				require.Equal(t, "recovering", result.Summary.State)
				require.Empty(t, result.Receipts[0].ReceiptRef)
				return
			}
			require.True(t, os.SameFile(stat, after))
			require.Equal(t, "applied", result.Summary.State)
			require.Contains(t, result.Receipts[0].ReceiptRef, "file/")
			files, err := os.ReadDir(filepath.Dir(file))
			require.NoError(t, err)
			require.Len(t, files, 1)
		})
	}
}

func TestProgramDefinitionRemainsOutsideLiveDiscovery(t *testing.T) {
	s, r := setup(t)
	ctx := operator(t.Context())
	const path = "scenarios/course/.vrooli/program-runtime/seat-return.json"
	r.Entries = []*pb.EntryInput{item("docs/course.md", "Course"), item(path, `{"name":"course.seat-return"}`)}
	p := freeze(t, s, r)
	require.Equal(t, "Program Runtime", p.Entries[1].Owner)
	require.Equal(t, "review_only", p.Entries[1].Findings[0].Code)
	req := applyRequest(p, dispatch)
	req.GrantRef = "owner@" + p.Selection.Digest
	_, err := s.ApplySelection(ctx, req)
	require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	require.NoFileExists(t, filepath.Join(s.root, path))
	require.NoFileExists(t, filepath.Join(s.root, "docs/course.md"))
}
