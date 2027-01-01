//go:build atlas_qualification

package atlas

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "tech-tree-designer/internal/atlas"
	"tech-tree-designer/internal/review"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	draft "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite"
)

type measurements struct {
	t         *testing.T
	db        *sql.DB
	world     *domain.Service
	proposals *review.Service
	log       *json.Encoder
	trials    int
}

func setupTrial(t *testing.T) *measurements {
	t.Helper()
	trials, err := strconv.Atoi(os.Getenv("ATLAS_TRIALS"))
	require.NoError(t, err)
	require.Positive(t, trials)
	file, err := os.OpenFile(os.Getenv("ATLAS_RESULTS"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	require.NoError(t, err)
	t.Cleanup(func() { file.Close() })
	dsn, err := storage.SQLiteDSNAt(filepath.Join(t.TempDir(), "workspace.db"), storage.SQLiteTuning{})
	require.NoError(t, err)
	db, err := sql.Open("sqlite", dsn)
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc(domain.Schema), database.SchemaProviderFunc(review.Schema)))
	service := domain.NewService(db)
	return &measurements{t, db, service, review.NewService(db, service), json.NewEncoder(file), trials}
}

func (m *measurements) sample(name string, start time.Time, err error, counts ...int) {
	elapsed := time.Since(start)
	r := map[string]any{"workload": name, "us": elapsed.Microseconds(), "ok": err == nil}
	if err != nil {
		r["error"] = err.Error()
	}
	if len(counts) > 0 {
		r["bytes"] = counts[0]
	}
	if len(counts) > 1 {
		r["records"] = counts[1]
	}
	require.NoError(m.t, m.log.Encode(r))
	require.NoError(m.t, err)
}

func maxDraft(world string, revision uint32) *draft.ReviseProposalRequest {
	r := &draft.ReviseProposalRequest{WorldId: world, WorldRevision: revision, Title: "Workspace storage qualification"}
	left := 64 << 20
	for i := 0; i < 200; i++ {
		n := left / (200 - i)
		if i == 0 {
			n = 2 << 20
		}
		name := fmt.Sprintf("docs/atlas-qualification-%03d.md", i)
		content := "# " + name + "\n"
		content += strings.Repeat("Use the measured baseline to compare the alternatives.\n", n/48+1)
		r.Entries = append(r.Entries, &draft.EntryInput{Path: name, Text: proto.String(content[:n])})
		left -= n
	}
	return r
}

func (m *measurements) measureDraft(ctx context.Context, r *draft.ReviseProposalRequest, name string) {
	start := time.Now()
	p, err := m.proposals.ReviseProposal(ctx, r)
	m.sample(name+"-create", start, err, 64<<20, 200)
	require.Len(m.t, p.Entries, 200)
	if name == "cold" {
		m.db.SetMaxIdleConns(0)
		m.db.SetMaxIdleConns(1)
	}
	start = time.Now()
	n := 0
	for i, entry := range p.Entries {
		if entry.Operation != "add" || entry.BaseSize != 0 || entry.Path != r.Entries[i].Path {
			m.sample(name+"-read", start, fmt.Errorf("unexpected proposal base for %s", entry.Path))
		}
		expected := r.Entries[i].GetText()
		read := &draft.ReadContentRequest{Id: p.Summary.Id, Revision: p.Summary.Revision, Path: entry.Path, ExpectedDigest: entry.Digest}
		for {
			part, err := m.proposals.ReadContent(ctx, read)
			if err != nil {
				m.sample(name+"-read", start, err)
				return
			}
			if !strings.HasPrefix(expected, part.Text) || len(part.Text) == 0 {
				m.sample(name+"-read", start, fmt.Errorf("incorrect bytes for %s at %d", entry.Path, read.Offset))
			}
			expected = expected[len(part.Text):]
			n += len(part.Text)
			if part.NextOffset == 0 {
				break
			}
			read.Offset = part.NextOffset
		}
		require.Empty(m.t, expected)
	}
	m.sample(name+"-read", start, nil, n, len(p.Entries))
	require.Equal(m.t, 64<<20, n)
}

func TestProposalQualification(t *testing.T) {
	m := setupTrial(t)
	ctx := t.Context()
	resp, err := m.world.CreateWorld(ctx, &pb.CreateWorldRequest{Name: "Limits", RequestId: "start"})
	require.NoError(t, err)
	r := maxDraft(resp.World.Id, 1)
	for _, phase := range []string{"cold", "warm"} {
		for i := 0; i < m.trials; i++ {
			if phase == "cold" {
				m.db.SetMaxIdleConns(0)
				m.db.SetMaxIdleConns(1)
			}
			r.Id = fmt.Sprintf("proposal-%s-%03d", phase, i)
			r.RequestId = "create-" + r.Id
			m.measureDraft(ctx, r, phase)
		}
	}
	var retained int
	require.NoError(t, m.db.QueryRow("SELECT sum(length(content)) FROM review_content").Scan(&retained))
	require.Equal(t, 64<<20, retained)
	require.NoError(t, m.log.Encode(map[string]any{"retainedBytes": retained, "proposals": 2 * m.trials}))
}
