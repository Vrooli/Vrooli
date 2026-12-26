package settings

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type orderedUpdateStore struct {
	mu                sync.Mutex
	settings          Settings
	loads             int
	firstLoadStarted  chan struct{}
	releaseFirstLoad  chan struct{}
	secondLoadStarted chan struct{}
}

func (s *orderedUpdateStore) Load() (Settings, error) {
	s.mu.Lock()
	s.loads++
	loadNumber := s.loads
	current := s.settings
	s.mu.Unlock()

	switch loadNumber {
	case 1:
		close(s.firstLoadStarted)
		<-s.releaseFirstLoad
	case 2:
		close(s.secondLoadStarted)
	}
	return current, nil
}

func (s *orderedUpdateStore) Save(settings Settings) error {
	s.mu.Lock()
	s.settings = settings
	s.mu.Unlock()
	return nil
}

func (s *orderedUpdateStore) Snapshot() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

type observedBody struct {
	reader *bytes.Reader
	read   chan struct{}
	once   sync.Once
}

func (r *observedBody) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if err == io.EOF || (err == nil && r.reader.Len() == 0) {
		r.once.Do(func() { close(r.read) })
	}
	return n, err
}

func TestConcurrentPartialUpdatesPreserveBothFields(t *testing.T) {
	store := &orderedUpdateStore{
		settings:          DefaultSettings(),
		firstLoadStarted:  make(chan struct{}),
		releaseFirstLoad:  make(chan struct{}),
		secondLoadStarted: make(chan struct{}),
	}
	handler := &Handler{store: store}
	t.Cleanup(func() {
		select {
		case <-store.releaseFirstLoad:
		default:
			close(store.releaseFirstLoad)
		}
	})

	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", bytes.NewBufferString(`{"theme":"light"}`))
		handler.Update(rec, req)
		firstDone <- rec
	}()
	select {
	case <-store.firstLoadStarted:
	case <-time.After(time.Second):
		t.Fatal("first update did not reach storage read")
	}

	bodyRead := make(chan struct{})
	secondDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		body := &observedBody{reader: bytes.NewReader([]byte(`{"max_queue_depth":41}`)), read: bodyRead}
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", body)
		handler.Update(rec, req)
		secondDone <- rec
	}()
	select {
	case <-bodyRead:
	case <-time.After(time.Second):
		t.Fatal("second update did not reach request validation")
	}
	select {
	case <-store.secondLoadStarted:
		t.Fatal("second update read stale settings before the first patch was saved")
	case <-time.After(100 * time.Millisecond):
	}

	close(store.releaseFirstLoad)
	for name, done := range map[string]<-chan *httptest.ResponseRecorder{"first": firstDone, "second": secondDone} {
		select {
		case response := <-done:
			if response.Code != http.StatusOK {
				t.Errorf("%s update status = %d, body=%s", name, response.Code, response.Body.String())
			}
		case <-time.After(time.Second):
			t.Errorf("%s update did not complete", name)
		}
	}

	got := store.Snapshot()
	if got.Theme != "light" {
		t.Errorf("theme = %q, want light", got.Theme)
	}
	if got.MaxQueueDepth != 41 {
		t.Errorf("max_queue_depth = %d, want 41", got.MaxQueueDepth)
	}
}
