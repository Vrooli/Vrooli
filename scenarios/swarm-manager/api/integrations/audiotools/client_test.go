package audiotools

import (
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type staticResolver string

func (r staticResolver) Resolve() (string, error) {
	return string(r), nil
}

func TestNewDefaultsPerCallTimeoutForLongAudioToolsCalls(t *testing.T) {
	client, err := New(staticResolver("http://127.0.0.1:1"), Policy{})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	if client.policy.PerCallTimeout != 150*time.Second {
		t.Fatalf("PerCallTimeout = %v, want 150s", client.policy.PerCallTimeout)
	}
	if client.http.Timeout != 150*time.Second {
		t.Fatalf("http timeout = %v, want 150s", client.http.Timeout)
	}
}

type rotatingResolver struct {
	calls atomic.Uint64
}

func (r *rotatingResolver) Resolve() (string, error) {
	return fmt.Sprintf("http://audio-%d", r.calls.Add(1)), nil
}

func TestConcurrentRefreshAndClientReadsAreRaceFree(t *testing.T) {
	resolver := &rotatingResolver{}
	client, err := New(resolver, Policy{})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}

	stopReader := make(chan struct{})
	readerDone := make(chan struct{})
	var nilReads atomic.Uint64
	go func() {
		defer close(readerDone)
		for {
			select {
			case <-stopReader:
				return
			default:
				if client.Clients().STT == nil {
					nilReads.Add(1)
				}
				runtime.Gosched()
			}
		}
	}()

	const workers, refreshes = 4, 50
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range refreshes {
				client.HandleTransportFailure()
				if err := client.Ensure(); err != nil {
					t.Errorf("Ensure returned error: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	close(stopReader)
	<-readerDone
	if got := nilReads.Load(); got != 0 {
		t.Fatalf("concurrent refresh exposed %d nil STT clients", got)
	}
}
