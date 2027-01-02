package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/go-enry/go-enry/v2"
	"github.com/hhatto/gocloc"
	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

// Keep only the last snapshot. Concurrent readers wait for the scan or cancel,
// and a failed or cancelled scan never replaces a complete result.
type repoStatsCache struct {
	once   sync.Once
	gate   chan struct{}
	dir    string
	result *repov1.GetRepoStatsResponse
}

type repoStatsRunner interface {
	ReadRepoStats(context.Context, string, string, time.Time) (*repov1.GetRepoStatsResponse, error)
}

func (s *Server) getRepoStatsConnect(ctx context.Context, req *repov1.GetRepoStatsRequest) (*repov1.GetRepoStatsResponse, error) {
	resolved, err := s.resolveRepoForConnect(ctx, req.GetRepositoryId(), "")
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	runner, ok := s.git.(repoStatsRunner)
	if !ok {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("repository statistics unavailable"))
	}
	cache := &s.stats
	cache.once.Do(func() { cache.gate = make(chan struct{}, 1) })
	select {
	case cache.gate <- struct{}{}:
		defer func() { <-cache.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	raw, err := s.git.RevParse(ctx, resolved.Path, "--verify", "HEAD^{commit}")
	if err != nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("repository statistics require a readable HEAD commit"))
	}
	revision := strings.TrimSpace(string(raw))
	now := time.Now().UTC()
	start := now.Truncate(24*time.Hour).AddDate(0, 0, -(int(now.Weekday())+6)%7-51*7)
	if cached := cache.result; cached != nil && cache.dir == resolved.Path && cached.Revision == revision && cached.Weeks[0].Start == start.Format(time.DateOnly) {
		return cached, nil
	}
	result, err := runner.ReadRepoStats(ctx, resolved.Path, revision, start)
	if err != nil {
		return nil, fmt.Errorf("read repository statistics: %w", err)
	}
	cache.dir, cache.result = resolved.Path, result
	return result, nil
}

var statObjectID = regexp.MustCompile("^(?:[0-9a-f]{40}|[0-9a-f]{64})$")
var excludedSource = regexp.MustCompile(`(?i)(^|/)(gen|generated|__generated__|dist|build|coverage|docs?|third[_-]party|vendor|node_modules|target|\.next)/|\.(min|generated|gen|pb)\.[^.]+$`)

func sourceLanguage(name string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	switch strings.ToLower(path.Base(name)) {
	case "makefile":
		return "Makefile"
	case "dockerfile":
		return "Dockerfile"
	}
	switch ext {
	case "ts", "mts", "cts", "tsx":
		return "TypeScript"
	case "js", "jsx", "mjs", "cjs":
		return "JavaScript"
	case "bash", "zsh", "sh":
		return "Bourne Shell"
	case "sql", "proto", "css", "html":
		return gocloc.Exts[ext]
	}
	lang := gocloc.Exts[ext]
	if enry.GetLanguageType(lang) == enry.Programming || enry.GetLanguageType(lang) == enry.Markup {
		return lang
	}
	return ""
}

type sourceBlob struct {
	id, name string
	language *gocloc.Language
}

func sourceBlobs(tree []byte) ([]sourceBlob, error) {
	langs := gocloc.NewDefinedLanguages()
	var blobs []sourceBlob
	for len(tree) > 0 {
		row, rest, ok := bytes.Cut(tree, []byte{0})
		if !ok {
			return nil, errors.New("incomplete git tree")
		}
		tree = rest
		metadata, name, ok := strings.Cut(string(row), "\t")
		fields := strings.Fields(metadata)
		if !ok || len(fields) != 3 || !statObjectID.MatchString(fields[2]) {
			return nil, errors.New("invalid git tree entry")
		}
		if fields[0] != "100644" && fields[0] != "100755" {
			continue
		}
		language := langs.Langs[sourceLanguage(name)]
		if language == nil || excludedSource.MatchString(name) || enry.IsVendor(name) || enry.IsDocumentation(name) {
			continue
		}
		blobs = append(blobs, sourceBlob{fields[2], name, language})
	}
	return blobs, nil
}

