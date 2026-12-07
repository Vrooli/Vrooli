package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"git-control-tower/internal/proposals"
)

type recordingProposalCommandRunner struct {
	output   func(context.Context, proposalCommand) ([]byte, error)
	combined func(context.Context, proposalCommand) ([]byte, error)
	stream   func(context.Context, proposalCommand, func(io.Reader) error) error
	exchange func(context.Context, proposalCommand, func(io.Reader, io.Writer) error) error
}

func (r recordingProposalCommandRunner) Output(ctx context.Context, command proposalCommand) ([]byte, error) {
	if r.output == nil {
		return nil, fmt.Errorf("unexpected output command: %v", command.Args)
	}
	return r.output(ctx, command)
}

func (r recordingProposalCommandRunner) Combined(ctx context.Context, command proposalCommand) ([]byte, error) {
	if r.combined == nil {
		return nil, fmt.Errorf("unexpected combined command: %v", command.Args)
	}
	return r.combined(ctx, command)
}

func (r recordingProposalCommandRunner) Stream(ctx context.Context, command proposalCommand, consume func(io.Reader) error) error {
	if r.stream == nil {
		return fmt.Errorf("unexpected stream command: %v", command.Args)
	}
	return r.stream(ctx, command, consume)
}

func (r recordingProposalCommandRunner) Exchange(ctx context.Context, command proposalCommand, exchange func(io.Reader, io.Writer) error) error {
	if r.exchange == nil {
		return fmt.Errorf("unexpected interactive command: %v", command.Args)
	}
	return r.exchange(ctx, command, exchange)
}

