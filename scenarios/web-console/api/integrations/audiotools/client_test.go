package audiotools

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	healthstatusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/health_status"
	"google.golang.org/protobuf/proto"
)

type resolverFunc func() (string, error)

func (f resolverFunc) Resolve() (string, error) { return f() }

func TestResolverClientAndCredentials(t *testing.T) {
	t.Setenv("AUDIO_TOOLS_URL", "http://example.test")
	if got, err := (EnvResolver{EnvVar: "AUDIO_TOOLS_URL"}).Resolve(); err != nil || got != "http://example.test" {
		t.Fatalf("env resolver=%q err=%v", got, err)
	}
	calls := 0
	inner := resolverFunc(func() (string, error) { calls++; return "http://audio", nil })
	cached := &CachedResolver{Inner: inner, TTL: time.Minute}
	if _, err := cached.Resolve(); err != nil {
		t.Fatal(err)
	}
	if _, err := cached.Resolve(); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("resolver calls=%d", calls)
	}
	cached.Invalidate()
	c, err := New(cached, Policy{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	if !c.Resolved() || c.BaseURL() != "http://audio" {
		t.Fatal("client not resolved")
	}
	req := connect.NewRequest(&struct{}{})
	AttachCredentials(req, Credentials{BYOKProvider: "ollama", BYOKKey: "key", LPBSToken: "token", UserIdentity: "user"})
	if req.Header().Get("X-Audio-BYOK-Key") != "key" {
		t.Fatal("credentials missing")
	}
	c.HandleTransportFailure()
	if c.Resolved() {
		t.Fatal("transport failure did not invalidate")
	}
	if err := c.PingContext(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestProviderHealthFollowsCurrentAudioTransportResolver(t *testing.T) {
	server := func(stamp string) *httptest.Server {
		body, err := proto.Marshal(&healthstatusv1.GetProviderHealthResponse{GeneratedAt: stamp})
		if err != nil {
			t.Fatal(err)
		}
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/proto")
			_, _ = w.Write(body)
		}))
	}
	first, current := server("first"), server("current")
	defer first.Close()
	defer current.Close()
	t.Setenv("AUDIO_TOOLS_URL", first.URL)
	client, err := New(EnvResolver{EnvVar: "AUDIO_TOOLS_URL"}, Policy{Required: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AUDIO_TOOLS_URL", current.URL)
	health, err := client.ProviderHealth(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if health.GetGeneratedAt() != "current" {
		t.Fatalf("probe used the prior endpoint: %v", health)
	}
}

func TestResolversAndErrorNormalization(t *testing.T) {
	t.Setenv("AUDIO_TOOLS_URL", " ")
	if got, err := (EnvResolver{EnvVar: "AUDIO_TOOLS_URL", Default: "http://fallback"}).Resolve(); err != nil || got != "http://fallback" {
		t.Fatalf("default resolver=%q err=%v", got, err)
	}
	if _, err := (EnvResolver{EnvVar: "MISSING_AUDIO_TOOLS"}).Resolve(); err == nil {
		t.Fatal("missing resolver should fail")
	}
	if !errors.Is(NormalizeError(context.DeadlineExceeded), ErrTimeout) {
		t.Fatal("deadline should normalize to timeout")
	}
	if !errors.Is(NormalizeError(connect.NewError(connect.CodeUnavailable, errors.New("down"))), ErrUnavailable) {
		t.Fatal("connect unavailable should normalize")
	}
	if !errors.Is(NormalizeError(connect.NewError(connect.CodeInvalidArgument, errors.New("bad"))), ErrInvalidArgument) {
		t.Fatal("connect invalid argument should normalize")
	}
}

type rotatingResolver struct{ calls atomic.Uint64 }

func (r *rotatingResolver) Resolve() (string, error) {
	return fmt.Sprintf("http://audio-%d", r.calls.Add(1)), nil
}

func TestConcurrentRefreshAndClientReadsAreRaceFree(t *testing.T) {
	client, err := New(&rotatingResolver{}, Policy{})
	if err != nil {
		t.Fatalf("New returned error: %v", err)
	}
	stopReader := make(chan struct{})
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for {
			select {
			case <-stopReader:
				return
			default:
				if client.Clients().STT == nil {
					t.Error("concurrent refresh exposed nil STT client")
					return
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
}
