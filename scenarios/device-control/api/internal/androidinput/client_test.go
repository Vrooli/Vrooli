package androidinput

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"
)

func TestClientSerializesInputsAndMatchesAcknowledgements(t *testing.T) {
	host, device := net.Pipe()
	defer device.Close()
	go func() {
		_, _ = fmt.Fprint(device, "READY 1\n")
		reader := bufio.NewReader(device)
		for i := 0; i < 2; i++ {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			fields := strings.Fields(line)
			_, _ = fmt.Fprintf(device, "OK %s\n", fields[0])
		}
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	client, err := NewClient(ctx, host)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- client.Execute(ctx, Command{Kind: "key", Key: "KEYCODE_SPACE"}) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
}

func TestClientNeverRetriesAfterLostAcknowledgement(t *testing.T) {
	host, device := net.Pipe()
	defer device.Close()
	received := make(chan string, 1)
	go func() {
		_, _ = fmt.Fprint(device, "READY 1\n")
		line, _ := bufio.NewReader(device).ReadString('\n')
		received <- line
		// The device may have applied the input but never acknowledges it.
	}()
	client, err := NewClient(context.Background(), host)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if err := client.Execute(ctx, Command{Kind: "key", Key: "KEYCODE_SPACE"}); !errors.Is(err, ErrUncertainDelivery) {
		t.Fatalf("got %v", err)
	}
	if got := <-received; got != "1 K KEYCODE_SPACE\n" {
		t.Fatalf("sent %q", got)
	}
	if err := client.Execute(context.Background(), Command{Kind: "key", Key: "KEYCODE_SPACE"}); !errors.Is(err, ErrClosed) {
		t.Fatalf("reused broken stream: %v", err)
	}
}

func TestClientClosesOnWrongAcknowledgementAndHandshakeTimeout(t *testing.T) {
	host, device := net.Pipe()
	go func() {
		defer device.Close()
		_, _ = fmt.Fprint(device, "READY 1\n")
		_, _ = bufio.NewReader(device).ReadString('\n')
		_, _ = fmt.Fprint(device, "OK 99\n")
	}()
	client, err := NewClient(context.Background(), host)
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Execute(context.Background(), Command{Kind: "tap", X: 2, Y: 3}); !errors.Is(err, ErrUncertainDelivery) {
		t.Fatalf("got %v", err)
	}
	if err := client.Execute(context.Background(), Command{Kind: "tap", X: 2, Y: 3}); !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}

	host, device = net.Pipe()
	defer device.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	if _, err := NewClient(ctx, host); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
}
