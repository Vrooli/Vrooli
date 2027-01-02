package artifacts

import (
	"context"

	"github.com/vrooli/api-core/folders"
)

// A return is home once its folder stands in its place here. The node that sent
// it usually asks and is told so. It may also be gone by then, or the transfer
// may be ended in the same moment, and the record still says what is true.

// noticeHome settles a return whose folder stands here, whoever asks. checking
// means that everything has arrived and is being read back. The caller holds
// live.mu.
func (s *FolderService) noticeHome(ctx context.Context, t FolderTransfer, live *liveFolder) (now FolderTransfer, checking bool, err error) {
	if t.Direction != FolderReturn {
		return t, false, nil
	}
	at := ""
	switch {
	case live.receiver != nil:
		stage, _ := live.receiver.Stage()
		checking, at = stage == folders.StageChecking, live.receiver.Placed()
	case !live.recovered:
		if at = folders.PlacedAt(t.ID, t.Here); at == "" {
			// This computer may have ended while the folder took the place of
			// another one. If that cannot go back, clearing up says where it is.
			if err := folders.PutBack(t.ID, t.Here); err != nil {
				s.cfg.Logger.Printf("folders: %s: %v", t.ID, err)
			}
		}
	}
	live.recovered = true
	if at == "" {
		return t, checking, nil
	}
	live.pushNow = true // The nodes may let go of it.
	t, err = s.arrived(ctx, t.ID, at)
	return t, false, err
}

// closeArrival stops collecting a return, and reports where its folder stands
// if it got into its place before that. A check that is running either ends
// before this returns or never puts the folder in place. The caller holds mu.
func (l *liveFolder) closeArrival(t FolderTransfer) string {
	switch {
	case t.Direction != FolderReturn || t.State.Settled():
		return ""
	case l.receiver == nil:
		return folders.PlacedAt(t.ID, t.Here)
	}
	l.receiver.Close()
	at := l.receiver.Placed()
	l.receiver = nil // What is staged stays on disk.
	return at
}

// arrived writes down that the folder of a return stands at a path here.
func (s *FolderService) arrived(ctx context.Context, id, at string) (FolderTransfer, error) {
	return s.change(ctx, id, func(t *FolderTransfer) error {
		if t.State.Settled() || t.Description == nil {
			return nil
		}
		t.Arrived, t.Done = at, t.Description.Bytes
		t.settle(FolderHome, "", "", s.cfg.Now().UTC())
		return nil
	})
}
