package providers

import (
	"context"
	"storage-manager/internal/cleanup"
	cleanupfakes "storage-manager/internal/testutil/cleanup"
	"testing"
	"time"
)

func TestGoWorkSyntheticCatalog(t *testing.T) {
	old := now.Add(-8 * time.Hour)
	root := "/private/go-work"
	for _, tc := range []struct{ test, base, db string }{
		{"TestImageToolsBrowser123", "/002/data/vrooli/image-tools_browser234/", "image-tools.db"},
		{"TestLibraryFolderRecovery789", "/001/", "gallery.db"},
	} {
		t.Run(tc.test, func(t *testing.T) {
			good := root + "/" + tc.test
			frame := good + tc.base + "blobs/library/00/" + syntheticFrame
			_, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{root}, dir(good, old), file(good+tc.base+tc.db, 100, old), file(frame, 1146, old))
			p := NewCacheProvider(&treeWalkFS{fsys}, cleanupfakes.Clock{Time: now}, FileProviderConfig{ID: "go-work-dirs", Tier: cleanup.SafetyTierSafe, Roots: []string{root}, TopLevelEntries: true, ProtectActive: true, LeaseCheck: "open_handle", OpenHandleSkipsNonDumpable: true, RetentionMaxAge: 6 * time.Hour})
			t.Cleanup(p.CloseRecoveryWalks)
			pol := cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour, TemporaryDisposableMinAge: 6 * time.Hour}
			ctx := context.Background()
			for _, complete := range []bool{true, false} {
				req := cleanup.PreviewRequest{Scope: cleanup.ObservationScope{Now: now, Recovery: !complete, CompleteCensus: complete}, Policy: pol}
				preview, err := p.Preview(ctx, req)
				if err != nil || len(preview.Items) != 1 || preview.Items[0].Path != good {
					t.Fatalf("complete=%v got %+v err=%v", complete, preview, err)
				}
				validate := func() error {
					return p.validateTemporaryApplyAt(ctx, preview.Items[0], pol.MinAge, pol.TemporaryDisposableMinAge, root, good)
				}
				if err := validate(); err != nil {
					t.Fatal(err)
				}
				for _, extra := range []cleanup.FileInfo{file(good+"/model.onnx", 100, old), file(frame, 1145, old), file(frame, 1146, now), file(good+"/notes.md", 20, old)} {
					fsys.Files[extra.Path] = extra
					if validate() == nil {
						t.Fatalf("accepted change %+v", extra)
					}
					// Start a fresh census. A resumed preview may cache ready entries,
					// which is why apply must independently reject each change above.
					p.CloseRecoveryWalks()
					req.Scope.Now = req.Scope.Now.Add(time.Second)
					rejected, err := p.Preview(ctx, req)
					if err != nil || len(rejected.Items) != 0 {
						t.Fatalf("unexpected preview %+v err=%v", rejected, err)
					}
					delete(fsys.Files, extra.Path)
					fsys.Files[frame] = file(frame, 1146, old)
				}
			}
		})
	}
}
