package main

import (
	"git-control-tower/internal/trailers"
	"time"
)

type RepoStatusDeps struct {
	Git             GitRunner
	RepoDir         string
	ConfigCache     *GitConfigCache  // optional; falls back to direct git calls if nil
	StatusCache     *RepoStatusCache // optional; short-lived cache for polling callers
	statusMetrics   *repoStatusCacheMetrics
	IncludeHotspots bool // when false, skip the expensive LogFileFrequency call
	FastStatus      bool // path-list status only; detailed file statistics load on demand
}

type RepoHistoryDeps struct {
	Git           GitRunner
	RepoDir       string
	Limit         int
	IncludeFiles  bool
	IncludeChecks bool
	CommitChecks  CommitCheckReader
	GrepPattern   string // optional --grep filter for git log
}

type RepoStatus struct {
	RepoDir         string                 `json:"repo_dir"`
	Branch          RepoBranchStatus       `json:"branch"`
	Files           RepoFilesStatus        `json:"files"`
	FileStats       RepoFileStats          `json:"file_stats,omitempty"`
	FileHotspots    map[string]int         `json:"file_hotspots,omitempty"`
	Scopes          map[string][]string    `json:"scopes"`
	Summary         RepoStatusSummary      `json:"summary"`
	Author          RepoAuthorStatus       `json:"author"`
	Timestamp       time.Time              `json:"timestamp"`
	Raw             map[string]interface{} `json:"raw,omitempty"`
	statusPorcelain []byte
}

type RepoHistory struct {
	RepoDir     string             `json:"repo_dir"`
	Lines       []string           `json:"lines"`
	Entries     []RepoHistoryEntry `json:"entries,omitempty"`
	Limit       int                `json:"limit"`
	GrepPattern string             `json:"grep_pattern,omitempty"`
	Timestamp   time.Time          `json:"timestamp"`
}

type RepoHistoryEntry struct {
	FullMessage string           `json:"full_message"`
	Body        string           `json:"body,omitempty"`
	Trailers    []trailers.Entry `json:"trailers,omitempty"`
	Hash        string           `json:"hash"`
	Author      string           `json:"author,omitempty"`
	Date        string           `json:"date,omitempty"`
	Subject     string           `json:"subject"`
	Files       []string         `json:"files"`
	Checks      []CommitCheckRun `json:"checks,omitempty"`
}

type RepoAuthorStatus struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email,omitempty"`
}

type RepoBranchStatus struct {
	Head     string `json:"head"`
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	OID      string `json:"oid,omitempty"`
}

type RepoFilesStatus struct {
	Staged    []string          `json:"staged"`
	Unstaged  []string          `json:"unstaged"`
	Untracked []string          `json:"untracked"`
	Conflicts []string          `json:"conflicts"`
	Binary    []string          `json:"binary,omitempty"`
	Ignored   []string          `json:"ignored,omitempty"`
	Statuses  map[string]string `json:"statuses,omitempty"`

	// Renames maps a renamed or copied file's current path to the path it came
	// from. Porcelain v2 reports a rename as a single record carrying both
	// paths, so the current path is the only one that appears in the lists
	// above. The origin is still required: git can only detect a rename when
	// both sides of the pair are visible to the diff, so it is fed back into
	// the diff pathspec (see collectDiffStats).
	Renames map[string]string `json:"renames,omitempty"`
}

type RepoFileStats struct {
	Staged    map[string]DiffStats `json:"staged,omitempty"`
	Unstaged  map[string]DiffStats `json:"unstaged,omitempty"`
	Untracked map[string]DiffStats `json:"untracked,omitempty"`
}

type RepoStatusSummary struct {
	Staged    int `json:"staged"`
	Unstaged  int `json:"unstaged"`
	Untracked int `json:"untracked"`
	Conflicts int `json:"conflicts"`
	Ignored   int `json:"ignored,omitempty"`
}