func (r *ExecGitRunner) ReadRepoStats(ctx context.Context, dir, revision string, start time.Time) (*repov1.GetRepoStatsResponse, error) {
	if !statObjectID.MatchString(revision) {
		return nil, errors.New("invalid commit ID")
	}
	command := func(args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, r.gitPath(), readArgs(dir, args...)...)
	}
	history, err := command("log", "--format=%ct", "--no-show-signature", "--since-as-filter="+start.Format(time.RFC3339), revision, "--").Output()
	if err != nil {
		return nil, fmt.Errorf("git log: %w", err)
	}
	result := &repov1.GetRepoStatsResponse{Revision: revision}
	for i := 0; i < 52; i++ {
		result.Weeks = append(result.Weeks, &repov1.CommitWeek{Start: start.AddDate(0, 0, i*7).Format(time.DateOnly)})
	}
	for _, field := range bytes.Fields(history) {
		timestamp, err := strconv.ParseInt(string(field), 10, 64)
		if err != nil {
			return nil, err
		}
		offset := timestamp - start.Unix()
		if offset >= 0 && offset < 52*7*86400 {
			result.Weeks[offset/(7*86400)].Commits++
		}
	}
	tree, err := command("ls-tree", "-rz", "--full-tree", revision).Output()
	if err != nil {
		return nil, fmt.Errorf("git ls-tree: %w", err)
	}
	blobs, err := sourceBlobs(tree)
	if err != nil {
		return nil, err
	}
	var ids strings.Builder
	for _, blob := range blobs {
		ids.WriteString(blob.id + "\n")
	}
	cmd := command("cat-file", "--batch", "--buffer")
	cmd.Stdin = strings.NewReader(ids.String())
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	err = countBlobs(bufio.NewReader(out), blobs, result)
	if err != nil {
		out.Close()
	}
	waitErr := cmd.Wait()
	if err != nil {
		return nil, err
	}
	if waitErr != nil {
		return nil, fmt.Errorf("git cat-file: %w", waitErr)
	}
	return result, nil
}

// Read blob contents directly from Git, without checkout filters, symlink
// traversal, or access to worktree files. Keep just one source file in memory.
func countBlobs(reader *bufio.Reader, blobs []sourceBlob, result *repov1.GetRepoStatsResponse) error {
	totals := map[string]*repov1.LanguageStats{}
	opts := gocloc.NewClocOptions()
	var data bytes.Buffer
	for _, blob := range blobs {
		header, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != blob.id || fields[1] != "blob" {
			return errors.New("unexpected git blob")
		}
		size, err := strconv.ParseInt(fields[2], 10, 64)
		if err != nil || size < 0 {
			return errors.New("invalid git blob size")
		}
		data.Reset()
		var dst io.Writer = &data
		if size > 16<<20 {
			dst = io.Discard
		}
		if _, err := io.CopyN(dst, reader, size); err != nil {
			return err
		}
		if end, err := reader.ReadByte(); err != nil || end != '\n' {
			return errors.New("missing git blob separator")
		}
		if data.Len() == 0 || enry.IsBinary(data.Bytes()) || enry.IsGenerated(blob.name, data.Bytes()) {
			continue
		}
		count := gocloc.AnalyzeReader(blob.name, blob.language, bytes.NewReader(data.Bytes()), opts)
		if count.Code == 0 {
			continue
		}
		entry := totals[count.Lang]
		if entry == nil {
			entry = &repov1.LanguageStats{Language: count.Lang}
			totals[count.Lang] = entry
			result.Languages = append(result.Languages, entry)
		}
		entry.Files++
		entry.Lines += uint64(count.Code)
		result.Files++
		result.Lines += uint64(count.Code)
	}
	sort.Slice(result.Languages, func(i, j int) bool {
		a, b := result.Languages[i], result.Languages[j]
		if a.Lines == b.Lines {
			return a.Language < b.Language
		}
		return a.Lines > b.Lines
	})
	return nil
}
