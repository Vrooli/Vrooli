// Package house keeps how the house looks: the chosen world, where each app's
// room stands, a room kind a person picked, and which new version of an app they
// said no to. No app depends on any of it. Losing the file costs the look, and a
// question that is asked once more.
package house

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
	platform "github.com/vrooli/platform-go"
)

const (
	fileName    = "house.json"
	fileVersion = 1
	// A tried world goes home at this hour, and never sooner than shortestNight.
	morningHour   = 6
	shortestNight = 4 * time.Hour
)

// ErrWorld is returned for a world that cannot be a world.
var ErrWorld = errors.New("choose a house and a place")

var worldID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// World is a house, a place and a light, in any mix.
type World struct {
	House string `json:"house"`
	Place string `json:"place"`
	Light string `json:"light"`
}

var firstWorld = World{House: "town", Place: "hills", Light: "night"}

// Lights are the lights a world can stand in.
func Lights() []string { return []string{"night", "dusk", "day"} }

type trial struct {
	World World     `json:"world"`
	Until time.Time `json:"until"`
}

// Room is one app's room. The list keeps the order in which rooms were given out.
type Room struct {
	ID string `json:"id"`
	Place
}

type document struct {
	Version int    `json:"version"`
	World   World  `json:"world"`
	Trying  *trial `json:"trying,omitempty"`
	Size    Size   `json:"size"`
	Rooms   []Room `json:"rooms"`
	// Kinds holds only what a person picked with "Another room".
	Kinds map[string]string `json:"kinds,omitempty"`
	// Kept maps an app that was changed here to the release its owner does not want.
	Kept map[string]string `json:"kept,omitempty"`
}

// View is the house as it stands now.
type View struct {
	World  World
	Trying *World
	// WentHome is the tried world whose night is over, until the next choice.
	WentHome *World
	Size     Size
	Rooms    []Room
	Kinds    map[string]string
	Kept     map[string]string
}

// Has reports whether an app has a room.
func (v View) Has(id string) bool {
	return slices.ContainsFunc(v.Rooms, func(room Room) bool { return room.ID == id })
}

// Store reads and writes the house file. Dir answers with the folder for one
// request, so a test run never touches the real one.
type Store struct {
	Dir func(context.Context) (string, error)
	Now func() time.Time

	mu sync.Mutex
}

// Get returns the house.
func (s *Store) Get(ctx context.Context) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, doc, err := s.read(ctx)
	if err != nil {
		return View{}, err
	}
	return s.view(doc), nil
}

// SetWorld stores a world. A tried one stays for tonight and goes home by itself.
func (s *Store) SetWorld(ctx context.Context, world World, onlyTry bool) (View, error) {
	if world.Light == "" {
		world.Light = firstWorld.Light
	}
	if !worldID.MatchString(world.House) || !worldID.MatchString(world.Place) || !slices.Contains(Lights(), world.Light) {
		return View{}, ErrWorld
	}
	return s.change(ctx, func(doc *document) {
		if onlyTry {
			doc.Trying = &trial{World: world, Until: morningAfter(s.Now())}
			return
		}
		doc.World, doc.Trying = world, nil
	})
}

// SetKind picks the kind of one app's room. An empty kind forgets the pick.
func (s *Store) SetKind(ctx context.Context, id, kind string) error {
	_, err := s.change(ctx, func(doc *document) {
		if kind == "" {
			delete(doc.Kinds, id)
			return
		}
		note(&doc.Kinds, id, kind)
	})
	return err
}

// KeepMine remembers that this release is not wanted. Another one is asked about.
func (s *Store) KeepMine(ctx context.Context, id, release string) error {
	_, err := s.change(ctx, func(doc *document) { note(&doc.Kept, id, release) })
	return err
}

func note(in *map[string]string, id, value string) {
	if *in == nil {
		*in = map[string]string{}
	}
	(*in)[id] = value
}

// Tidy gives every room a new place, without the gaps that others left.
func (s *Store) Tidy(ctx context.Context) error {
	_, err := s.change(ctx, func(doc *document) { doc.Rooms, doc.Size = tidied(doc.Rooms) })
	return err
}

// IsTidy reports whether Tidy would move nothing.
func (v View) IsTidy() bool {
	rooms, size := tidied(v.Rooms)
	return size == v.Size && slices.Equal(rooms, v.Rooms)
}

