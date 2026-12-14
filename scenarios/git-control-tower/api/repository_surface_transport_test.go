package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	branchH "git-control-tower/handlers/branch"
	repoH "git-control-tower/handlers/repo"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/repo-contract-go/repocontracttest"
	branchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/branch"
	branchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/branch/branch_v1connect"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
	repoconnect "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo/repo_v1connect"
)

// Cover the repository Connect read surface against a private, simulated index.
// Default-valued protobuf fields need not appear on the wire.
func TestRepositoryReadSurface(t *testing.T) {
	r := newReleaseTransport(t)
	if err := os.Mkdir(filepath.Join(r.dir, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	r.write("scenarios/alpha/README.md", "# Alpha\n\nStaged content.\n")
	r.git("add", "--", "scenarios/alpha/README.md")
	r.write("scenarios/alpha/README.md", "# Alpha\n\nWorking content.\n")
	r.git("update-ref", "refs/remotes/origin/master", "HEAD")
	before := r.state()
	s := r.server
	s.fileRoots = filerouting.New(storage.Paths{ConfigDir: t.TempDir()})
	s.configCache = NewGitConfigCache(0)
	mux := http.NewServeMux()
	mux.Handle(repoH.NewHandler(repoH.Deps{GetRepoStatus: s.getRepoStatusConnect, GetRepoDiff: s.getRepoDiffConnect, GetRepoGroups: s.getRepoGroupsConnect}))
	mux.Handle(branchH.NewHandler(branchH.Deps{List: s.listBranchesConnect}))
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mux.Handle("/health", s.repositoryHealthHandler(db))
	httpClient := inProcessHTTPClient(mux)
	client := repoconnect.NewRepoServiceClient(httpClient, "http://gct.test")
	ctx := context.Background()
	t.Run("status", func(t *testing.T) {
		resp, err := client.GetRepoStatus(ctx, connect.NewRequest(&repov1.GetRepoStatusRequest{RepositoryId: r.repoID}))
		if err != nil {
			t.Fatal(err)
		}
		s := resp.Msg
		if s.RepoDir != r.dir || s.BranchStatus.GetHead() != "master" || len(s.Files.GetStaged()) == 0 || len(s.Files.GetUnstaged()) == 0 || s.Summary == nil {
			t.Fatalf("status: %+v", s)
		}
	})
	t.Run("diff", func(t *testing.T) {
		for _, staged := range []bool{false, true} {
			resp, err := client.GetRepoDiff(ctx, connect.NewRequest(&repov1.GetRepoDiffRequest{RepositoryId: r.repoID, Staged: staged}))
			if err != nil {
				t.Fatal(err)
			}
			s := resp.Msg
			if s.RepoDir != r.dir || !s.HasDiff || s.Staged != staged || s.Stats.GetAdditions() == 0 || s.Stats.GetDeletions() == 0 || s.Timestamp == "" {
				t.Fatalf("diff: %+v", s)
			}
		}
	})
	t.Run("branches", func(t *testing.T) {
		branches := branchconnect.NewBranchServiceClient(httpClient, "http://gct.test")
		resp, err := branches.ListBranches(ctx, connect.NewRequest(&branchv1.ListBranchesRequest{RepositoryId: r.repoID}))
		if err != nil {
			t.Fatal(err)
		}
		if resp.Msg.Current != "master" || len(resp.Msg.Locals) != 2 || len(resp.Msg.Remotes) != 1 {
			t.Fatalf("branches: %+v", resp.Msg)
		}
	})
	t.Run("health", func(t *testing.T) {
		resp, err := httpClient.Get("http://gct.test/health")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var result HealthCheckResult
		if err = json.NewDecoder(resp.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 || !result.Readiness || result.Service == "" || !result.Dependencies["git"].Connected || !result.Dependencies["repository"].Connected {
			t.Fatalf("health: %+v", result)
		}
	})
	for _, contract := range []bool{false, true} {
		if contract {
			repocontracttest.WriteRepoContract(t, r.dir, "scenarios")
		}
		resp, err := client.GetRepoGroups(ctx, connect.NewRequest(&repov1.GetRepoGroupsRequest{RepositoryId: r.repoID}))
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Msg.Groups) == 0 {
			t.Fatalf("empty groups with contract=%t", contract)
		}
	}
	if after := r.state(); after != before {
		t.Fatal("repository reads changed refs, HEAD or index")
	}
}
