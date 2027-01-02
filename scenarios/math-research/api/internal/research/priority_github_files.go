package research

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

const (
	githubRepositoryFile  = "repository_file"
	githubFileQueryPrefix = "github-file:"
)

var (
	githubOwnerName = regexp.MustCompile(`^[a-zA-Z0-9-]{1,39}$`)
	githubRepoName  = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,100}$`)
	gitSHA1         = regexp.MustCompile(`^[a-fA-F0-9]{40}$`)
)

type githubPriorityFile struct {
	repository string
	commit     string
	path       string
	blobSHA    string
}

func parseGitHubPriorityFile(location string) (githubPriorityFile, bool) {
	parsed, err := url.Parse(location)
	if err != nil || parsed.Scheme != "https" || !strings.EqualFold(parsed.Host, "github.com") ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.RawFragment != "" || !gitSHA1.MatchString(parsed.Fragment) {
		return githubPriorityFile{}, false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.EscapedPath(), "/"), "/")
	if len(parts) < 5 || !githubOwnerName.MatchString(parts[0]) || !githubRepoName.MatchString(parts[1]) ||
		parts[1] == "." || parts[1] == ".." || parts[2] != "blob" || !gitSHA1.MatchString(parts[3]) {
		return githubPriorityFile{}, false
	}
	path := parts[4:]
	for i, encoded := range path {
		segment, err := url.PathUnescape(encoded)
		if err != nil || !validPriorityText(segment, maxPriorityFileQueryBytes) ||
			segment == "." || segment == ".." || strings.ContainsAny(segment, "/\\") {
			return githubPriorityFile{}, false
		}
		path[i] = segment
	}
	return githubPriorityFile{
		repository: strings.ToLower(parts[0] + "/" + parts[1]),
		commit:     strings.ToLower(parts[3]),
		path:       strings.Join(path, "/"),
		blobSHA:    strings.ToLower(parsed.Fragment),
	}, true
}

// These pins cover known leads in the dated priority review. Anonymous GitHub
// issue and commit search does not search file contents.
func githubPriorityFiles(source CatalogSource) []githubPriorityFile {
	if source.Catalog != catalogWOWII {
		return nil
	}
	const blairCommit = "e49cbaf4d0033c7354193b3d1a923b040220d365"
	const blairBatch = "research/lean-verified-2026-11-25/"
	const swPath = "OpenProblem/WOWII434.lean"
	switch source.ExternalID {
	case "268":
		return []githubPriorityFile{{"derekblair/math-proofs", blairCommit, blairBatch + "graffiti-268/Result.lean", "08fc603ba6cf82a5d9ee3188ab70f38abfbdf556"}}
	case "269":
		return []githubPriorityFile{{"derekblair/math-proofs", blairCommit, blairBatch + "graffiti-269/Answer269.lean", "4dc57e9560a47ea331e46a1a1a3e94f18afb29b2"}}
	case "434a":
		return []githubPriorityFile{{"kiankyars/math", "ec03fc8984b3d19dd6f969d73792877a53f3d504", swPath, "1c9470cda53f7aaea0b0e8a2017a8f02295afdd3"}}
	case "434b":
		return []githubPriorityFile{{"kiankyars/math", "29b94dd75b06bb7099ecf9ec49645ff63214b65c", swPath, "8f10f2f777880c5ac74e51d493394a26c16c6c9a"}}
	default:
		return nil
	}
}

func (r catalogReader) checkGitHubPriorityFile(ctx context.Context, file githubPriorityFile) (CatalogPriorityQuery, CatalogPriorityCandidate) {
	ref := url.Values{"ref": {file.commit}}
	endpoint := url.URL{Scheme: "https", Host: githubAPIHost, Path: "/repos/" + file.repository + "/contents/" + file.path, RawQuery: ref.Encode()}
	result := CatalogPriorityQuery{Text: endpoint.String(), Kind: githubRepositoryFile}
	var response struct {
		Type string `json:"type"`
		Path string `json:"path"`
		SHA  string `json:"sha"`
	}
	if _, err := r.getPublicJSON(ctx, result.Text, &response, map[string]string{"X-GitHub-Api-Version": githubAPIRev}); err != nil {
		result.Issue = err.Error()
		return result, CatalogPriorityCandidate{}
	}
	if response.Type != "file" || response.Path != file.path || response.SHA != file.blobSHA {
		result.Issue = fmt.Sprintf("GitHub returned a different object for the pinned repository file (expected blob %s)", file.blobSHA)
		return result, CatalogPriorityCandidate{}
	}
	result.Complete = true
	record := url.URL{Scheme: "https", Host: "github.com", Path: "/" + file.repository + "/blob/" + file.commit + "/" + file.path}
	return result, CatalogPriorityCandidate{
		ID:        file.blobSHA,
		RecordURL: record.String(),
		Title:     file.path,
		Kind:      githubRepositoryFile,
	}
}
