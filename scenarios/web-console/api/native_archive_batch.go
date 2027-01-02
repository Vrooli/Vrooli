package main

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"web-console/internal/tailer"
)

// A transaction-scoped projection uses the same native identity, occurrence
// time repair, classification, sequence and FTS paths as individual messages.
// The archive never needs live launch attribution or remote speech processing.
type archiveProjectionTx struct {
	ConversationRepository
	tx *sql.Tx
}

func (r archiveProjectionTx) FindNativeEvent(ctx context.Context, id string, p *NativeProvenance) (ConversationEvent, bool, error) {
	return findNativeEvent(ctx, r.tx, id, p)
}
func (r archiveProjectionTx) AppendEvent(ctx context.Context, event ConversationEvent) (ConversationEvent, error) {
	return appendConversationEventTx(ctx, r.tx, event)
}
func (r archiveProjectionTx) UpdateNativeEventOccurredAt(ctx context.Context, id string, p *NativeProvenance, at time.Time) (bool, error) {
	return updateNativeOccurrence(ctx, r.tx, id, p, at)
}

func (i *NativeArchiveIndexer) projectArchiveBatch(source *nativeArchiveSource, id string, events []tailer.Event) bool {
	// Keep the catalog generation pinned through commit. A refresh can retire
	// it between batches, never between validation and the corresponding writes.
	source.identityMu.RLock()
	defer source.identityMu.RUnlock()
	ctx := context.Background()
	store := i.conversations
	var tx *sql.Tx
	if repo, ok := store.repository.(*SQLConversationRepository); ok {
		var err error
		tx, err = repo.db.BeginTx(ctx, nil)
		if err != nil {
			return false
		}
		defer tx.Rollback()
		store = NewConversationStoreWithRepository(archiveProjectionTx{ConversationRepository: repo, tx: tx})
	}
	for _, event := range events {
		key, _, _ := strings.Cut(event.Source, "\x1f")
		if _, current := source.activeKeys[key]; !current {
			return false
		}
		provenance, ok := nativeArchiveProvenance(event.Source)
		if !ok {
			return false
		}
		if !appendArchiveEvent(store, id, event, provenance) {
			return false
		}
	}
	return tx == nil || tx.Commit() == nil
}

func appendArchiveEvent(store *ConversationStore, id string, event tailer.Event, provenance *NativeProvenance) bool {
	if provenance.Provider == "cursor" {
		id = cursorComposerSessionID(id, provenance.SessionID)
	}
	_, result := store.AppendNativeEventAt(context.Background(), id, provenance.Provider+"_archive", event.Role, event.Text, provenance, event.OccurredAt)
	return result.Appended
}