func tidied(rooms []Room) ([]Room, Size) {
	ids := make([]string, 0, len(rooms))
	for _, room := range rooms {
		ids = append(ids, room.ID)
	}
	return stand(ids, nil, Size{})
}

// Settle gives exactly these apps a room. A room that stands keeps its place, a
// new one gets the first free place, and an app that left gives its place back.
func (s *Store) Settle(ctx context.Context, ids []string) (View, error) {
	now, err := s.Get(ctx)
	if err != nil || sameApps(now.Rooms, ids) {
		return now, err
	}
	return s.change(ctx, func(doc *document) { settle(doc, ids) })
}

// Give adds rooms for these apps and leaves every other room alone.
func (s *Store) Give(ctx context.Context, ids ...string) error {
	_, err := s.change(ctx, func(doc *document) {
		all := make([]string, 0, len(doc.Rooms)+len(ids))
		for _, room := range doc.Rooms {
			all = append(all, room.ID)
		}
		settle(doc, append(all, ids...))
	})
	return err
}

func settle(doc *document, ids []string) {
	kept := make(map[string]Place, len(doc.Rooms))
	order := make([]string, 0, len(ids))
	for _, room := range doc.Rooms {
		if slices.Contains(ids, room.ID) {
			kept[room.ID] = room.Place
			order = append(order, room.ID)
		}
	}
	for _, id := range ids {
		if _, stands := kept[id]; !stands && !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	doc.Rooms, doc.Size = stand(order, kept, doc.Size)
}

// stand lists the rooms in this order, each with its place.
func stand(order []string, kept map[string]Place, size Size) ([]Room, Size) {
	places, size := planRooms(order, kept, size)
	rooms := make([]Room, 0, len(order))
	for _, id := range order {
		rooms = append(rooms, Room{ID: id, Place: places[id]})
	}
	return rooms, size
}

func sameApps(rooms []Room, ids []string) bool {
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	for _, room := range rooms {
		if !wanted[room.ID] {
			return false
		}
	}
	return len(rooms) == len(wanted)
}

// morningAfter is the end of a night that starts now.
func morningAfter(now time.Time) time.Time {
	morning := time.Date(now.Year(), now.Month(), now.Day(), morningHour, 0, 0, 0, now.Location())
	for morning.Sub(now) < shortestNight {
		morning = morning.AddDate(0, 0, 1)
	}
	return morning
}

// change is one read, edit and write. The process that carries out a change gives
// rooms too, so the lock is a file.
func (s *Store) change(ctx context.Context, edit func(*document)) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir, err := s.Dir(ctx)
	if err != nil {
		return View{}, fmt.Errorf("find the house file: %w", err)
	}
	release, err := platform.AcquireFileLockContext(ctx, filepath.Join(dir, "."+fileName+".lock"))
	if err != nil {
		return View{}, fmt.Errorf("keep the house file: %w", err)
	}
	defer release()
	path, doc, err := s.read(ctx)
	if err != nil {
		return View{}, err
	}
	edit(&doc)
	return s.view(doc), s.write(path, doc)
}

func (s *Store) view(doc document) View {
	view := View{World: doc.World, Size: doc.Size, Rooms: doc.Rooms, Kinds: doc.Kinds, Kept: doc.Kept}
	switch {
	case doc.Trying == nil:
	case s.Now().Before(doc.Trying.Until):
		view.Trying = &doc.Trying.World
	default:
		view.WentHome = &doc.Trying.World
	}
	return view
}

func (s *Store) read(ctx context.Context) (string, document, error) {
	fresh := document{Version: fileVersion, World: firstWorld, Size: Size{Columns: startColumns, Floors: startFloors}}
	dir, err := s.Dir(ctx)
	if err != nil {
		return "", document{}, fmt.Errorf("find the house file: %w", err)
	}
	path := filepath.Join(dir, fileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return path, fresh, nil
	}
	if err != nil {
		return "", document{}, fmt.Errorf("read the house file: %w", err)
	}
	var doc document
	if json.Unmarshal(data, &doc) != nil || doc.Version != fileVersion {
		// A damaged file is a lost file: the house starts again with every app in it.
		return path, fresh, nil
	}
	return path, doc, nil
}

func (s *Store) write(path string, doc document) error {
	data, err := json.MarshalIndent(doc, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("keep the house file: %w", err)
	}
	if err := storage.WriteFileAtomic(path, data, 0o600); err != nil {
		return fmt.Errorf("keep the house file: %w", err)
	}
	return nil
}
