package database

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/repository"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	_ "modernc.org/sqlite"
)

func TestResearchDispatchReadByCommissionAndTaskRetainsValidatedOwnerBinding(t *testing.T) {
	db := setupTestDB(t)
	repos := NewRepositories(db, logrus.New())
	store := repos.Idempotency.(repository.ResearchDispatchReservationRepository)
	ctx := context.Background()
	taskID := uuid.New()
	accepted := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	binding := researchDispatchTestBinding("commission-read", strings.Repeat("a", 64), strings.Repeat("b", 64))
	key := repository.ResearchDispatchReservationPrefix + "commission-read"
	if _, _, err := store.ReserveResearchDispatch(ctx, key, taskID, binding, accepted); err != nil {
		t.Fatal(err)
	}

	byCommission, err := store.GetResearchDispatchByCommission(ctx, "commission-read")
	if err != nil || byCommission == nil || *byCommission.EntityID != taskID {
		t.Fatalf("read by commission = %#v, %v", byCommission, err)
	}
	byTask, err := store.GetResearchDispatchByTaskID(ctx, taskID)
	if err != nil || byTask == nil || byTask.Key != key || !byTask.CreatedAt.Equal(accepted) {
		t.Fatalf("read by task = %#v, %v", byTask, err)
	}
	if ordinary, err := repos.Idempotency.Check(ctx, key); err == nil || ordinary != nil {
		t.Fatalf("reserved row leaked through ordinary Check: %#v, %v", ordinary, err)
	}
	if missing, err := store.GetResearchDispatchByTaskID(ctx, uuid.New()); err != nil || missing != nil {
		t.Fatalf("missing task lookup = %#v, %v", missing, err)
	}
}

func TestResearchDispatchReadRejectsMismatchedOrCorruptOwnerBinding(t *testing.T) {
	tests := []struct {
		name    string
		binding []byte
	}{
		{name: "commission key mismatch", binding: researchDispatchTestBinding("other", strings.Repeat("a", 64), strings.Repeat("b", 64))},
		{name: "malformed packet checksum", binding: researchDispatchTestBinding("commission-bad", "not-a-digest", strings.Repeat("b", 64))},
		{name: "malformed input checksum", binding: researchDispatchTestBinding("commission-bad", strings.Repeat("a", 64), "not-a-digest")},
		{name: "trailing data", binding: append(researchDispatchTestBinding("commission-bad", strings.Repeat("a", 64), strings.Repeat("b", 64)), []byte(` {}`)...)},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db := setupTestDB(t)
			store := NewRepositories(db, logrus.New()).Idempotency.(repository.ResearchDispatchReservationRepository)
			key := repository.ResearchDispatchReservationPrefix + "commission-bad"
			_, _, err := store.ReserveResearchDispatch(context.Background(), key, uuid.New(), tc.binding, time.Now().UTC())
			if err != nil {
				t.Fatal(err)
			}
			if got, err := store.GetResearchDispatchByCommission(context.Background(), "commission-bad"); err == nil || got != nil {
				t.Fatalf("corrupt reservation was trusted: record=%#v err=%v", got, err)
			}
		})
	}
}

func TestResearchDispatchReadRejectsAmbiguousTaskOwner(t *testing.T) {
	db := setupTestDB(t)
	store := NewRepositories(db, logrus.New()).Idempotency.(repository.ResearchDispatchReservationRepository)
	taskID := uuid.New()
	for _, commission := range []string{"commission-one", "commission-two"} {
		binding := researchDispatchTestBinding(commission, strings.Repeat("a", 64), strings.Repeat("b", 64))
		if _, _, err := store.ReserveResearchDispatch(context.Background(), repository.ResearchDispatchReservationPrefix+commission, taskID, binding, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := store.GetResearchDispatchByTaskID(context.Background(), taskID); err == nil || got != nil {
		t.Fatalf("ambiguous task owner was trusted: record=%#v err=%v", got, err)
	}
}

func researchDispatchTestBinding(commission, revision, inputDigest string) []byte {
	data, err := json.Marshal(struct {
		CommissionID string `json:"commission_id"`
		Revision     string `json:"packet_revision"`
		Source       string
		ActorKind    string
		ActorID      string
		OwnerSubject string
		GrantID      string
		ProfileID    uuid.UUID
		InputDigest  string
	}{commission, revision, "agent-provenance", "agent", uuid.NewString(), "research-owner", uuid.NewString(), uuid.New(), inputDigest})
	if err != nil {
		panic(err)
	}
	return data
}
