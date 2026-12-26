package journal

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
	journalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal"
	journalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"
)

func TestGroupNameMatchesManifestDomain(t *testing.T) {
	if GroupName != "journal" {
		t.Fatalf("GroupName = %q, want journal", GroupName)
	}
}

func TestNoticesReadUsesBoundedHTTPDeadline(t *testing.T) {
	started := make(chan struct{})
	finished := make(chan struct{})
	handler := connect.NewUnaryHandler(
		journalconnect.JournalServiceListClassificationNoticesProcedure,
		func(ctx context.Context, _ *connect.Request[journalv1.ListClassificationNoticesRequest]) (*connect.Response[journalv1.ListClassificationNoticesResponse], error) {
			close(started)
			defer close(finished)
			select {
			case <-ctx.Done():
			case <-time.After(500 * time.Millisecond):
			}
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("source read interrupted"))
		},
	)
	server := httptest.NewServer(handler)
	defer server.Close()

	t.Setenv("CLI_CONFIG_DIR_OVERRIDE", t.TempDir())
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "")
	t.Setenv("VROOLI_AGENT_SESSION", "")
	app, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{
		Name:               "vrooli-memory-test",
		ConfigDirEnvVars:   []string{"CLI_CONFIG_DIR_OVERRIDE"},
		DefaultHTTPTimeout: 40 * time.Millisecond,
		AllowAnonymous:     true,
	})
	if err != nil {
		t.Fatalf("NewScenarioApp: %v", err)
	}
	app.APIOverride = server.URL
	app.HTTPClient = cliutil.NewHTTPClient(cliutil.HTTPClientOptions{
		BaseOptions: cliutil.APIBaseOptions{Override: server.URL},
		Timeout:     40 * time.Millisecond,
	})

	read := newHandlers(app)
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{
			Flags:       []cliapp.Flag{{Name: "scope"}, {Name: "after"}, {Name: "limit"}},
			Positionals: []cliapp.Positional{{Name: "category-id"}},
		},
		Flags:       map[string]string{"scope": "agent-memory", "after": "0", "limit": "1"},
		Positionals: map[string]string{"category-id": "defect-report"},
	})
	startedAt := time.Now()
	_, err = read.noticesCall(ctx)
	elapsed := time.Since(startedAt)
	if err == nil {
		t.Fatal("noticesCall succeeded after its source stopped responding")
	}
	if elapsed >= 300*time.Millisecond {
		t.Fatalf("noticesCall waited %s despite the configured 40ms HTTP deadline", elapsed)
	}
	select {
	case <-started:
	default:
		t.Fatal("notice request never reached the source")
	}
	select {
	case <-finished:
	case <-time.After(time.Second):
		t.Fatal("source handler did not observe client timeout/cancellation")
	}
}

func TestResolveNoteBodySupportsPositionalFileAndStdin(t *testing.T) {
	t.Run("positional compatibility", func(t *testing.T) {
		got, err := resolveNoteBody("legacy `body`", true, "", strings.NewReader("unused"))
		if err != nil || got != "legacy `body`" {
			t.Fatalf("resolveNoteBody() = %q, %v", got, err)
		}
	})

	t.Run("body file preserves multiline shell-sensitive text", func(t *testing.T) {
		want := "line one\ncommand `literal`\n"
		path := filepath.Join(t.TempDir(), "body.txt")
		if err := os.WriteFile(path, []byte(want), 0600); err != nil {
			t.Fatal(err)
		}
		got, err := resolveNoteBody("", false, path, strings.NewReader("unused"))
		if err != nil || got != want {
			t.Fatalf("resolveNoteBody() = %q, %v; want %q", got, err, want)
		}
	})

	t.Run("stdin", func(t *testing.T) {
		want := "line one\nliteral `code`\n"
		got, err := resolveNoteBody("", false, "-", strings.NewReader(want))
		if err != nil || got != want {
			t.Fatalf("resolveNoteBody() = %q, %v; want %q", got, err, want)
		}
	})

	t.Run("requires one source", func(t *testing.T) {
		if _, err := resolveNoteBody("", false, "", strings.NewReader("")); err == nil || !strings.Contains(err.Error(), "work-record fields do not replace it") {
			t.Fatal("expected missing-body error")
		}
		if _, err := resolveNoteBody("body", true, "file.txt", strings.NewReader("")); err == nil {
			t.Fatal("expected conflicting-input error")
		}
		if _, err := resolveNoteBody("", true, "file.txt", strings.NewReader("")); err == nil {
			t.Fatal("expected conflict for an explicitly empty positional argument")
		}
	})

	t.Run("stdin read failure", func(t *testing.T) {
		if _, err := resolveNoteBody("", false, "-", errorReader{}); err == nil {
			t.Fatal("expected stdin read error")
		}
	})
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) { return 0, errors.New("stdin unavailable") }

var _ io.Reader = errorReader{}
