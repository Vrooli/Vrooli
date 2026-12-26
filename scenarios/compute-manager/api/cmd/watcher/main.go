// Command watcher runs on another computer and ends rentals on time when the
// computer that rented them is off. Bridge installs it, keeps it running and
// carries its messages. It opens no port: only programs of the same user on
// this computer can reach it.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/platform-go/managedservice"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	"compute-manager/internal/provider/rentable"
	"compute-manager/internal/watch/keeper"
)

func main() {
	row, _ := managedservice.Get(managedservice.ComputeWatcher)
	home, _ := os.UserHomeDir()
	data := flag.String("data", row.Data(home), "folder that holds the list")
	socket := flag.String("socket", row.Socket, "owner-only local address to answer on")
	every := flag.Duration("every", time.Minute, "how often to check")
	grace := flag.Duration("grace", keeper.Grace, "how long the computer that rented it may end a rental first")
	flag.Parse()
	logger := log.New(os.Stderr, "", log.LstdFlags|log.LUTC)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, logger, *data, *socket, *every, *grace); err != nil {
		logger.Fatalf("watcher: %v", err)
	}
}

func run(ctx context.Context, logger *log.Logger, data, socket string, every, grace time.Duration) error {
	elsewhere, err := addresses(filepath.Join(data, "providers.json"))
	if err != nil {
		return err
	}
	// The socket comes first. It can be held once, so two watchers never share
	// a list.
	listener, err := localhttp.Listen(socket)
	if err != nil {
		return err
	}
	defer listener.Close()
	var sources []keeper.Source
	for _, row := range rentable.All() {
		if row.EndsItself() {
			continue
		}
		if base := elsewhere[row.ID]; base != "" {
			logger.Printf("watcher: %s is a stand-in at %s", row.Name, base)
		}
		dates := &keeper.DateReader{}
		sources = append(sources, keeper.Source{Name: row.Name, Dates: dates, Provider: row.New(rentable.Parts{
			BaseURL: elsewhere[row.ID], HTTPClient: &http.Client{Transport: dates, Timeout: 30 * time.Second}, Token: key(row.WatchField),
		})})
	}
	k, err := keeper.New(keeper.Options{Dir: data, Sources: sources, Pretend: slices.Sorted(maps.Keys(elsewhere)), Log: logger, Every: every, Grace: grace})
	if err != nil {
		return err
	}
	server := &http.Server{Handler: keeper.Handler(k), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- localhttp.Serve(server, listener) }()
	go k.Run(ctx)
	logger.Printf("watcher: ready, holding list %s", data)
	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
	}
	closing, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(closing)
}

// openStore opens this computer's own credential store.
var openStore = credentialauthority.Default

// key reads one provider's key from this computer's own credential store each
// time it is used, so it is never in a file, an argument or the environment.
func key(field string) func(context.Context) (string, error) {
	return func(context.Context) (string, error) {
		authority, err := openStore()
		if err != nil {
			return "", err
		}
		identity, err := credentialauthority.ParseIdentity(rentable.KeyIdentity)
		if err != nil {
			return "", err
		}
		// A store that was locked at start-up may be open by now.
		authority.Recheck()
		value, err := authority.Resolve(identity, field)
		switch {
		case errors.Is(err, credentialauthority.ErrUnconfigured), err == nil && value == "":
			return "", keeper.ErrNoKey
		case err != nil:
			return "", errors.Join(keeper.ErrStoreClosed, err)
		}
		return value, nil
	}
}

// addresses points providers at stand-ins on this computer, for a rehearsal.
// The list's sender can't set them. With any of them this watcher takes only a
// rehearsal, and without them it takes none.
func addresses(path string) (map[string]string, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	for id, address := range out {
		at, err := url.Parse(address)
		if err != nil {
			return nil, fmt.Errorf("%s: %s: %w", path, id, err)
		}
		if ip := net.ParseIP(at.Hostname()); ip == nil || !ip.IsLoopback() {
			return nil, fmt.Errorf("%s: a stand-in for %s must be on this computer", path, id)
		}
	}
	return out, nil
}
