package ingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var nameStatusPattern = regexp.MustCompile(`^[ACDMRTUXB][0-9]*\t`)

type gitCommit struct {
	SHA      string
	Author   string
	Email    string
	Date     string
	Subject  string
	Body     string
	Statuses []string
}

func ingestGit(ctx context.Context, source Source) ([]Row, int, []string, error) {
	info, err := os.Lstat(source.Path)
	if err != nil {
		return nil, 0, nil, fmt.Errorf("inspect git source: %w", err)
	}
	start := source.Path
	if info.Mode().IsRegular() {
		start = filepath.Dir(source.Path)
	}
	root, err := runGit(ctx, start, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, 0, nil, fmt.Errorf("%s is not a readable git work tree: %w", source.Path, err)
	}
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, 0, nil, errors.New("git rev-parse returned an empty work tree")
	}
	maxCommits := source.MaxCommits
	if maxCommits <= 0 {
		if source.Mode == "diff" {
			maxCommits = 50
		} else {
			maxCommits = 200
		}
	}
	args := []string{
		"-C", root, "log", "--no-color", "--no-decorate", "--no-ext-diff",
		"--date=iso-strict", fmt.Sprintf("--max-count=%d", maxCommits),
		"--pretty=format:%x1e%H%x1f%an%x1f%ae%x1f%aI%x1f%s%x1f%b",
		"--name-status", "--no-renames",
	}
	if !source.IncludeMerges {
		args = append(args, "--no-merges")
	}
	if strings.TrimSpace(source.Since) != "" {
		args = append(args, "--since="+strings.TrimSpace(source.Since))
	}
	output, err := runGit(ctx, root, args...)
	if err != nil {
		return nil, 0, nil, err
	}
	commits, skipped := parseGitLog(output)
	warnings := make([]string, 0)
	if skipped > 0 {
		warnings = append(warnings, fmt.Sprintf("%d git records were unparseable and skipped", skipped))
	}
	repo := sourceRepo(root)
	rows := make([]Row, 0, len(commits))
	for _, commit := range commits {
		response := strings.TrimSpace(commit.Subject)
		if body := strings.TrimSpace(commit.Body); body != "" {
			response += "\n\n" + body
		}
		if strings.TrimSpace(response) == "" {
			skipped++
			continue
		}
		family := "git_commit"
		prompt := fmt.Sprintf("Repository: %s\nChanged files:\n%s", repo, strings.Join(commit.Statuses, "\n"))
		if len(commit.Statuses) == 0 {
			prompt = fmt.Sprintf("Repository: %s\nNo tracked file changes are recorded for this commit.", repo)
		}
		if source.Mode == "diff" {
			maxDiff := source.MaxDiffBytes
			if maxDiff <= 0 {
				maxDiff = 32 << 10
			}
			patch, err := runGit(ctx, root, "show", "--no-color", "--no-ext-diff", "--no-renames", "--format=", "--unified=3", commit.SHA)
			if err != nil {
				warnings = append(warnings, fmt.Sprintf("commit %s diff unavailable: %v", commit.SHA, err))
				skipped++
				continue
			}
			patch = strings.TrimSpace(patch)
			if patch == "" || strings.Contains(patch, "Binary files") || len(patch) > maxDiff {
				skipped++
				continue
			}
			family = "git_change"
			prompt, response = response, patch
		}
		metadata := map[string]any{
			"commit":       commit.SHA,
			"committed_at": commit.Date,
			"files":        commit.Statuses,
		}
		if source.IncludeAuthor {
			metadata["author"] = commit.Author
		}
		row := Row{
			"id":          "git:" + commit.SHA,
			"source":      "git",
			"repo":        repo,
			"task_family": family,
			"prompt":      prompt,
			"response":    response,
			"group":       "git-repo:" + root,
			"metadata":    metadata,
		}
		applyGroup(row, source)
		rows = append(rows, row)
	}
	return rows, skipped, warnings, nil
}

func parseGitLog(output string) ([]gitCommit, int) {
	commits := make([]gitCommit, 0)
	skipped := 0
	for _, record := range strings.Split(output, "\x1e") {
		record = strings.Trim(record, "\r\n")
		if record == "" {
			continue
		}
		lines := strings.Split(record, "\n")
		fields := strings.SplitN(lines[0], "\x1f", 6)
		if len(fields) < 5 || strings.TrimSpace(fields[0]) == "" {
			skipped++
			continue
		}
		commit := gitCommit{
			SHA: fields[0], Author: fields[1], Email: fields[2], Date: fields[3], Subject: strings.TrimSpace(fields[4]),
		}
		bodyLines := make([]string, 0)
		if len(fields) == 6 && strings.TrimSpace(fields[5]) != "" {
			bodyLines = append(bodyLines, fields[5])
		}
		for _, line := range lines[1:] {
			if nameStatusPattern.MatchString(line) {
				commit.Statuses = append(commit.Statuses, strings.TrimSpace(line))
				continue
			}
			if strings.TrimSpace(line) != "" {
				bodyLines = append(bodyLines, line)
			}
		}
		commit.Body = strings.TrimSpace(strings.Join(bodyLines, "\n"))
		commits = append(commits, commit)
	}
	return commits, skipped
}

func runGit(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	command.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_PAGER=cat",
		"LC_ALL=C",
		"TZ=UTC",
	)
	var stdout, stderr strings.Builder
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}
