package database

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// One Postgres server serves every app on a computer, and it refuses
// connections past its limit. Each app keeps a pool of its own and cannot see
// the others, so the pools share the limit through files: a pool locks one file
// for each connection it may have, and its size follows the files it holds. The
// operating system drops the locks of a program that ends, however it ends, so
// nothing has to be cleaned up.
//
// A pool never waits for a file while it has a connection of its own: its
// requests queue in the pool, as they do in any pool that is full.
const (
	// assumedServerLimit is what Postgres allows unless it is told otherwise.
	// It counts until the server was asked.
	assumedServerLimit = 97
	// sharedPercent is the part of the server's limit the apps may use. The
	// rest is for people and tools that connect without this package.
	sharedPercent = 90
	// crowdedPercent of the shared part is open to everybody. When that is
	// taken, a warning is logged, and what is left is only for the first
	// connections of a pool, so that no app is shut out by a busy one.
	crowdedPercent = 80
	// firstConnections is what a pool keeps while it is open: code that asks
	// something while it reads the rows of something else needs two.
	firstConnections = 2

	budgetWait      = 30 * time.Second
	crowdedWarnings = time.Minute
	// A pool looks at itself this often, and more often while it is full.
	lookEvery     = time.Second
	lookEveryFull = 100 * time.Millisecond
	// quietLooks is for how many ordinary looks a pool must have needed less
	// before it gives places back.
	quietLooks = 10
)

// ErrServerFull means that every connection the apps may share is in use.
var ErrServerFull = errors.New("every Postgres connection that apps share on this computer is in use")

// serverBudget is this program's part in sharing one server.
type serverBudget struct {
	server, folder string
	wait           time.Duration

	mu       sync.Mutex
	limit    int // connections the server allows
	asked    bool
	warnedAt time.Time
}

var serverBudgets struct {
	sync.Mutex
	by map[string]*serverBudget
}

// budgetFor returns the budget of the server a DSN names, one for all pools of
// this program. Nil means that there is nothing to share it through; then the
// pool works as if it were alone.
func budgetFor(dsn string) *serverBudget {
	server := serverAddress(dsn)
	if server == "" {
		return nil
	}
	serverBudgets.Lock()
	defer serverBudgets.Unlock()
	if budget, ok := serverBudgets.by[server]; ok {
		return budget
	}
	folder, err := budgetFolder(server)
	if err != nil {
		slog.Warn("Postgres connections are not shared with the other apps", "server", server, "reason", err.Error())
	}
	var budget *serverBudget
	if err == nil {
		budget = newServerBudget(server, folder)
	}
	if serverBudgets.by == nil {
		serverBudgets.by = map[string]*serverBudget{}
	}
	serverBudgets.by[server] = budget
	return budget
}

func newServerBudget(server, folder string) *serverBudget {
	return &serverBudget{server: server, folder: folder, wait: budgetWait, limit: assumedServerLimit}
}

func budgetFolder(server string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	cache, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyCache)
	if err != nil {
		return "", err
	}
	name := sha256.Sum256([]byte(server))
	folder := filepath.Join(cache, "postgres-connections", hex.EncodeToString(name[:8]))
	return folder, os.MkdirAll(folder, 0o700)
}

// serverAddress is "host:port" of a Postgres DSN in either of its two forms,
// or "" when it names no host.
func serverAddress(dsn string) string {
	host, port := "", ""
	if parsed, err := url.Parse(dsn); err == nil && strings.HasPrefix(parsed.Scheme, "postgres") {
		host, port = parsed.Hostname(), parsed.Port()
	} else {
		for field := range strings.FieldsSeq(dsn) {
			key, value, _ := strings.Cut(field, "=")
			switch key {
			case "host":
				host = strings.Trim(value, "'")
			case "port":
				port = strings.Trim(value, "'")
			}
		}
	}
	if host == "" {
		return ""
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		host = "localhost"
	}
	if port == "" {
		port = "5432"
	}
	return net.JoinHostPort(host, port)
}

// sizes is how many connections all programs may have, and how many of those
// are open to everybody.
func (b *serverBudget) sizes() (all, open int) {
	all = max(1, b.limit*sharedPercent/100)
	return all, max(1, all*crowdedPercent/100)
}

// takeFirst waits for the places a pool needs to work well. When the wait is
// over it does with fewer, but not with none.
func (b *serverBudget) takeFirst(ctx context.Context, n int) ([]func(), error) {
	ctx, cancel := context.WithTimeoutCause(ctx, b.wait, ErrServerFull)
	defer cancel()
	var places []func()
	for {
		more, err := b.take(n-len(places), true)
		places = append(places, more...)
		if err == nil && len(places) == n {
			return places, nil
		}
		if err == nil {
			select {
			case <-ctx.Done():
				err = context.Cause(ctx)
			case <-time.After(lookEveryFull + rand.N(lookEveryFull)):
				continue
			}
		}
		if len(places) > 0 {
			return places, nil
		}
		return nil, err
	}
}

// take locks up to n free places. Only the first ones of a pool may come from
// the part that is kept for them.
func (b *serverBudget) take(n int, first bool) ([]func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	all, open := b.sizes()
	var places []func()
	for len(places) < n {
		release, err := b.lockOne(0, open)
		if err == nil && release == nil {
			b.warnCrowded(all, open)
			if first {
				release, err = b.lockOne(open, all)
			}
		}
		if err != nil || release == nil {
			return places, err
		}
		places = append(places, release)
	}
	return places, nil
}

// lockOne locks the lowest free place in [from, to), or returns nil when there
// is none. The lowest, because programs that do not know the server's limit yet
// must be counted by those that do.
func (b *serverBudget) lockOne(from, to int) (func(), error) {
	for place := from; place < to; place++ {
		unlock, err := lockPlace(filepath.Join(b.folder, fmt.Sprintf("%d.lock", place)))
		if err != nil {
			return nil, fmt.Errorf("share Postgres connections: %w", err)
		}
		if unlock != nil {
			return unlock, nil
		}
	}
	return nil, nil
}

func (b *serverBudget) warnCrowded(all, open int) {
	if time.Since(b.warnedAt) < crowdedWarnings {
		return
	}
	b.warnedAt = time.Now()
	slog.Warn("Postgres is getting full: most connections that apps share are in use, so apps have to do with fewer",
		"server", b.server, "in_use_at_least", open, "shared", all, "server_limit", b.limit)
}

// shouldAsk reports, once, that nobody asked the server for its limit yet.
func (b *serverBudget) shouldAsk() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	first := !b.asked
	b.asked = true
	return first
}

func (b *serverBudget) learn(limit int) {
	if limit <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.limit = limit
}
