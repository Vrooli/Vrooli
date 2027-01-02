package house

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newStore(t *testing.T) (*Store, *time.Time, string) {
	t.Helper()
	dir := t.TempDir()
	clock := time.Date(2026, 12, 24, 21, 0, 0, 0, time.UTC)
	return &Store{Dir: func(context.Context) (string, error) { return dir, nil }, Now: func() time.Time { return clock }}, &clock, dir
}

func TestATriedWorldGoesHomeAfterOneNight(t *testing.T) {
	store, clock, _ := newStore(t)
	ctx := context.Background()
	mine := World{House: "town", Place: "hills", Light: "day"}
	tried := World{House: "castle", Place: "sea", Light: "dusk"}
	if _, err := store.SetWorld(ctx, mine, false); err != nil {
		t.Fatal(err)
	}
	if view, err := store.SetWorld(ctx, tried, true); err != nil || view.World != mine || view.Trying == nil || *view.Trying != tried {
		t.Fatalf("view = %+v, %v", view, err)
	}
	*clock = clock.Add(8 * time.Hour)
	if view, _ := store.Get(ctx); view.Trying == nil {
		t.Error("the night ended before the morning")
	}
	*clock = clock.Add(2 * time.Hour)
	if view, _ := store.Get(ctx); view.Trying != nil || view.World != mine || view.WentHome == nil || *view.WentHome != tried {
		t.Errorf("view = %+v, want the own world back, and the name of the one that went", view)
	}
	for _, onlyTry := range []bool{true, false} {
		if view, err := store.SetWorld(ctx, tried, onlyTry); err != nil || view.WentHome != nil {
			t.Errorf("view = %+v, %v after another choice", view, err)
		}
	}
}

func TestANightThatStartsLateIsStillANight(t *testing.T) {
	now := time.Date(2026, 12, 25, 5, 30, 0, 0, time.UTC)
	if got := morningAfter(now); got.Sub(now) < shortestNight {
		t.Errorf("a night of %s", got.Sub(now))
	}
}

func TestOnlyAWorldIsAWorld(t *testing.T) {
	store, _, _ := newStore(t)
	for _, world := range []World{{}, {House: "../x", Place: "hills"}, {House: "town", Place: "hills", Light: "noon"}} {
		if _, err := store.SetWorld(context.Background(), world, false); !errors.Is(err, ErrWorld) {
			t.Errorf("%+v was accepted: %v", world, err)
		}
	}
}

func TestLosingTheFileCostsOnlyTheLook(t *testing.T) {
	store, _, dir := newStore(t)
	ctx := context.Background()
	if _, err := store.Settle(ctx, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, fileName), []byte("{half"), 0o600); err != nil {
		t.Fatal(err)
	}
	view, err := store.Settle(ctx, []string{"a", "b"})
	if err != nil || len(view.Rooms) != 2 || view.World != firstWorld {
		t.Errorf("view = %+v, %v", view, err)
	}
}

func TestARoomNeverMoves(t *testing.T) {
	store, _, _ := newStore(t)
	ctx := context.Background()
	ids := make([]string, 60)
	for index := range ids {
		ids[index] = fmt.Sprintf("app-%d", index)
	}
	first, err := store.Settle(ctx, ids[:20])
	if err != nil {
		t.Fatal(err)
	}
	stands := map[string]Place{}
	for _, room := range first.Rooms {
		stands[room.ID] = room.Place
	}
	// The fifth leaves, forty others arrive.
	last, err := store.Settle(ctx, append(append([]string{}, ids[:4]...), ids[5:]...))
	if err != nil {
		t.Fatal(err)
	}
	taken := map[cell]string{}
	for _, room := range last.Rooms {
		if before, stood := stands[room.ID]; stood && before != room.Place {
			t.Errorf("%s moved from %v to %v", room.ID, before, room.Place)
		}
		for offset := range roomWidth(room.ID) {
			at := cell{room.Column + offset, room.Floor}
			if other := taken[at]; other != "" {
				t.Fatalf("%s and %s stand in one place", other, room.ID)
			}
			taken[at] = room.ID
		}
	}
	if len(last.Rooms) != 59 {
		t.Errorf("%d rooms, want 59", len(last.Rooms))
	}
}

// Two processes give rooms: this API and the one that carries out a change.
func TestTwoWritersLoseNoRoom(t *testing.T) {
	store, _, dir := newStore(t)
	other := &Store{Dir: store.Dir, Now: store.Now}
	done := make(chan error, 40)
	for index := range 40 {
		writer := []*Store{store, other}[index%2]
		go func() { done <- writer.Give(context.Background(), fmt.Sprintf("app-%d", index)) }()
	}
	for range 40 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if view, err := store.Get(context.Background()); err != nil || len(view.Rooms) != 40 {
		t.Errorf("%d rooms in %s, want 40 (%v)", len(view.Rooms), dir, err)
	}
}

// testdata/layout.json was written by packages/house-world/src/layout.ts, which
// draws the house. Both sides must put a room in the same place.
func TestRoomsStandWhereTheDrawingPutsThem(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	type room struct {
		ID            string
		Column, Floor *int
		Width         int
	}
	var cases []struct {
		Rooms []room
		Size  Size
		Plan  struct {
			Size
			Rooms []room
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	for index, one := range cases {
		ids, kept := []string{}, map[string]Place{}
		for _, asked := range one.Rooms {
			ids = append(ids, asked.ID)
			if asked.Column != nil {
				kept[asked.ID] = Place{*asked.Column, *asked.Floor}
			}
		}
		places, size := planRooms(ids, kept, one.Size)
		if size != one.Plan.Size || len(places) != len(one.Plan.Rooms) {
			t.Errorf("case %d: %d rooms in %v, want %d in %v", index, len(places), size, len(one.Plan.Rooms), one.Plan.Size)
		}
		for _, want := range one.Plan.Rooms {
			if got := places[want.ID]; got != (Place{*want.Column, *want.Floor}) || roomWidth(want.ID) != want.Width {
				t.Errorf("case %d: %s stands at %v, want %d,%d", index, want.ID, got, *want.Column, *want.Floor)
			}
		}
	}
}
