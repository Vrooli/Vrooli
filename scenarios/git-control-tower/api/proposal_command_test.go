package main

import (
	"bufio"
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

func TestProposalPublishCandidateUsesPreparedRefTransactionThroughRunner(t *testing.T) {
	const (
		head   = "1111111111111111111111111111111111111111"
		oid    = "2222222222222222222222222222222222222222"
		blobID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	root := t.TempDir()
	candidate := filepath.Join(t.TempDir(), "candidate")
	if err := os.MkdirAll(candidate, 0700); err != nil {
		t.Fatal(err)
	}
	worktreeBytes := []byte("reviewed\n")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), worktreeBytes, 0600); err != nil {
		t.Fatal(err)
	}
	var actualHead = head
	var transaction []string
	ackMode := "ack"
	runner := recordingProposalCommandRunner{
		output: func(_ context.Context, command proposalCommand) ([]byte, error) {
			joined := strings.Join(command.Args, " ")
			switch {
			case strings.Contains(joined, "--git-path index"):
				return []byte("index\n"), nil
			case strings.Contains(joined, "symbolic-ref --short -q HEAD"):
				return []byte("main\n"), nil
			case strings.Contains(joined, "HEAD^{commit}") || strings.HasSuffix(joined, "refs/heads/main"):
				return []byte(actualHead + "\n"), nil
			case strings.Contains(joined, "--name-only"):
				return []byte("file.txt\x00"), nil
			case strings.Contains(joined, "ls-files -s -z"):
				return []byte("100644 " + blobID + " 0\tfile.txt\x00"), nil
			case strings.Contains(joined, "config --bool --get core.filemode"):
				return []byte("true\n"), nil
			case strings.Contains(joined, "hash-object --stdin-paths"):
				return []byte(blobID + "\n"), nil
			default:
				t.Fatalf("unexpected publication read: %v", command.Args)
				return nil, nil
			}
		},
		combined: func(_ context.Context, command proposalCommand) ([]byte, error) {
			if !strings.Contains(strings.Join(command.Args, " "), " fetch ") {
				t.Fatalf("unexpected publication write: %v", command.Args)
			}
			return nil, nil
		},
		exchange: func(_ context.Context, command proposalCommand, exchange func(io.Reader, io.Writer) error) error {
			if !strings.Contains(strings.Join(command.Args, " "), "update-ref") {
				t.Fatalf("unexpected interactive command: %v", command.Args)
			}
			responseReader, responseWriter := io.Pipe()
			inputReader, inputWriter := io.Pipe()
			finished := make(chan error, 1)
			go func() {
				scanner := bufio.NewScanner(inputReader)
				for scanner.Scan() {
					line := scanner.Text()
					transaction = append(transaction, line)
					switch {
					case line == "start":
						_, _ = fmt.Fprintln(responseWriter, "start: ok")
					case strings.HasPrefix(line, "update refs/heads/main "):
					case line == "prepare":
						_, _ = fmt.Fprintln(responseWriter, "prepare: ok")
					case line == "commit":
						if ackMode != "lost_before" {
							actualHead = oid
						}
						if ackMode == "ack" {
							_, _ = fmt.Fprintln(responseWriter, "commit: ok")
						} else {
							_ = responseWriter.Close()
						}
					}
				}
				_ = responseWriter.Close()
				finished <- scanner.Err()
			}()
			callbackErr := exchange(responseReader, inputWriter)
			_ = inputWriter.Close()
			_ = responseReader.Close()
			if scanErr := <-finished; scanErr != nil {
				return scanErr
			}
			return callbackErr
		},
	}
	git := &proposalGit{gitPath: "git", repoDir: root, commands: runner}
	proposal := proposals.Proposal{
		Branch: "main", Message: proposals.Message{Subject: "Reviewed change"},
		Files: []proposals.File{{
			Path: "file.txt", BlobID: blobID, SHA256: sha256Hex(worktreeBytes), Mode: "100644",
		}},
	}
	got, err := git.publishCandidate(context.Background(), candidate, oid, head, "main", proposal)
	if err != nil || got != oid || actualHead != oid {
		t.Fatalf("publish = %q actual head=%q err=%v", got, actualHead, err)
	}
	ackMode = "lost_after"
	actualHead = head
	got, err = git.publishCandidate(context.Background(), candidate, oid, head, "main", proposal)
	if err != nil || got != oid || actualHead != oid {
		t.Fatalf("lost ack after publication = %q actual head=%q err=%v", got, actualHead, err)
	}
	ackMode = "lost_before"
	actualHead = head
	got, err = git.publishCandidate(context.Background(), candidate, oid, head, "main", proposal)
	if got != "" || err == nil || !strings.Contains(err.Error(), "acknowledgment was lost") || actualHead != head {
		t.Fatalf("lost ack before publication = %q actual head=%q err=%v", got, actualHead, err)
	}
	want := []string{
		"start",
		"update refs/heads/main " + oid + " " + head,
		"prepare",
		"commit",
	}
	if len(transaction) != 3*len(want) {
		t.Fatalf("ref transaction count = %v", transaction)
	}
	for run := 0; run < 3; run++ {
		gotRun := transaction[run*len(want) : (run+1)*len(want)]
		if strings.Join(gotRun, "\n") != strings.Join(want, "\n") {
			t.Fatalf("ref transaction %d = %v want %v", run, gotRun, want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "index.lock")); !os.IsNotExist(err) {
		t.Fatalf("manual index lock was not cleaned up: %v", err)
	}
}

func TestProposalPrepareCommitUsesInjectedRunnerForCandidateAndHooks(t *testing.T) {
	const (
		head   = "1111111111111111111111111111111111111111"
		oid    = "2222222222222222222222222222222222222222"
		blobID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".git", "hooks"), 0700); err != nil {
		t.Fatal(err)
	}
	hookBody := []byte("#!/bin/sh\necho portable\n")
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "pre-commit"), hookBody, 0700); err != nil {
		t.Fatal(err)
	}
	worktreeBytes := []byte("reviewed\n")
	if err := os.WriteFile(filepath.Join(root, "file.txt"), worktreeBytes, 0600); err != nil {
		t.Fatal(err)
	}
	candidateDir := ""
	hookWasCopied := false
	commitWasRequested := false
	runner := recordingProposalCommandRunner{
		output: func(_ context.Context, command proposalCommand) ([]byte, error) {
			joined := strings.Join(command.Args, " ")
			switch {
			case strings.HasPrefix(joined, "clone "):
				candidateDir = command.Args[len(command.Args)-1]
				if err := os.MkdirAll(filepath.Join(candidateDir, ".git", "hooks"), 0700); err != nil {
					t.Fatal(err)
				}
			case strings.Contains(joined, "hash-object -w --no-filters --stdin"):
				if !bytes.Equal(command.Stdin, worktreeBytes) {
					t.Fatalf("candidate blob input = %q", command.Stdin)
				}
				if !command.ReplaceEnv || len(command.Env) == 0 {
					t.Fatal("candidate command did not use its isolated replacement environment")
				}
				return []byte(blobID + "\n"), nil
			case strings.Contains(joined, "checkout-index --all --force"):
				if err := os.WriteFile(filepath.Join(candidateDir, "file.txt"), worktreeBytes, 0600); err != nil {
					t.Fatal(err)
				}
			case strings.Contains(joined, "config --get core.hooksPath"):
				return nil, nil
			case strings.Contains(joined, "var GIT_AUTHOR_IDENT"):
				return []byte("Test Author <test@example.invalid> 0 +0000\n"), nil
			case strings.Contains(joined, "commit --cleanup=verbatim"):
				commitWasRequested = true
				copied, err := os.ReadFile(filepath.Join(candidateDir, ".git", "hooks", "pre-commit"))
				hookWasCopied = err == nil && bytes.Equal(copied, hookBody)
			case strings.Contains(joined, "diff-tree -r"):
				return []byte(":100644 100644 " + strings.Repeat("b", 40) + " " + blobID + " M\x00file.txt\x00"), nil
			case strings.Contains(joined, "cat-file commit"):
				return []byte("tree " + strings.Repeat("c", 40) + "\n\n" + "feat: reviewed\n"), nil
			case strings.Contains(joined, "--name-only"):
				return nil, nil
			case strings.Contains(joined, "HEAD^{commit}"):
				if candidateDir != "" && strings.Contains(joined, candidateDir) {
					return []byte(oid + "\n"), nil
				}
				return []byte(head + "\n"), nil
			case strings.Contains(joined, "symbolic-ref --short -q HEAD"):
				return []byte("main\n"), nil
			}
			return nil, nil
		},
	}
	git := &proposalGit{gitPath: "git", repoDir: root, commands: runner}
	proposal := proposals.Proposal{
		Branch: "main", Message: proposals.Message{Subject: "feat: reviewed", Rendered: "feat: reviewed"},
		Files: []proposals.File{{Path: "file.txt", BlobID: blobID, SHA256: sha256Hex(worktreeBytes), Mode: "100644"}},
	}
	outcome, err := git.PrepareCommit(context.Background(), proposal, func(context.Context, string) ([]byte, error) {
		return worktreeBytes, nil
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.OID != oid || outcome.Facts == nil || outcome.Facts.Message != proposal.Message.Rendered {
		t.Fatalf("candidate outcome = %+v", outcome)
	}
	if !commitWasRequested || !hookWasCopied {
		t.Fatalf("candidate did not prepare commit with portable hook: commit=%t hook=%t", commitWasRequested, hookWasCopied)
	}
	if outcome.Cleanup != nil {
		outcome.Cleanup()
	}
	after, err := os.ReadFile(filepath.Join(root, "file.txt"))
	if err != nil || !bytes.Equal(after, worktreeBytes) {
		t.Fatalf("original worktree changed: %q err=%v", after, err)
	}
}
