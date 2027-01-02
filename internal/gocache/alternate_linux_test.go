package gocache

import "testing"

func TestAlternateCacheRejectsNestedMountsButAcceptsAncestorsAndSiblings(t *testing.T) {
	const baseMounts = "10 1 8:2 / / rw - ext4 /dev/test rw\n" +
		"11 10 8:2 /tmp /tmp rw - ext4 /dev/test rw\n" +
		"12 11 8:2 /tmp/cache-old /tmp/cache-old rw - ext4 /dev/test rw\n"
	if err := checkAlternateMounts("/tmp/cache", baseMounts); err != nil {
		t.Fatalf("unrelated mount blocked the cache: %v", err)
	}
	for _, mount := range []string{"/tmp/cache", "/tmp/cache/child\\040dir"} {
		mounts := baseMounts + "13 11 8:2 /orig " + mount + " rw - ext4 /dev/test rw\n"
		if err := checkAlternateMounts("/tmp/cache", mounts); err == nil {
			t.Errorf("accepted alternate cache with overlapping mount %q", mount)
		}
	}
}
