package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/verification"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
	"golang.org/x/sys/unix"
	_ "modernc.org/sqlite"
)

func isolated() bool {
	status, err := os.ReadFile("/proc/self/status")
	nnp, e := unix.PrctlRetInt(unix.PR_GET_NO_NEW_PRIVS, 0, 0, 0, 0)
	if err != nil || e != nil || nnp != 1 || os.Geteuid() == 0 ||
		!strings.Contains(string(status), "CapBnd:\t0000000000000000\n") {
		return false
	}
	for _, path := range []string{"/home", "/root", "/sys", "/run", "/dev/input", "/dev/dri", "/etc/passwd", "/etc/resolv.conf"} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			return false
		}
	}
	var root unix.Statfs_t
	links, err := net.Interfaces()
	return err == nil && len(links) == 1 && links[0].Flags&net.FlagLoopback != 0 &&
		unix.Statfs("/app", &root) == nil && root.Flags&unix.ST_RDONLY != 0
}

// Bound the database independently of tmpfs, memory, and process quotas.
// Keep headroom for one final report plus its rollback journal.
func storageOK() bool {
	var state unix.Statfs_t
	if unix.Statfs("/state", &state) != nil || state.Bavail*uint64(state.Bsize) < 16<<20 {
		return false
	}
	info, err := os.Lstat("/state/checks.sqlite")
	return err == nil && privateFile(info) && info.Size() < 504<<20
}

func ingress(host string, next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil || ip != "127.0.0.1" || host != r.Host || r.RequestURI != r.URL.Path {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		for name := range r.Header {
			name = strings.ToLower(name)
			if name == "cookie" || name == "origin" || name == "forwarded" || name == "x-real-ip" ||
				strings.HasPrefix(name, "x-forwarded-") || strings.HasPrefix(name, "x-vrooli-") {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	}
}

func serve(ctx context.Context) error {
	if !isolated() {
		return errors.New("dedicated namespace checks failed")
	}
	var l launch
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 2*limit))
	if err != nil || decode(raw, &l) != nil || l.validate(time.Now()) != nil {
		return errors.New("dedicated activation invalid")
	}
	in := os.NewFile(3, "ingress")
	listener, err := net.FileListener(in)
	_ = in.Close()
	if err != nil {
		return err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || !addr.IP.Equal(net.IPv4(127, 0, 0, 1)) {
		return errors.New("private loopback listener required")
	}
	control, err := unixConn(os.NewFile(4, "egress"))
	if err != nil {
		return err
	}
	defer control.Close()
	broker := &channel{conn: control}
	db, err := sql.Open("sqlite", "file:/state/checks.sqlite?_pragma=secure_delete(ON)&_pragma=trusted_schema(OFF)&_pragma=temp_store(MEMORY)&_pragma=max_page_count(131072)&_pragma=journal_mode(DELETE)")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	var health string
	if err := db.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&health); err != nil || health != "ok" {
		return errors.New("private verification storage unavailable")
	}
	h, err := verification.Dedicated(ctx, db, l.Review.WorkerEnvironment, l.Issuer.verifier(), l.Origins, broker.dial, storageOK)
	if err != nil {
		return err
	}

	identity, certificate, err := serverTLS(l.Review.LeaseEndsAt)
	if err != nil {
		return err
	}
	var connections atomic.Int32
	server := &http.Server{
		TLSConfig: identity,
		Handler:   ingress(addr.String(), h), MaxHeaderBytes: 16 << 10,
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 8 * time.Second,
		WriteTimeout: 65 * time.Second, IdleTimeout: contract.DedicatedIdleTimeout,
		ConnState: func(c net.Conn, state http.ConnState) {
			switch state {
			case http.StateNew:
				if connections.Add(1) > 16 {
					_ = c.Close()
				}
			case http.StateClosed, http.StateHijacked:
				connections.Add(-1)
			}
		},
	}
	stop := context.AfterFunc(ctx, func() { _ = server.Close() })
	defer stop()
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{
		"status": "READY", "isolation": contract.DedicatedIsolation, "url": "https://" + addr.String(),
		"target_sha256": l.Review.TargetSHA256, "binding_sha256": l.Review.BindingSHA256,
		"certificate_pem": certificate,
		"runtime":         assets.Identity(), "node": assets.NodeVersion, "go": assets.Toolchain(),
		"worker_sha256": l.Security.Worker, "client_sha256": l.Security.Client, "security_checked_at": l.Security.CheckedAt,
		"lease_ends_at": l.Review.LeaseEndsAt,
		"admit_before":  l.Review.AdmitBefore, "slots": contract.LeasedWorkerSlots,
	}); err != nil {
		return err
	}
	if err := server.ServeTLS(listener, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
