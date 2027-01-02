package storage

import (
	"bytes"
	"context"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// MemoryStorage uses the production publication rules in tests.
type MemoryStorage struct {
	objects
	data *memoryObjects
}
type memoryObjects struct {
	ordinary
	mu    sync.RWMutex
	files map[string]memoryObject
}
type memoryObject struct {
	data  []byte
	media string
}

func NewMemoryStorage() *MemoryStorage {
	data := &memoryObjects{files: map[string]memoryObject{}}
	return &MemoryStorage{objects: objects{store: data}, data: data}
}

func (m *memoryObjects) open(_ context.Context, name string) (io.ReadCloser, *ObjectInfo, error) {
	m.mu.RLock()
	obj, ok := m.files[name]
	m.mu.RUnlock()
	if !ok {
		return nil, nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(obj.data)), &ObjectInfo{Size: int64(len(obj.data)), ContentType: obj.media}, nil
}

func (m *memoryObjects) put(ctx context.Context, name string, src io.Reader, size int64, media string) (string, error) {
	data, err := io.ReadAll(src)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != size {
		return "", io.ErrUnexpectedEOF
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.files[name] = memoryObject{data, media}
	return "", nil
}

func (*memoryObjects) health(context.Context) error { return nil }

// Test assertions stay off the serving interface.
func (m *MemoryStorage) ListExecutionScreenshots(ctx context.Context, id uuid.UUID) ([]string, error) {
	if err := m.data.authorize(ctx); err != nil {
		return nil, err
	}
	m.data.mu.RLock()
	defer m.data.mu.RUnlock()
	var names []string
	for name := range m.data.files {
		if strings.HasPrefix(name, id.String()+"/artifacts/screenshots/") {
			names = append(names, name)
		}
	}
	return names, nil
}

func (m *MemoryStorage) GetStoredData(name string) ([]byte, bool) {
	m.data.mu.RLock()
	defer m.data.mu.RUnlock()
	obj, ok := m.data.files[name]
	return bytes.Clone(obj.data), ok
}

func (m *MemoryStorage) ObjectCount() int {
	m.data.mu.RLock()
	defer m.data.mu.RUnlock()
	return len(m.data.files)
}
