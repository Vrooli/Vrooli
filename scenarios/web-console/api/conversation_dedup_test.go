package main

import (
	"strconv"
	"testing"
	"time"
)

func BenchmarkConversationDedupBackfill(b *testing.B) {
	keys := make([]string, 5000)
	for i := range keys {
		keys[i] = "history-" + strconv.Itoa(i)
	}
	b.ResetTimer()
	for range b.N {
		d := newConversationDedup()
		for _, key := range keys {
			if _, seen := d.seenRecently(key); !seen {
				d.remember(key, key)
			}
		}
	}
}

func TestConversationDedupExpiry(t *testing.T) {
	d := newConversationDedup()
	d.remember("recent", "id")
	d.seen["old"] = conversationDedupEntry{eventID: "expired", at: time.Now().Add(-time.Minute)}
	if _, ok := d.seenRecently("old"); ok {
		t.Fatal("retained stale match")
	}
	if id, ok := d.seenRecently("recent"); !ok || id != "id" {
		t.Fatal("lost active match")
	}
}

func TestConversationDedupSweepsUnqueriedKeys(t *testing.T) {
	d := newConversationDedup()
	d.seen["old"] = conversationDedupEntry{eventID: "expired", at: time.Now().Add(-time.Minute)}
	d.remember("new", "id")
	if _, ok := d.seen["old"]; ok {
		t.Fatal("sweep retained an expired unqueried key")
	}
}