func TestProposalCaptureUsesPathAwareCleanFilterAndBoundedBatchReader(t *testing.T) {
	root := t.TempDir()
	worktreeBytes := []byte("canonical input\r\n")
	filteredBytes := []byte("canonical input\n")
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), worktreeBytes, 0600); err != nil {
		t.Fatal(err)
	}
	oid := rawBlobID(filteredBytes)
	runner := recordingProposalCommandRunner{
		output: func(_ context.Context, command proposalCommand) ([]byte, error) {
			if !strings.Contains(strings.Join(command.Args, " "), "hash-object") {
				t.Fatalf("unexpected output command: %v", command.Args)
			}
			if !bytes.Contains([]byte(strings.Join(command.Args, " ")), []byte("--path=notes.txt")) {
				t.Fatalf("clean-filter path was not supplied: %v", command.Args)
			}
			if !bytes.Equal(command.Stdin, worktreeBytes) {
				t.Fatalf("hash input = %q", command.Stdin)
			}
			return []byte(oid + "\n"), nil
		},
		stream: func(_ context.Context, command proposalCommand, consume func(io.Reader) error) error {
			if len(command.Args) == 0 || command.Args[len(command.Args)-1] != "--batch" {
				t.Fatalf("unexpected stream command: %v", command.Args)
			}
			response := fmt.Sprintf("%s blob %d\n%s\n", oid, len(filteredBytes), filteredBytes)
			return consume(strings.NewReader(response))
		},
	}
	git := &proposalGit{gitPath: "git", repoDir: root, commands: runner}
	files, blobs, err := git.Capture(context.Background(), "", []proposals.File{{
		Path: "notes.txt", BlobID: oid, SHA256: sha256Hex(worktreeBytes), Mode: "100644",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || !files[0].Captured || string(blobs[oid]) != string(filteredBytes) {
		t.Fatalf("capture = files %+v blobs %q", files, blobs[oid])
	}
}

func TestProposalCaptureWorkingFilePreservesExecutableAndSymlinkModes(t *testing.T) {
	root := t.TempDir()
	executable := filepath.Join(root, "run.sh")
	if err := os.WriteFile(executable, []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	data, mode, err := (&proposalGit{repoDir: root}).captureWorkingFile("run.sh")
	if err != nil || mode != "100755" || string(data) != "#!/bin/sh\n" {
		t.Fatalf("executable capture = %q mode=%q err=%v", data, mode, err)
	}
	if err := os.Symlink("run.sh", filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	data, mode, err = (&proposalGit{repoDir: root}).captureWorkingFile("alias")
	if err != nil || mode != "120000" || string(data) != "run.sh" {
		t.Fatalf("symlink capture = %q mode=%q err=%v", data, mode, err)
	}
}

func TestPrepareProposalHooksCopiesOnlyPortableExecutableHooks(t *testing.T) {
	root := t.TempDir()
	hooks := filepath.Join(root, "source-hooks")
	candidate := filepath.Join(root, "candidate")
	if err := os.MkdirAll(hooks, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(candidate, ".git", "hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, item := range map[string]struct {
		body string
		mode os.FileMode
	}{
		"pre-commit":         {body: "#!/bin/sh\necho ok\n", mode: 0700},
		"prepare-commit-msg": {body: "#!/bin/sh\necho no\n", mode: 0600},
		"commit-msg":         {body: gctHookSentinel + "\necho already checked\n", mode: 0700},
	} {
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(item.body), item.mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := prepareProposalHooks(root, hooks, candidate); err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(filepath.Join(candidate, ".git", "hooks", "pre-commit"))
	if err != nil || string(copied) != "#!/bin/sh\necho ok\n" {
		t.Fatalf("portable hook copy = %q err=%v", copied, err)
	}
	if info, err := os.Stat(filepath.Join(candidate, ".git", "hooks", "pre-commit")); err != nil || info.Mode().Perm() != 0700 {
		t.Fatalf("copied hook mode = %v err=%v", info, err)
	}
	for _, skipped := range []string{"prepare-commit-msg", "commit-msg"} {
		if _, err := os.Stat(filepath.Join(candidate, ".git", "hooks", skipped)); !os.IsNotExist(err) {
			t.Fatalf("unexpected copied %s hook: %v", skipped, err)
		}
	}
	if err := os.WriteFile(filepath.Join(hooks, "commit-msg"), []byte("#!/bin/sh\n"+root+"/unsafe\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := prepareProposalHooks(root, hooks, candidate); err == nil || !strings.Contains(err.Error(), "original repository") {
		t.Fatalf("absolute-repository hook accepted: %v", err)
	}
}

func TestProposalWriteRetriesOnlyIndexLockUsingInjectedRunner(t *testing.T) {
	oldBackoff := indexLockBaseBackoff
	indexLockBaseBackoff = time.Nanosecond
	t.Cleanup(func() { indexLockBaseBackoff = oldBackoff })
	calls := 0
	runner := recordingProposalCommandRunner{combined: func(_ context.Context, command proposalCommand) ([]byte, error) {
		calls++
		if calls == 1 {
			return []byte("fatal: Unable to create '.git/index.lock': File exists."), errors.New("busy")
		}
		if len(command.Args) < 4 || command.Args[0] != "--literal-pathspecs" || command.Args[len(command.Args)-1] != "add" {
			t.Fatalf("write command = %v", command.Args)
		}
		return nil, nil
	}}
	git := &proposalGit{gitPath: "git", repoDir: t.TempDir(), commands: runner}
	if err := git.write(context.Background(), []byte("literal\x00path*\x00"), "add"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("index-lock retries = %d", calls)
	}
}

func TestProposalPublishAcknowledgmentRecoveryClassifiesRefState(t *testing.T) {
	const (
		head = "1111111111111111111111111111111111111111"
		oid  = "2222222222222222222222222222222222222222"
	)
	for _, test := range []struct {
		name      string
		actual    string
		wantOID   string
		wantError string
	}{
		{name: "published despite lost ack", actual: oid, wantOID: oid},
		{name: "not published", actual: head, wantError: "lost commit acknowledgment"},
		{name: "ambiguous destination", actual: "3333333333333333333333333333333333333333", wantOID: oid, wantError: "acknowledgment unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			runner := recordingProposalCommandRunner{output: func(_ context.Context, command proposalCommand) ([]byte, error) {
				if !strings.HasSuffix(strings.Join(command.Args, " "), "refs/heads/main") {
					t.Fatalf("unexpected recovery command: %v", command.Args)
				}
				return []byte(test.actual + "\n"), nil
			}}
			git := &proposalGit{gitPath: "git", repoDir: t.TempDir(), commands: runner}
			gotOID, err := git.recoverPublishAcknowledgment(context.Background(), errors.New("lost commit acknowledgment"), "main", head, oid)
			if gotOID != test.wantOID {
				t.Fatalf("recovered oid = %q want %q; err=%v", gotOID, test.wantOID, err)
			}
			if test.wantError == "" && err != nil {
				t.Fatal(err)
			}
			if test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Fatalf("recovery error = %v, want %q", err, test.wantError)
			}
		})
	}
}
