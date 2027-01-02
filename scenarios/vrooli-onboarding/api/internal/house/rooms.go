package house

// Where rooms stand. A room keeps its place. A new room takes the first free
// one, bottom up. A full house grows a floor, or a wing. The house package draws
// with the same rule (packages/house-world/src/layout.ts), so a room that has no
// kept place yet lands where this says it will.

const (
	columnWidth  = 52
	floorHeight  = 112
	startColumns = 8
	startFloors  = 3
	wingColumns  = 6
	// maxSize refuses a place no house can have, from a damaged file.
	maxSize = 4096
	// wideEnough is the shape a house keeps: past this it grows up, not out.
	wideEnough = 1.08
)

// Place is where a room stands: its left column and its floor.
type Place struct {
	Column int `json:"column"`
	Floor  int `json:"floor"`
}

// Size is how large the house is.
type Size struct {
	Columns int `json:"columns"`
	Floors  int `json:"floors"`
}

type cell struct{ column, floor int }

// ownRooms are the hall and your own room. No app may stand there.
var ownRooms = []struct {
	Place
	width int
}{{Place{0, 0}, 2}, {Place{2, 0}, 3}}

// roomWidth is a room's width in columns. It says nothing about the app; it only
// keeps the rows uneven.
func roomWidth(id string) int { return []int{2, 3, 3, 3, 3, 4}[hash(id+"w")%6] }

// hash is the same number the drawing side works out for the same id.
func hash(text string) uint32 {
	h := uint32(2166136261)
	for index := range len(text) {
		h ^= uint32(text[index])
		h *= 16777619
	}
	h ^= h >> 13
	h *= 1540483477
	return h ^ h>>15
}

// planRooms gives every id a place. Ids with a free kept place stay there.
func planRooms(ids []string, kept map[string]Place, size Size) (map[string]Place, Size) {
	size.Columns, size.Floors = max(startColumns, size.Columns), max(startFloors, size.Floors)
	places := make(map[string]Place, len(ids))
	taken := map[cell]bool{}
	free := func(at Place, width int) bool {
		for offset := range width {
			if taken[cell{at.Column + offset, at.Floor}] {
				return false
			}
		}
		return true
	}
	take := func(at Place, width int) {
		for offset := range width {
			taken[cell{at.Column + offset, at.Floor}] = true
		}
	}
	for _, room := range ownRooms {
		take(room.Place, room.width)
	}
	waiting := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, done := places[id]; done {
			continue
		}
		at, ok := kept[id]
		width := roomWidth(id)
		if !ok || at.Column < 0 || at.Floor < 0 || at.Column+width > maxSize || at.Floor >= maxSize || !free(at, width) {
			waiting = append(waiting, id)
			continue
		}
		places[id] = at
		take(at, width)
		size.Columns, size.Floors = max(size.Columns, at.Column+width), max(size.Floors, at.Floor+1)
	}
	// Per width, the lowest floor that may still have room.
	low := map[int]int{}
	for _, id := range waiting {
		if _, done := places[id]; done {
			continue
		}
		width := roomWidth(id)
		for {
			at, found := firstFree(size, width, low, free)
			if found {
				places[id] = at
				take(at, width)
				break
			}
			if float64(size.Columns*columnWidth)/float64(size.Floors*floorHeight) > wideEnough {
				size.Floors++
				continue
			}
			size.Columns += wingColumns
			clear(low)
		}
	}
	return places, size
}

func firstFree(size Size, width int, low map[int]int, free func(Place, int) bool) (Place, bool) {
	for floor := low[width]; floor < size.Floors; floor++ {
		for column := 0; column+width <= size.Columns; column++ {
			if at := (Place{column, floor}); free(at, width) {
				return at, true
			}
		}
		low[width] = floor + 1
	}
	return Place{}, false
}
