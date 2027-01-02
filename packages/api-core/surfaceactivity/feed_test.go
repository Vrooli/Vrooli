package surfaceactivity

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestEventBoundary(t *testing.T) {
	for _, body := range []string{
		`{"kind":"text","text":"no"}`, `{"kind":"typing","value":"no"}`,
		`{"kind":"key","at":{"x":10,"y":20}}`,
		`{"kind":"click","at":{"x":1,"y":-1}}`,
		`{"kind":"click","at":{"x":7}}`,
		`{"kind":"tap","at":{"x":null,"y":2}}`,
		`{"kind":"drag","at":{"x":4,"y":5},"to":{}}`,
		`{"kind":"click","at":{"x":10,"y":2},"size":{"width":10,"height":4}}`,
		`{"kind":"click","to":{"x":2,"y":3}}`,
		`{"kind":"tap","at":{"x":1,"y":2,"field":"must never be relayed"}}`,
		`{"kind":"key"} {"kind":"click"}`, `null`,
	} {
		if _, ok := Decode([]byte(body)); ok {
			t.Errorf("accepted %s", body)
		}
	}
	want := Event{Kind: Swipe, At: &Point{0, 7}, To: &Point{5, 0}, Size: &Size{6, 8}}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := Decode(data); !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("event lost: %+v", got)
	}
	if _, ok := Decode(append(data, make([]byte, 512)...)); ok {
		t.Error("unbounded input")
	}
}

func TestTurnResetDiscardsQueuedEventsAndDoesNotAffectNextTurn(t *testing.T) {
	var feed Feed
	if feed.Emit(Event{Kind: Tap}) {
		t.Fatal("published without a viewer")
	}
	first := feed.Subscribe()
	if len(first.Events()) > 0 || feed.Emit(Event{Kind: "private"}) {
		t.Fatal("history or invalid event delivered")
	}
	for i := range 5000 {
		if !feed.Emit(Event{Kind: Click, At: &Point{X: i}}) {
			t.Fatal("lost subscriber")
		}
	}
	for len(first.Events()) > 1 {
		<-first.Events()
	}
	if (<-first.Events()).At.X != 4999 {
		t.Fatal("slow viewer lost latest contact")
	}
	feed.Emit(Event{Kind: Typing})
	for i := 1; i < maxViewers; i++ {
		if feed.Subscribe() == nil {
			t.Fatal("capacity exhausted early")
		}
	}
	if feed.Subscribe() != nil {
		t.Fatal("unbounded observers")
	}
	feed.Reset()
	select {
	case <-first.Done():
	default:
		t.Fatal("viewer survived a control change")
	}
	if len(first.Events()) != 0 || feed.Watching() {
		t.Fatal("stale data after handoff")
	}
	next := feed.Subscribe()
	first.Close()
	if !feed.Emit(Event{Kind: Key}) || len(first.Events()) != 0 || (<-next.Events()).Kind != Key {
		t.Fatal("crossed a control turn")
	}
	next.Close()
	if feed.Watching() {
		t.Fatal("unreleased viewer")
	}
}

func TestEventsDoNotShareMutableProviderStorage(t *testing.T) {
	var feed Feed
	sub := feed.Subscribe()
	defer sub.Close()
	source := Event{Kind: Drag, At: &Point{X: 1}, To: &Point{Y: 2}, Size: &Size{3, 4}}
	if !feed.Emit(source) {
		t.Fatal("event rejected")
	}
	source.At.X, source.To.Y, source.Size.Width = 32, 34, 68
	if got := <-sub.Events(); got.At.X != 1 || got.To.Y != 2 || got.Size.Width != 3 {
		t.Fatal("a later input changed the previous contact")
	}
}

func TestCancellationReleasesHTTPViewerWithoutAnotherAction(t *testing.T) {
	var feed Feed
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		feed.Subscribe().ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", server.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	reader := bufio.NewReader(res.Body)
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	if !feed.Emit(Event{Kind: Typing}) {
		t.Fatal("viewer lost")
	}
	line, err := reader.ReadString('\n')
	if err != nil || line != `{"kind":"typing"}`+"\n" {
		t.Fatalf("unsafe line %q, %v", line, err)
	}
	cancel()
	select {
	case <-done:
		if feed.Watching() {
			t.Fatal("disconnected viewer is active")
		}
	case <-time.After(time.Second):
		t.Fatal("disconnect required another event")
	}
}
func TestParallelSubscriptionAndReset(t *testing.T) {
	var feed Feed
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			for n := range 128 {
				s := feed.Subscribe()
				feed.Emit(Event{Kind: Click})
				if n%7 == 0 {
					feed.Reset()
				}
				if s != nil {
					select {
					case <-s.Events():
					default:
					}
					s.Close()
				}
			}
		})
	}
	group.Wait()
	if feed.Watching() {
		t.Fatal("subscriber leaked")
	}
}
