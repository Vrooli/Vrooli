package main

import (
	"context"
	"fmt"
	"testing"

	repov1 "github.com/vrooli/vrooli/packages/proto/gen/go/git-control-tower/v1/repo"
)

// BenchmarkRepoStatusPagingSynthetic measures page projection and continuation
// cache costs over in-memory protobuf responses. It does not invoke Git and is
// not a measurement of repository status discovery latency.
func BenchmarkRepoStatusPagingSynthetic(b *testing.B) {
	for _, size := range []int{4096, 16384, 32768} {
		b.Run(fmt.Sprintf("entries_%d", size), func(b *testing.B) {
			full := syntheticRepoStatusResponse(size)
			const repoPath = "/synthetic/repo"
			b.ReportAllocs()

			b.Run("fresh_projection", func(b *testing.B) {
				var pages, responseBytes int64
				for i := 0; i < b.N; i++ {
					pageCount, byteCount, err := walkSyntheticStatusPages(full, repoPath, nil)
					if err != nil {
						b.Fatal(err)
					}
					pages += int64(pageCount)
					responseBytes += int64(byteCount)
				}
				b.ReportMetric(float64(pages)/float64(b.N), "pages/op")
				b.ReportMetric(float64(responseBytes)/float64(b.N), "response-B/op")
			})

			b.Run("cached_continuation", func(b *testing.B) {
				var pages, responseBytes int64
				cache := NewRepoStatusPageCache(repoStatusPageCacheMaxBytes, repoStatusPageCacheMaxEntries)
				for i := 0; i < b.N; i++ {
					pageCount, byteCount, err := walkSyntheticStatusPages(full, repoPath, cache)
					if err != nil {
						b.Fatal(err)
					}
					pages += int64(pageCount)
					responseBytes += int64(byteCount)
				}
				b.ReportMetric(float64(pages)/float64(b.N), "pages/op")
				b.ReportMetric(float64(responseBytes)/float64(b.N), "response-B/op")
			})
		})
	}
}

func walkSyntheticStatusPages(full *repov1.GetRepoStatusResponse, repoPath string, cache *RepoStatusPageCache) (pages, responseBytes int, err error) {
	ctx := context.Background()
	token := ""
	for {
		var page *repov1.GetRepoStatusResponse
		if cache == nil {
			page, err = boundRepoStatusResponse(full, repoPath, 512, token)
		} else if token == "" {
			page, err = cache.Store(ctx, repoPath, full, 512)
		} else {
			page, err = cache.Continue(ctx, repoPath, token, 512)
		}
		if err != nil {
			return 0, 0, err
		}
		pages++
		responseBytes += int(page.GetPage().GetResponseBytes())
		token = page.GetPage().GetNextPageToken()
		if token == "" {
			return pages, responseBytes, nil
		}
	}
}

func syntheticRepoStatusResponse(entries int) *repov1.GetRepoStatusResponse {
	files := &repov1.FilesStatus{}
	for i := 0; i < entries; i++ {
		path := fmt.Sprintf("src/generated/file-%06d.go", i)
		switch i % 3 {
		case 0:
			files.Staged = append(files.Staged, path)
		case 1:
			files.Unstaged = append(files.Unstaged, path)
		case 2:
			files.Untracked = append(files.Untracked, path)
		}
	}
	return &repov1.GetRepoStatusResponse{
		RepoDir: "/synthetic/repo",
		Files:   files,
		Summary: &repov1.StatusSummary{
			Staged:    int32(len(files.Staged)),
			Unstaged:  int32(len(files.Unstaged)),
			Untracked: int32(len(files.Untracked)),
		},
	}
}
