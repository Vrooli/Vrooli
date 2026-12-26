// Package surfaceactivity describes transient, value-free feedback for a
// spectator. Only the holder of the selected turn may produce events.
package surfaceactivity

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

type Kind string

const (
	Move     Kind = "move"
	Click    Kind = "click"
	Focus    Kind = "focus"
	Tap      Kind = "tap"
	Swipe    Kind = "swipe"
	Drag     Kind = "drag"
	Scroll   Kind = "scroll"
	Typing   Kind = "typing"
	Key      Kind = "key"
	Navigate Kind = "navigate"
	Clear    Kind = "clear"
)

type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func (p *Point) UnmarshalJSON(data []byte) error {
	// Zero is a real contact on the top/left edge. A missing or null
	// coordinate must not silently move the cursor there.
	type point Point
	v := point{X: -1, Y: -1}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&v); err != nil {
		return err
	}
	if v.X < 0 || v.Y < 0 {
		return errors.New("contact requires two nonnegative pixel coordinates")
	}
	*p = Point(v)
	return nil
}

const maxDimension = 65536

// Pixel maps a subpixel contact to its containing pixel. Invalid coordinates
// carry no position. Never pin an off-screen pointer to the nearest edge.
func Pixel(x, y float64) *Point {
	if !(x >= 0 && x < maxDimension && y >= 0 && y < maxDimension) {
		return nil
	}
	return &Point{X: int(x), Y: int(y)}
}

type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Event deliberately has no strings other than a closed set of kinds. Never
// attach a key, value, character count, URL, selector, user or session ID.
// The viewport is optional for providers reporting native display pixels.
type Event struct {
	Kind Kind   `json:"kind"`
	At   *Point `json:"at,omitempty"`
	To   *Point `json:"to,omitempty"`
	Size *Size  `json:"size,omitempty"`
}

func (e Event) Valid() bool {
	switch e.Kind {
	case Key, Typing, Navigate, Clear:
		return e.At == nil && e.To == nil && e.Size == nil
	case Move, Click, Focus, Tap, Scroll:
		if e.To != nil {
			return false
		}
	case Swipe, Drag:
	default:
		return false
	}
	if e.At == nil {
		return e.To == nil && e.Size == nil
	}
	width, height := maxDimension, maxDimension
	if e.Size != nil {
		width, height = e.Size.Width, e.Size.Height
		if width > maxDimension || height > maxDimension {
			return false
		}
	}
	inside := func(p *Point) bool {
		return p.X >= 0 && p.Y >= 0 && p.X < width && p.Y < height
	}
	return inside(e.At) && (e.To == nil || inside(e.To))
}

// Decode accepts one bounded event. Proxies encode the returned value, so
// trailing records and unrecognized producer fields cannot reach a viewer.
func Decode(data []byte) (Event, bool) {
	if len(data) == 0 || len(data) > 512 {
		return Event{}, false
	}
	var event Event
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&event) != nil || !event.Valid() || decoder.Decode(new(any)) != io.EOF {
		return Event{}, false
	}
	return event, true
}
