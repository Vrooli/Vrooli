package orchestration

import (
	"context"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"testing"
)

func TestBindingReaderFreshAndPinned(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const helper = `#!/usr/bin/env python3
import sys,json
for i in range(3):
 c=sys.stdin.buffer.read(16)
 if not c:break
 print(json.dumps({"Challenge":list(c if i<2 else previous),"Proof":{}}),flush=True)
 previous=c
`
	if err := os.WriteFile(filepath.Join(dir, "vrooli"), []byte(helper), 0700); err != nil {
		t.Fatal(err)
	}
	key := SessionBindingRequest{RunID: uuid.New(), ProcessID: 42}
	r := &bindingReader{}
	for i := 0; i < 2; i++ {
		if _, err := r.ReadSessionBinding(context.Background(), key); err != nil {
			t.Fatal(err)
		}
	}
	other := key
	other.ProcessID++
	if w := r.take(other); w != nil {
		w.close()
		t.Fatal("reused across process IDs")
	}
	if _, err := r.ReadSessionBinding(context.Background(), key); err == nil {
		t.Fatal("accepted replay or failed to reuse worker")
	}
	if w := r.take(key); w != nil {
		w.close()
		t.Fatal("kept failed worker")
	}
}
