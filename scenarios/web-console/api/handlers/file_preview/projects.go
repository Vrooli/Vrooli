package file_preview

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/file_preview"
)

// A launcher has no session or preview capability. Only return folder names
// under the local account's home. Never mint file handles or follow links out.
func (h *connectHandler) ListProjectFolders(ctx context.Context, req *connect.Request[pb.ListProjectFoldersRequest]) (*connect.Response[pb.ListProjectFoldersResponse], error) {
	denied := connect.NewError(connect.CodePermissionDenied, errors.New("Choose a readable folder in your home directory"))
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return nil, denied
	}
	path := filepath.Clean(home)
	if req.Msg.Path != "" {
		path = filepath.Clean(req.Msg.Path)
	}
	rel, err := filepath.Rel(home, path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, denied
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		return nil, denied
	}
	defer root.Close()
	info, err := root.Stat(rel)
	if err != nil || !info.IsDir() {
		return nil, denied
	}
	dir, err := root.Open(rel)
	if err != nil {
		return nil, denied
	}
	defer dir.Close()
	result := &pb.ListProjectFoldersResponse{Path: path}
	if rel != "." {
		result.Parent = filepath.Dir(path)
	}
	for n := 0; n < 10000; n += 250 {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		entries, readErr := dir.ReadDir(250)
		for _, entry := range entries {
			if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") && utf8.ValidString(entry.Name()) {
				result.Folders = append(result.Folders, entry.Name())
			}
		}
		if readErr == io.EOF {
			return connect.NewResponse(result), nil
		}
		if readErr != nil {
			return nil, denied
		}
	}
	result.Truncated = true
	return connect.NewResponse(result), nil
}
