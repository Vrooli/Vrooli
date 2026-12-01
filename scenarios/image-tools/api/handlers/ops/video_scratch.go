package ops

import "image-tools/internal/bootscratch"

type videoBootIdentity = bootscratch.Identity

const videoScratchMarker = ".video-scratch-owner.json"

func currentVideoBootIdentity() (videoBootIdentity, bool) { return bootscratch.CurrentIdentity() }
func markVideoScratch(dir string, identity videoBootIdentity) error {
	return bootscratch.Mark(dir, videoScratchMarker, identity)
}
func recoverPreviousBootVideoScratch(root string, identity videoBootIdentity) (int, error) {
	return bootscratch.RecoverPreviousBoot(root, ".video-edit-", videoScratchMarker, identity)
}
