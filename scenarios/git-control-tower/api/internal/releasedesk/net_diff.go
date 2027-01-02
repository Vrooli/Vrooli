package releasedesk

import (
	"context"
	"strings"
)

// FilePatch reads the same two trees used to build the saved file inventory.
// Only paths already present in that inventory can enter the Git invocation.
func (s *Service) FilePatch(ctx context.Context, snap *Snapshot, key, path string) (string, error) {
	area, ok := snap.AreaByKey(key)
	if !ok {
		return "", inputErr("area %q is not in this comparison", key)
	}
	for _, file := range area.Files {
		if file.Path != path {
			continue
		}
		repo, err := s.Repos(ctx, snap.RepositoryID)
		if err != nil {
			return "", err
		}
		args := []string{"diff", "-M", "--no-color", "--no-ext-diff", "--no-textconv", "--submodule=short", snap.MergeBase, snap.Head.Commit, "--", ":(literal)" + file.Path}
		if file.OldPath != "" && file.OldPath != file.Path {
			args = append(args, ":(literal)"+file.OldPath)
		}
		out, err := s.Git.Read(ctx, repo.Dir, nil, 128<<10, args...)
		if err != nil {
			return "", err
		}
		return strings.ToValidUTF8(string(out), "�"), nil
	}
	return "", inputErr("file %q is not in area %q", path, key)
}
